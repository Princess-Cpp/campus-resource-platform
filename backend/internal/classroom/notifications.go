package classroom

import (
	"context"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"time"
)

// Apply the current role and scope as well as the frozen approval list. A
// completed approval is no longer a to-do for another reviewer.
func noticeVisible(a Actor, b Application) bool {
	if a.ID == b.UserID {
		return true
	}
	return b.SyncStatus == "IDLE" && approvalAllowed(a, b)
}

func (s *Service) registerNotifications(api *gin.RouterGroup, actor func(*gin.Context) Actor) {
	api.GET("/notifications", func(c *gin.Context) {
		v, e := s.notifications(c.Request.Context(), actor(c), "")
		reply(c, v, e)
	})
	api.POST("/notifications/:event/read", func(c *gin.Context) {
		ctx, a, event := c.Request.Context(), actor(c), c.Param("event")
		items, err := s.notifications(ctx, a, event)
		if err == nil && len(items) == 0 {
			err = fault("NOT_FOUND", 404)
		}
		if err == nil {
			_, err = s.DB.ExecContext(ctx, "UPDATE m2_outbox SET read_at=COALESCE(read_at,?) WHERE event_id=? AND recipient_id=?", s.Now().UTC(), event, a.ID)
		}
		reply(c, gin.H{"eventId": event}, err)
	})
}
func (s *Service) notifications(ctx context.Context, a Actor, event string) ([]map[string]any, error) {
	q := `SELECT o.event_id,o.application_id,o.kind,o.status,o.created_at,o.read_at,b.user_id,b.room_name,b.start_at,b.status,b.department,b.area,b.payload,b.sync_status,e.to_status
 FROM m2_outbox o JOIN m2_applications b ON o.application_id=b.id JOIN m2_events e ON e.id=SUBSTRING_INDEX(o.event_id,':',1)
 WHERE o.recipient_id=? AND o.status<>'SUPPRESSED' AND (b.user_id=? OR (b.status=e.to_status AND b.status IN ('SUBMITTED','DEPARTMENT_APPROVED') AND b.sync_status='IDLE'))`
	args := []any{a.ID, a.ID}
	if event != "" {
		q += " AND o.event_id=?"
		args = append(args, event)
	}
	rows, err := s.DB.QueryContext(ctx, q+" ORDER BY o.created_at DESC,o.event_id DESC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for len(out) < 100 && rows.Next() {
		var b Application
		var id, kind, status, target string
		var raw []byte
		var created time.Time
		var read *time.Time
		if err = rows.Scan(&id, &b.ID, &kind, &status, &created, &read, &b.UserID, &b.RoomName, &b.StartAt, &b.Status, &b.Department, &b.Area, &raw, &b.SyncStatus, &target); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &b.Snapshot); err != nil {
			return nil, err
		}
		if !noticeVisible(a, b) {
			continue
		}
		out = append(out, map[string]any{"eventId": id, "applicationId": b.ID, "kind": kind, "status": status, "createdAt": created, "readAt": read, "roomName": b.RoomName, "startAt": b.StartAt, "toStatus": target, "inbox": a.ID != b.UserID})
	}
	return out, rows.Err()
}

// NotificationCurrent also handles revoked approvers and later approval stages.
func (s *Service) NotificationCurrent(ctx context.Context, a Actor, event string) (bool, error) {
	items, err := s.notifications(ctx, a, event)
	return len(items) > 0, err
}
