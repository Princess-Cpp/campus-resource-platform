package booking

import (
	"context"
	"database/sql"
	"errors"
	"github.com/gin-gonic/gin"
	"time"
)

func (s *Service) registerNotificationRead(api *gin.RouterGroup) {
	api.POST("/m1/notifications/:event/read", func(c *gin.Context) {
		a := c.MustGet("actor").(Actor)
		if a.Service != "" {
			s.reply(c, nil, bad("FORBIDDEN", 403))
			return
		}
		ctx := c.Request.Context()
		event := c.Param("event")
		var exists int
		err := s.DB.QueryRowContext(ctx, "SELECT 1 FROM m1_outbox WHERE event_id=? AND user_id=?", event, a.ID).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			err = bad("NOT_FOUND", 404)
		}
		if err == nil {
			_, err = s.DB.ExecContext(ctx, "UPDATE m1_outbox SET read_at=COALESCE(read_at,?) WHERE event_id=? AND user_id=?", s.Now().UTC(), event, a.ID)
		}
		s.reply(c, gin.H{"eventId": event}, err)
	})
}

func (s *Service) Notifications(ctx context.Context, a Actor) ([]map[string]any, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT o.event_id,o.booking_id,o.kind,o.status,o.created_at,o.read_at,b.room_name,b.seat_label,b.start_at,b.reason
 FROM m1_outbox o JOIN m1_bookings b ON b.id=o.booking_id AND b.user_id=o.user_id
 WHERE o.user_id=? AND (o.status<>'SUPPRESSED' OR o.kind NOT IN ('PRE_REMINDER','LATE_REMINDER')) AND
 (o.kind NOT IN ('PRE_REMINDER','LATE_REMINDER') OR (b.status='RESERVED' AND
 ((o.kind='PRE_REMINDER' AND ?<b.start_at) OR (o.kind='LATE_REMINDER' AND ?<DATE_ADD(b.start_at,INTERVAL 15 MINUTE)))))
 ORDER BY o.created_at DESC,o.event_id DESC LIMIT 100`, a.ID, s.Now().UTC(), s.Now().UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var event, booking, kind, status, room, seat, reason string
		var created, start time.Time
		var read *time.Time
		if err = rows.Scan(&event, &booking, &kind, &status, &created, &read, &room, &seat, &start, &reason); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"eventId": event, "bookingId": booking, "kind": kind, "status": status, "createdAt": created, "readAt": read, "roomName": room, "seatLabel": seat, "startAt": start, "reason": reason})
	}
	return out, rows.Err()
}

// NotificationCurrent rechecks the time window immediately before delivery,
// including when a previously unavailable channel comes back after a restart.
func (s *Service) NotificationCurrent(ctx context.Context, id, user, kind string) (bool, error) {
	var state string
	var start time.Time
	err := s.DB.QueryRowContext(ctx, "SELECT status,start_at FROM m1_bookings WHERE id=? AND user_id=?", id, user).Scan(&state, &start)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	now := s.Now().UTC()
	switch kind {
	case "PRE_REMINDER":
		return state == "RESERVED" && !now.Before(start.Add(-15*time.Minute)) && now.Before(start), nil
	case "LATE_REMINDER":
		return state == "RESERVED" && !now.Before(start.Add(10*time.Minute)) && now.Before(start.Add(15*time.Minute)), nil
	case "CREATED":
		return state == "RESERVED" && now.Before(start), nil
	default:
		return true, nil
	}
}
