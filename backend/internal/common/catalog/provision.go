package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var stableID = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)

// Provision is an operator-only bootstrap entry point. It can create rooms
// and replay an identical manifest. It cannot edit an existing room or seat.
func (s Store) Provision(ctx context.Context, input io.Reader) error {
	const maxBytes = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(input, maxBytes+1))
	if err != nil {
		return err
	}
	if len(raw) > maxBytes {
		return errors.New("directory manifest exceeds 4 MiB")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var rooms []Room
	if err := decoder.Decode(&rooms); err != nil {
		return fmt.Errorf("decode directory manifest: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF || len(rooms) == 0 {
		return errors.New("directory manifest must contain one non-empty array")
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	existing, err := s.Rooms(ctx, tx)
	if err != nil {
		return err
	}
	byID := make(map[string]Room, len(existing))
	for _, r := range existing {
		byID[r.ID] = r
	}
	seen := make(map[string]bool, len(rooms))
	for _, r := range rooms {
		if !validRoom(r) || seen[r.ID] {
			return fmt.Errorf("invalid or repeated directory room id %q", r.ID)
		}
		seen[r.ID] = true
		slices.SortFunc(r.Seats, func(a, b Seat) int { return strings.Compare(a.ID, b.ID) })
		if prior, found := byID[r.ID]; found {
			if !sameRoom(prior, r) {
				return fmt.Errorf("directory room %q already exists with different data", r.ID)
			}
			continue
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO d_catalog_rooms
			(id,name,area,department,capacity,status,open_hour,close_hour) VALUES (?,?,?,?,?,?,?,?)`,
			r.ID, r.Name, r.Area, r.Department, r.Capacity, r.Status, r.OpenHour, r.CloseHour); err != nil {
			return fmt.Errorf("provision room %q: %w", r.ID, err)
		}
		for _, seat := range r.Seats {
			if _, err = tx.ExecContext(ctx, "INSERT INTO d_catalog_seats (id,room_id,label,outlet,active) VALUES (?,?,?,?,?)",
				seat.ID, r.ID, seat.Label, seat.Outlet, seat.Active); err != nil {
				return fmt.Errorf("provision seat %q: %w", seat.ID, err)
			}
		}
	}
	return tx.Commit()
}

func validRoom(r Room) bool {
	if !stableID.MatchString(r.ID) || !validText(r.Name, 128) || !validText(r.Area, 128) ||
		utf8.RuneCountInString(r.Department) > 64 || r.Capacity < 1 || r.Capacity > 2147483647 ||
		r.OpenHour < 0 || r.CloseHour > 24 || r.OpenHour >= r.CloseHour ||
		(r.Status != Active && r.Status != Disabled && r.Status != Retired) {
		return false
	}
	for _, seat := range r.Seats {
		if !stableID.MatchString(seat.ID) || !validText(seat.Label, 64) {
			return false
		}
	}
	return true
}

func validText(value string, limit int) bool {
	return strings.TrimSpace(value) != "" && utf8.RuneCountInString(value) <= limit
}

func sameRoom(a, b Room) bool {
	return a.ID == b.ID && a.Name == b.Name && a.Area == b.Area && a.Department == b.Department &&
		a.Capacity == b.Capacity && a.OpenHour == b.OpenHour && a.CloseHour == b.CloseHour &&
		a.Status == b.Status && slices.Equal(a.Seats, b.Seats)
}
