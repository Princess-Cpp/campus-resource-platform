package booking

import (
	"context"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type reportRoom struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Area string `json:"area"`
}

type seatUsage struct {
	reportRoom
	BookedHours    int `json:"bookedHours"`
	CheckedInHours int `json:"checkedInHours"`
	NoShows        int `json:"noShows"`
}

// Display and statistics have separate grants. Only the single-room endpoint
// returns a code, never the directory, an availability result or a booking.
func (s *Service) registerRoomReports(api *gin.RouterGroup) {
	scopedRooms := func(c *gin.Context, permission string) ([]reportRoom, bool) {
		c.Header("Cache-Control", "private, no-store")
		actor := c.MustGet("actor").(Actor)
		if actor.Service != "" || !actor.Can(permission) {
			s.reply(c, nil, bad("FORBIDDEN", 403))
			return nil, false
		}
		rooms, err := s.Catalog.Rooms(c.Request.Context(), nil)
		if err != nil {
			s.reply(c, nil, err)
			return nil, false
		}
		visible := []reportRoom{}
		for _, room := range rooms {
			if !managesArea(actor, room.Area) || (permission == "room.display" && room.State() != "ACTIVE") {
				continue
			}
			visible = append(visible, reportRoom{ID: room.ID, Name: room.Name, Area: room.Area})
		}
		return visible, true
	}
	api.GET("/m1/display/rooms", func(c *gin.Context) {
		if rooms, ok := scopedRooms(c, "room.display"); ok {
			s.reply(c, rooms, nil)
		}
	})
	api.GET("/m1/display/rooms/:id/code", func(c *gin.Context) {
		rooms, ok := scopedRooms(c, "room.display")
		if !ok {
			return
		}
		for _, room := range rooms {
			if room.ID != c.Param("id") {
				continue
			}
			now := s.Now().In(s.Zone)
			midnight := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, s.Zone)
			s.reply(c, gin.H{"roomId": room.ID, "date": now.Format(time.DateOnly), "code": s.Code(room.ID, now), "expiresAt": midnight, "serverTime": now}, nil)
			return
		}
		s.reply(c, nil, bad("NOT_FOUND", 404))
	})
	api.GET("/m1/stats", func(c *gin.Context) {
		rooms, ok := scopedRooms(c, "booking.stats")
		if !ok {
			return
		}
		day, err := time.ParseInLocation(time.DateOnly, c.Query("date"), s.Zone)
		if err != nil || day.Year() < 1001 || day.Year() > 9998 {
			s.reply(c, nil, bad("INVALID_INPUT", 400))
			return
		}
		rows, err := s.dailySeatUsage(c.Request.Context(), rooms, day)
		s.reply(c, rows, err)
	})
}

// Reservations are whole-hour slots within one campus day. Attendance hours
// are planned durations for checked-in bookings, not measured departure times.
func (s *Service) dailySeatUsage(ctx context.Context, rooms []reportRoom, day time.Time) ([]seatUsage, error) {
	result := make([]seatUsage, len(rooms))
	if len(rooms) == 0 {
		return result, nil
	}
	args := []any{day.UTC(), day.AddDate(0, 0, 1).UTC()}
	index := make(map[string]int, len(rooms))
	for i, room := range rooms {
		result[i].reportRoom = room
		index[room.ID] = i
		args = append(args, room.ID)
	}
	slots := strings.TrimSuffix(strings.Repeat("?,", len(rooms)), ",")
	rows, err := s.DB.QueryContext(ctx, `SELECT room_id,
  SUM(IF(status IN ('RESERVED','CHECKED_IN','FINISHED'),TIMESTAMPDIFF(HOUR,start_at,end_at),0)),
  SUM(IF(status IN ('CHECKED_IN','FINISHED'),TIMESTAMPDIFF(HOUR,start_at,end_at),0)),
  SUM(status='CANCELLED' AND reason='NO_SHOW')
  FROM m1_bookings WHERE start_at>=? AND start_at<? AND room_id IN (`+slots+`) GROUP BY room_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var row seatUsage
		if err = rows.Scan(&id, &row.BookedHours, &row.CheckedInHours, &row.NoShows); err != nil {
			return nil, err
		}
		if i, ok := index[id]; ok {
			row.reportRoom = rooms[i]
			result[i] = row
		}
	}
	return result, rows.Err()
}
