// Package catalog owns D-02 space and seat master data.
package catalog

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"
)

type Status string

const (
	Active   Status = "ACTIVE"
	Disabled Status = "DISABLED"
	Retired  Status = "RETIRED"
)

type Seat struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Outlet bool   `json:"outlet"`
	Active bool   `json:"active"`
}

type Room struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Area       string `json:"area"`
	Department string `json:"department"`
	Capacity   int    `json:"capacity"`
	OpenHour   int    `json:"openHour"`
	CloseHour  int    `json:"closeHour"`
	Status     Status `json:"status"`
	Seats      []Seat `json:"seats"`
}

type reader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type Store struct{ DB *sql.DB }

// Rooms is for trusted in-process adapters. Keep status intact even when a
// room is not bookable. Resource arbitration can pass its existing transaction.
func (s Store) Rooms(ctx context.Context, tx *sql.Tx) ([]Room, error) {
	var query reader = s.DB
	if tx != nil {
		query = tx
	}
	rows, err := query.QueryContext(ctx, `SELECT r.id,r.name,r.area,r.department,r.capacity,
		r.status,r.open_hour,r.close_hour,t.id,t.label,t.outlet,t.active
		FROM d_catalog_rooms r LEFT JOIN d_catalog_seats t ON t.room_id=r.id
		ORDER BY r.id,t.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rooms := []Room{}
	for rows.Next() {
		var r Room
		var id, label sql.NullString
		var outlet, active sql.NullBool
		if err = rows.Scan(&r.ID, &r.Name, &r.Area, &r.Department, &r.Capacity, &r.Status,
			&r.OpenHour, &r.CloseHour, &id, &label, &outlet, &active); err != nil {
			return nil, err
		}
		if len(rooms) == 0 || rooms[len(rooms)-1].ID != r.ID {
			r.Seats = []Seat{}
			rooms = append(rooms, r)
		}
		if id.Valid {
			last := &rooms[len(rooms)-1]
			last.Seats = append(last.Seats, Seat{ID: id.String, Label: label.String, Outlet: outlet.Bool, Active: active.Bool})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return rooms, nil
}

// ReportableRooms accepts the authenticated reporting actor's scope after
// the caller checks workorder.report. Availability is intentionally separate.
func (s Store) ReportableRooms(ctx context.Context, department string, areas []string) ([]Room, error) {
	rooms, err := s.Rooms(ctx, nil)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(rooms, func(r Room) bool {
		visible := r.Department == "" || r.Department == department ||
			slices.Contains(areas, r.Area) || slices.Contains(areas, "*")
		return !visible || (r.Status != Active && r.Status != Disabled)
	}), nil
}

type DisableChange struct {
	ID, RoomID, ActorID, Reason, CorrelationID string
	Forced                                     bool
	OccurredAt                                 time.Time
}

type EnableChange struct {
	ID, RoomID, ActorID, Reason, CorrelationID string
	OccurredAt                                 time.Time
}

// EnableRoom records a DISABLED to ACTIVE transition under the caller's room lock.
// The room keeps its identity, seats and disable history.
func (s Store) EnableRoom(ctx context.Context, tx *sql.Tx, change EnableChange) error {
	result, err := tx.ExecContext(ctx, "UPDATE d_catalog_rooms SET status='ACTIVE' WHERE id=? AND status='DISABLED'", change.RoomID)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return errors.New("room status changed during enable")
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO d_room_enables(id,room_id,actor_id,reason,occurred_at,correlation_id) VALUES (?,?,?,?,?,?)", change.ID, change.RoomID, change.ActorID, change.Reason, change.OccurredAt, change.CorrelationID)
	return err
}

// DisableRoom records an ACTIVE to DISABLED transition under the caller's room lock.
func (s Store) DisableRoom(ctx context.Context, tx *sql.Tx, change DisableChange) error {
	result, err := tx.ExecContext(ctx, "UPDATE d_catalog_rooms SET status='DISABLED' WHERE id=? AND status='ACTIVE'", change.RoomID)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return errors.New("room status changed during disable")
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO d_room_disables(id,room_id,actor_id,reason,forced,occurred_at,correlation_id) VALUES (?,?,?,?,?,?,?)", change.ID, change.RoomID, change.ActorID, change.Reason, change.Forced, change.OccurredAt, change.CorrelationID)
	return err
}
