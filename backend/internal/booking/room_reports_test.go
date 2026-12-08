package booking_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"campus-resource-platform/backend/internal/booking"
	"campus-resource-platform/backend/internal/dev"
)

func TestDisplayCodeAndBookingHistory(t *testing.T) {
	h := setupHide(t)
	f := h.s.Catalog.(*dev.Fixture)
	f.Tokens["display"] = booking.Actor{ID: "manager", Areas: []string{"A楼"}, Permissions: []string{"room.display"}}
	f.Tokens["stats"] = booking.Actor{ID: "operator", Areas: []string{"A楼"}, Permissions: []string{"booking.stats"}}
	f.RoomsData = append(f.RoomsData,
		booking.Room{ID: "outside", Area: "B楼", Active: true},
		booking.Room{ID: "closed", Area: "A楼", Status: "DISABLED"})
	const path = "/m1/display/rooms/room-101/code"
	const stats = "/m1/stats?date=2030-01-10"
	for _, tc := range []struct {
		url, actor string
		status     int
	}{
		{path, "student-demo", 403}, {path, "stats", 403}, {"/m1/display/rooms", "student-demo", 403},
		{"/m1/display/rooms/outside/code", "display", 404}, {"/m1/display/rooms/closed/code", "display", 404},
		{stats, "student-demo", 403}, {stats, "display", 403}, {"/m1/stats?date=2030-02-30", "stats", 400},
	} {
		if status, _ := h.call("GET", tc.url, tc.actor, "", nil); status != tc.status {
			t.Fatalf("%s as %s returned %d, want %d", tc.url, tc.actor, status, tc.status)
		}
	}
	status, raw := h.call("GET", "/m1/display/rooms", "display", "", nil)
	var listed struct{ Data []struct{ ID string } }
	if status != 200 || json.Unmarshal(raw, &listed) != nil || len(listed.Data) != 1 || listed.Data[0].ID != "room-101" || bytes.Contains(raw, []byte(`"code"`)) {
		t.Fatal("display list must contain only scoped active rooms without codes")
	}

	fetch := func(day string) string {
		t.Helper()
		req, err := http.NewRequest("GET", h.server.URL+"/api/v1"+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer display")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var response struct {
			Data struct {
				Date, Code string
				ExpiresAt  time.Time
			}
		}
		if res.StatusCode != 200 || res.Header.Get("Cache-Control") != "private, no-store" || json.NewDecoder(res.Body).Decode(&response) != nil {
			t.Fatal("invalid display response")
		}
		v := response.Data
		if v.Date != day || len(v.Code) != 8 || !v.ExpiresAt.After(h.now) || v.ExpiresAt.In(h.s.Zone).Hour() != 0 {
			t.Fatal("invalid code or campus-day boundary")
		}
		return v.Code
	}
	h.now = h.now.Add(-8*time.Hour - time.Second)
	yesterday := fetch("2030-01-09")
	h.now = h.now.Add(time.Second)
	today := fetch("2030-01-10")
	if yesterday == today {
		t.Fatal("code did not rotate at midnight")
	}
	h.now = h.now.Add(8 * time.Hour)
	original := h.book("seat-101-01", 2, "first")
	h.book("seat-101-02", 2, "no-show")
	if _, body := h.call("GET", "/m1/bookings", "student-demo", "", nil); bytes.Contains(body, []byte(today)) {
		t.Fatal("booking leaked display code")
	}
	h.now = h.now.Add(105 * time.Minute)
	for _, tc := range []struct {
		actor, code string
		want        int
	}{
		{"student2", today, 404}, {"student-demo", yesterday, 400}, {"student-demo", today, 200}, {"student-demo", today, 200},
	} {
		status, _ := h.call("POST", "/m1/bookings/"+original+"/check-in", tc.actor, "", map[string]string{"code": tc.code})
		if status != tc.want {
			t.Fatalf("check-in returned %d, want %d", status, tc.want)
		}
	}
	h.now = h.now.Add(75 * time.Minute)
	if err := h.s.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	renewed := h.book("seat-101-01", 4, "second")
	if original == renewed || !h.listed(original) || !h.listed(renewed) {
		t.Fatal("new slot must create an independent booking and preserve history")
	}
	q := booking.BookRequest{RoomID: "room-101", SeatID: "seat-101-01", StartAt: h.now.Add(time.Hour), EndAt: h.now.Add(2 * time.Hour)}
	if status, _ := h.call("POST", "/m1/bookings", "student2", "busy", q); status != 409 {
		t.Fatalf("rebook occupied slot: %d", status)
	}
	status, raw = h.call("GET", stats, "stats", "", nil)
	var usage struct {
		Data []struct {
			ID                                   string
			BookedHours, CheckedInHours, NoShows int
		}
	}
	if status != 200 || json.Unmarshal(raw, &usage) != nil || len(usage.Data) != 2 || bytes.Contains(raw, []byte("userId")) {
		t.Fatal("expected aggregate usage for A楼 only")
	}
	a := usage.Data[0]
	if a.ID != "room-101" || a.BookedHours != 2 || a.CheckedInHours != 1 || a.NoShows != 1 || usage.Data[1].ID != "closed" {
		t.Fatalf("unexpected usage %+v", usage.Data)
	}
}
