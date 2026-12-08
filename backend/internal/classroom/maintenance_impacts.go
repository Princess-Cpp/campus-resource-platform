package classroom

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// MaintenanceImpact is the M2 consumer of resource-maintenance-impact v1.
type MaintenanceImpact struct {
	EventID                  string    `json:"eventId"`
	Type                     string    `json:"type"`
	RoomID                   string    `json:"roomId"`
	SourceModule             string    `json:"sourceModule"`
	SourceBusinessID         string    `json:"sourceBusinessId"`
	SourceVersion            int64     `json:"sourceVersion"`
	OccurredAt               time.Time `json:"occurredAt"`
	ApplicationID            string    `json:"applicationId"`
	ApplicationSourceVersion int64     `json:"applicationSourceVersion"`
	CorrelationID            string    `json:"correlationId"`
}

var impactID = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)

func (s *Service) RegisterMaintenanceImpacts(r *gin.Engine, token string) error {
	if len(token) < 32 || strings.ContainsAny(token, "\r\n") {
		return errors.New("invalid M1 maintenance impact service credential")
	}
	r.POST("/api/v1/internal/m2/maintenance-impacts", func(c *gin.Context) {
		if c.GetHeader("Cookie") != "" || subtle.ConstantTimeCompare(
			[]byte(c.GetHeader("Authorization")), []byte("Bearer "+token),
		) != 1 {
			reply(c, nil, fault("UNAUTHENTICATED", http.StatusUnauthorized))
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
		decoder.DisallowUnknownFields()
		var event MaintenanceImpact
		if decoder.Decode(&event) != nil || decoder.Decode(new(any)) != io.EOF {
			reply(c, nil, fault("INVALID_INPUT", http.StatusBadRequest))
			return
		}
		if err := s.ReceiveMaintenanceImpact(c.Request.Context(), event); err != nil {
			reply(c, nil, err)
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"data": gin.H{"eventId": event.EventID, "status": "ACCEPTED"}})
	})
	return nil
}

func (s *Service) ReceiveMaintenanceImpact(ctx context.Context, event MaintenanceImpact) error {
	maintenance := event.Type == "ROOM_MAINTENANCE_STARTED" && event.SourceModule == "M3"
	disabled := event.Type == "ROOM_DISABLED" && event.SourceModule == "D"
	if !(maintenance || disabled) || !impactID.MatchString(event.EventID) || !validImpactReference(event.SourceBusinessID) ||
		!validImpactReference(event.RoomID) || !validImpactReference(event.ApplicationID) ||
		event.SourceVersion < 1 || event.ApplicationSourceVersion < 1 || event.OccurredAt.IsZero() ||
		len(event.CorrelationID) > 64 {
		return fault("INVALID_INPUT", http.StatusBadRequest)
	}
	event.OccurredAt = event.OccurredAt.UTC()
	raw, err := json.Marshal(event)
	if err != nil {
		return err
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	digest := hash(event)
	if _, err = tx.ExecContext(ctx, `INSERT INTO m2_maintenance_impacts
		(id,request_hash,application_id,payload,created_at) VALUES (?,?,?,?,?)
		ON DUPLICATE KEY UPDATE id=id`, event.EventID, digest, event.ApplicationID, raw, s.Now().UTC()); err != nil {
		return err
	}
	var existing string
	if err = tx.QueryRowContext(ctx, "SELECT request_hash FROM m2_maintenance_impacts WHERE id=? FOR UPDATE", event.EventID).Scan(&existing); err != nil {
		return err
	}
	if existing != digest {
		return fault("IDEMPOTENCY_CONFLICT", http.StatusConflict)
	}
	return tx.Commit()
}

func validImpactReference(value string) bool {
	return strings.TrimSpace(value) != "" && len(value) <= 64
}

func (s *Service) ProcessMaintenanceImpacts(ctx context.Context) error {
	var result error
	after := ""
	for {
		rows, err := s.DB.QueryContext(ctx, `SELECT id FROM m2_maintenance_impacts
			WHERE state IN ('PENDING','QUEUED') AND id>? ORDER BY id LIMIT 100`, after)
		if err != nil {
			return errors.Join(result, err)
		}
		var ids []string
		for rows.Next() {
			var eventID string
			if err = rows.Scan(&eventID); err != nil {
				rows.Close()
				return errors.Join(result, err)
			}
			ids = append(ids, eventID)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return errors.Join(result, err)
		}
		for _, eventID := range ids {
			if err = s.processMaintenanceImpact(ctx, eventID); err != nil {
				result = errors.Join(result, err)
			}
		}
		if len(ids) < 100 {
			return result
		}
		after = ids[len(ids)-1]
	}
}

func (s *Service) processMaintenanceImpact(ctx context.Context, eventID string) error {
	tx, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw []byte
	var state string
	if err = tx.QueryRowContext(ctx, "SELECT payload,state FROM m2_maintenance_impacts WHERE id=? FOR UPDATE", eventID).Scan(&raw, &state); err != nil {
		return err
	}
	if state != "PENDING" && state != "QUEUED" {
		return nil
	}
	var event MaintenanceImpact
	if err = json.Unmarshal(raw, &event); err != nil {
		return err
	}
	b, err := scan(tx.QueryRowContext(ctx, "SELECT "+cols+" FROM m2_applications WHERE id=? FOR UPDATE", event.ApplicationID))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	switch {
	case errors.Is(err, sql.ErrNoRows) || b.RoomID != event.RoomID:
		state = "REJECTED"
	case b.SyncStatus != "IDLE":
		// Wait for approval or release to reconcile before changing its outcome.
		return nil
	case contains([]string{"CANCELLED", "TERMINATED", "EXPIRED", "REJECTED"}, b.Status):
		state = "DONE"
	case b.Status != "APPROVED" || state == "QUEUED" ||
		b.SourceVersion != event.ApplicationSourceVersion || !b.EndAt.After(event.OccurredAt):
		state = "REJECTED"
	default:
		target := "CANCELLED"
		if !event.OccurredAt.Before(b.StartAt) {
			target = "TERMINATED"
		}
		actor, action := "resource-maintenance", "MAINTENANCE_CANCEL"
		reason := fmt.Sprintf("Maintenance %s; event %s", event.SourceBusinessID, event.EventID)
		if event.Type == "ROOM_DISABLED" {
			actor, action = "room-administration", "ROOM_DISABLED"
			reason = fmt.Sprintf("管理员停用教室，停用记录 %s", event.SourceBusinessID)
		}
		if err = s.queue(ctx, tx, &b, actor, "RELEASE_SOURCE", target, event.CorrelationID); err != nil {
			return err
		}
		b.Version++
		if err = s.save(ctx, tx, b); err != nil {
			return err
		}
		if err = s.event(ctx, tx, b, actor, action, b.Status, reason, event.CorrelationID); err != nil {
			return err
		}
		state = "QUEUED"
	}
	if _, err = tx.ExecContext(ctx, "UPDATE m2_maintenance_impacts SET state=? WHERE id=?", state, eventID); err != nil {
		return err
	}
	return tx.Commit()
}
