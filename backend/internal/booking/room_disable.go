package booking

import (
	"campus-resource-platform/backend/internal/common/catalog"
	"context"
	"database/sql"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

type roomDirectory interface {
	DisableRoom(context.Context, *sql.Tx, catalog.DisableChange) error
	EnableRoom(context.Context, *sql.Tx, catalog.EnableChange) error
}

type disableResult struct {
	RoomID     string `json:"roomId"`
	Status     string `json:"status"`
	Bookings   int    `json:"bookings"`
	Activities int    `json:"activities"`
}

type enableResult struct {
	RoomID string `json:"roomId"`
	Status string `json:"status"`
}

type disableRequest struct {
	Reason string `json:"reason"`
	Force  bool   `json:"force"`
}

func managesArea(actor Actor, area string) bool {
	return slices.Contains(actor.Areas, area) || slices.Contains(actor.Areas, "*")
}

// roomDirectory writes both transitions; the caller holds the room lock.
func (s *Service) registerRoomAdministration(api *gin.RouterGroup, directory roomDirectory) {
	admin := api.Group("/admin/rooms", func(c *gin.Context) {
		a := c.MustGet("actor").(Actor)
		if a.Service != "" || !a.Can("room.disable") && !a.Can("room.enable") {
			s.reply(c, nil, bad("FORBIDDEN", 403))
			c.Abort()
		}
	})
	admin.GET("", func(c *gin.Context) {
		rooms, err := s.Catalog.Rooms(c.Request.Context(), nil)
		if err != nil {
			s.reply(c, nil, err)
			return
		}
		actor := c.MustGet("actor").(Actor)
		visible := []Room{}
		for _, room := range rooms {
			if managesArea(actor, room.Area) {
				visible = append(visible, room)
			}
		}
		s.reply(c, visible, nil)
	})
	admin.POST("/:id/enable", func(c *gin.Context) {
		var q disableRequest
		if c.ShouldBindJSON(&q) != nil {
			s.reply(c, nil, bad("INVALID_INPUT", 400))
			return
		}
		a := c.MustGet("actor").(Actor)
		result, err := s.enableRoom(c.Request.Context(), directory, a, c.Param("id"), q.Reason, c.GetString("trace"))
		s.reply(c, result, err)
	})
	admin.POST("/:id/disable", func(c *gin.Context) {
		var q disableRequest
		if c.ShouldBindJSON(&q) != nil {
			s.reply(c, nil, bad("INVALID_INPUT", 400))
			return
		}
		a := c.MustGet("actor").(Actor)
		result, err := s.disableRoom(c.Request.Context(), directory, a, c.Param("id"), q, c.GetString("trace"))
		if err == nil && result.Status == "ACTIVE" {
			c.JSON(409, gin.H{"data": result, "error": gin.H{"code": "ROOM_IN_USE"}, "correlationId": c.GetString("trace")})
			return
		}
		s.reply(c, result, err)
	})
}

func (s *Service) disableRoom(ctx context.Context, directory roomDirectory, actor Actor, roomID string, q disableRequest, trace string) (disableResult, error) {
	result := disableResult{RoomID: roomID}
	q.Reason = strings.TrimSpace(q.Reason)
	if roomID == "" || len(roomID) > 64 || q.Reason == "" || utf8.RuneCountInString(q.Reason) > 500 {
		return result, bad("INVALID_INPUT", 400)
	}
	if q.Force && !actor.Can("room.force_disable") {
		return result, bad("FORBIDDEN", 403)
	}
	tx, err := s.tx(ctx)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	if err = WithRoomLock(ctx, tx, roomID); err != nil {
		return result, err
	}
	room, err := s.room(ctx, tx, roomID)
	if err != nil {
		return result, err
	}
	if !managesArea(actor, room.Area) {
		return result, bad("FORBIDDEN", 403)
	}
	result.Status = room.State()
	switch result.Status {
	case "DISABLED":
		return result, nil
	case "ACTIVE":
	default:
		return result, bad("INVALID_STATE", 409)
	}
	at := s.Now().UTC()
	err = tx.QueryRowContext(ctx, `SELECT COUNT(CASE WHEN module='M1' AND kind='SEAT' THEN 1 END),
 COUNT(CASE WHEN module='M2' AND kind='ROOM' THEN 1 END) FROM m1_sources
 WHERE room_id=? AND active=1 AND end_at>?`, roomID, at).Scan(&result.Bookings, &result.Activities)
	if err != nil {
		return result, err
	}
	if !q.Force && (result.Bookings > 0 || result.Activities > 0) {
		return result, nil
	}
	if result.Activities > 0 && s.ImpactSender == nil {
		return result, bad("DEPENDENCY_UNAVAILABLE", 503)
	}
	operation := ID()
	change := catalog.DisableChange{ID: operation, RoomID: roomID, ActorID: actor.ID, Reason: q.Reason,
		CorrelationID: trace, Forced: q.Force, OccurredAt: at}
	if err = directory.DisableRoom(ctx, tx, change); err != nil {
		return result, err
	}
	if err = s.cancelRoomBookings(ctx, tx, roomID, "ROOM_DISABLED", trace, at); err != nil {
		return result, err
	}
	event := MaintenanceImpact{Type: "ROOM_DISABLED", RoomID: roomID, SourceBusinessID: operation, SourceVersion: 1, SourceModule: "D", OccurredAt: at, CorrelationID: trace}
	if err = s.queueRoomImpacts(ctx, tx, event); err != nil {
		return result, err
	}
	result.Status = "DISABLED"
	return result, tx.Commit()
}

// enableRoom reopens a disabled room. An active M3 source still blocks the room,
// so the room stays DISABLED until independent repair acceptance releases it.
func (s *Service) enableRoom(ctx context.Context, directory roomDirectory, actor Actor, roomID, reason, trace string) (enableResult, error) {
	result := enableResult{RoomID: roomID}
	reason = strings.TrimSpace(reason)
	if roomID == "" || len(roomID) > 64 || reason == "" || utf8.RuneCountInString(reason) > 500 {
		return result, bad("INVALID_INPUT", 400)
	}
	if !actor.Can("room.enable") {
		return result, bad("FORBIDDEN", 403)
	}
	tx, err := s.tx(ctx)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	if err = WithRoomLock(ctx, tx, roomID); err != nil {
		return result, err
	}
	room, err := s.room(ctx, tx, roomID)
	if err != nil {
		return result, err
	}
	if !managesArea(actor, room.Area) {
		return result, bad("FORBIDDEN", 403)
	}
	result.Status = room.State()
	if result.Status != "DISABLED" {
		if result.Status != "ACTIVE" {
			return result, bad("INVALID_STATE", 409)
		}
		return result, nil
	}
	var underMaintenance int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM m1_sources WHERE room_id=? AND module='M3' AND active=1`, roomID).Scan(&underMaintenance); err != nil {
		return result, err
	}
	if underMaintenance > 0 {
		return result, bad("ROOM_UNDER_MAINTENANCE", 409)
	}
	if err = directory.EnableRoom(ctx, tx, catalog.EnableChange{ID: ID(), RoomID: roomID, ActorID: actor.ID, Reason: reason,
		CorrelationID: trace, OccurredAt: s.Now().UTC()}); err != nil {
		return result, err
	}
	result.Status = "ACTIVE"
	return result, tx.Commit()
}
