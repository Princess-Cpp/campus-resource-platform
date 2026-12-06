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

type roomDisabler interface {
	DisableRoom(context.Context, *sql.Tx, catalog.DisableChange) error
}

type disableResult struct {
	RoomID     string `json:"roomId"`
	Status     string `json:"status"`
	Bookings   int    `json:"bookings"`
	Activities int    `json:"activities"`
}

type disableRequest struct {
	Reason string `json:"reason"`
	Force  bool   `json:"force"`
}

func managesArea(actor Actor, area string) bool {
	return slices.Contains(actor.Areas, area) || slices.Contains(actor.Areas, "*")
}

func (s *Service) registerRoomAdministration(api *gin.RouterGroup, directory roomDisabler) {
	admin := api.Group("/admin/rooms", func(c *gin.Context) {
		a := c.MustGet("actor").(Actor)
		if a.Service != "" || !a.Can("room.disable") {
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

func (s *Service) disableRoom(ctx context.Context, directory roomDisabler, actor Actor, roomID string, q disableRequest, trace string) (disableResult, error) {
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
