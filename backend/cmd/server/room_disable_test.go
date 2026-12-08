package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"campus-resource-platform/backend/internal/booking"
	"campus-resource-platform/backend/internal/classroom"
	"campus-resource-platform/backend/internal/common/catalog"
	"campus-resource-platform/backend/internal/dev"
	"campus-resource-platform/backend/migrations"
)

// Drive both sides of the event over HTTP with a controlled clock so the
// exact boundary between a future and an in-progress activity is repeatable.
func TestAdministratorDisablesOccupiedRooms(t *testing.T) {
	ctx := context.Background()
	dsn := os.Getenv("CATALOG_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated MySQL required")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name string
	if err = db.QueryRow("SELECT DATABASE()").Scan(&name); err != nil || name != "campus_catalog_check" {
		t.Fatal("isolated catalog database required")
	}
	if err = migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	store := catalog.Store{DB: db}
	personal, activity, empty := booking.ID(), booking.ID(), booking.ID()
	rooms := []catalog.Room{}
	for _, id := range []string{personal, activity, empty} {
		rooms = append(rooms, catalog.Room{ID: id, Name: id, Area: "A楼", Capacity: 30, OpenHour: 8, CloseHour: 22, Status: catalog.Active, Seats: []catalog.Seat{{ID: id, Label: "A1", Active: true}}})
	}
	raw, err := json.Marshal(rooms)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Provision(ctx, bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
	resource := booking.New(db, m1Catalog{Store: store}, []byte("fixture-only-code-secret"))
	now := time.Date(2030, 1, 10, 0, 0, 0, 0, time.UTC)
	resource.Now = func() time.Time { return now }
	student := booking.Actor{ID: "student-" + personal, Department: "CS", Permissions: []string{"booking.create"}}
	admin := booking.Actor{ID: "test-admin", Areas: []string{"A楼"}, Permissions: []string{"room.disable", "room.force_disable", "room.enable"}}
	router := resource.Router(func(ctx context.Context, token string) (booking.Actor, error) {
		switch token {
		case "student-demo":
			return student, nil
		case "admin":
			return admin, nil
		case "m2":
			return booking.Actor{Service: "M2"}, nil
		case "other-area":
			a := admin
			a.Areas = []string{"B楼"}
			return a, nil
		case "ordinary":
			a := admin
			a.Permissions = []string{"room.disable"}
			return a, nil
		}
		return booking.Actor{}, fmt.Errorf("unknown test account")
	})
	server := httptest.NewServer(router)
	defer server.Close()
	d, err := dev.LoadClassroom("../../dev-fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	d.RoomData[0].ID = activity
	m2 := classroom.New(db, d, &classroom.HTTPResources{BaseURL: server.URL, Token: "m2"})
	m2.Now = resource.Now
	const token = "local-test-m1-impact-sender-token-32"
	if err = m2.RegisterMaintenanceImpacts(router, token); err != nil {
		t.Fatal(err)
	}
	resource.ImpactSender, err = booking.NewHTTPImpactSender(server.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	start, end := now.Add(2*time.Hour), now.Add(3*time.Hour)
	b, err := resource.Book(ctx, student, booking.BookRequest{RoomID: personal, SeatID: personal, StartAt: start, EndAt: end}, booking.ID(), "trace")
	if err != nil {
		t.Fatal(err)
	}
	requester := d.Tokens["student-demo"]
	a, err := m2.Create(ctx, requester, "student-demo", classroom.CreateRequest{RoomID: activity, StartAt: start, EndAt: end, Purpose: "测试教室停用对已开始活动的影响", Attendees: 2, ContactRef: "campus-email"}, booking.ID(), "trace")
	if err != nil {
		t.Fatal(err)
	}
	for _, approver := range []string{"department-demo", "venue-demo"} {
		a, err = m2.Action(ctx, d.Tokens[approver], a.ID, classroom.ActionRequest{Action: "APPROVE", ExpectedVersion: a.Version, Comment: "同意"}, booking.ID(), "trace")
		if err != nil {
			t.Fatal(err)
		}
	}
	if err = m2.RunOperation(ctx, a.OperationID); err != nil {
		t.Fatal(err)
	}
	now = start
	if _, err = resource.Change(ctx, student, b.ID, "CHECK_IN", resource.Code(personal, now), "trace"); err != nil {
		t.Fatal(err)
	}
	disable := func(room, as string, force bool, expected int, code string) {
		t.Helper()
		var result struct {
			Error struct{ Code string }
			Data  struct{ Status string }
		}
		status := catalogPOST(t, server, "/admin/rooms/"+room+"/disable", as, booking.ID(), map[string]any{"reason": "消防检查", "force": force}, &result)
		if status != expected || result.Error.Code != code || status == 200 && result.Data.Status != "DISABLED" {
			t.Fatalf("disable %s: HTTP %d %+v", as, status, result)
		}
	}
	disable(empty, "ordinary", false, 200, "")
	disable(personal, "other-area", true, 403, "FORBIDDEN")
	disable(personal, "ordinary", true, 403, "FORBIDDEN")
	for _, room := range []string{personal, activity} {
		disable(room, "ordinary", false, 409, "ROOM_IN_USE")
		disable(room, "admin", true, 200, "")
		disable(room, "admin", true, 200, "")
	}
	if err = resource.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if err = resource.DeliverMaintenanceImpacts(ctx); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err = m2.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	final, err := m2.Get(ctx, requester, a.ID)
	if err != nil || final.Status != "TERMINATED" || final.SyncStatus != "IDLE" {
		t.Fatalf("activity: %+v %v", final, err)
	}
	var status, reason string
	if err = db.QueryRow("SELECT status,reason FROM m1_bookings WHERE id=?", b.ID).Scan(&status, &reason); err != nil || status != "CANCELLED" || reason != "ROOM_DISABLED" {
		t.Fatalf("booking: %s %s %v", status, reason, err)
	}
	for _, check := range []struct {
		query, id string
		want      int
	}{
		{"SELECT COUNT(*) FROM m1_violations WHERE booking_id=?", b.ID, 0},
		{"SELECT COUNT(*) FROM m1_outbox WHERE booking_id=? AND kind='CANCELLED'", b.ID, 1},
		{"SELECT COUNT(*) FROM d_room_disables WHERE room_id=?", activity, 1},
		{"SELECT COUNT(*) FROM m2_outbox WHERE application_id=? AND kind='ROOM_DISABLED'", a.ID, 1},
		{"SELECT COUNT(*) FROM m2_maintenance_impacts WHERE application_id=? AND state='DONE'", a.ID, 1},
		{"SELECT COUNT(*) FROM m1_sources WHERE business_id=? AND active=1", a.ID, 0},
	} {
		var n int
		if err = db.QueryRow(check.query, check.id).Scan(&n); err != nil || n != check.want {
			t.Fatalf("%s: %d want %d (%v)", check.query, n, check.want, err)
		}
	}
	enable := func(room, as string, expected int, code, want string) {
		t.Helper()
		var result struct {
			Error struct{ Code string }
			Data  struct{ Status string }
		}
		status := catalogPOST(t, server, "/admin/rooms/"+room+"/enable", as, booking.ID(), map[string]any{"reason": "检查完成，恢复开放"}, &result)
		if status != expected || result.Error.Code != code || status == 200 && result.Data.Status != want {
			t.Fatalf("enable %s as %s: HTTP %d %+v", room, as, status, result)
		}
	}
	enable(personal, "student-demo", 403, "FORBIDDEN", "")
	enable(personal, "other-area", 403, "FORBIDDEN", "")
	enable(personal, "ordinary", 403, "FORBIDDEN", "")
	// An active M3 source keeps the room closed until independent acceptance releases it.
	if _, err = db.ExecContext(ctx, "INSERT INTO m1_sources(module,business_id,room_id,seat_id,version,active,kind,created_at) VALUES ('M3',?,?,? ,1,1,'ROOM',?)", activity, activity, activity, now); err != nil {
		t.Fatal(err)
	}
	enable(activity, "admin", 409, "ROOM_UNDER_MAINTENANCE", "")
	if _, err = db.ExecContext(ctx, "UPDATE m1_sources SET active=0 WHERE module='M3' AND business_id=?", activity); err != nil {
		t.Fatal(err)
	}
	enable(personal, "admin", 200, "", "ACTIVE")
	enable(personal, "admin", 200, "", "ACTIVE")
	enable(activity, "admin", 200, "", "ACTIVE")
	now = start.Add(-3 * time.Hour)
	reopened, err := resource.Book(ctx, student, booking.BookRequest{RoomID: personal, SeatID: personal, StartAt: start, EndAt: end}, booking.ID(), "trace")
	if err != nil || reopened.Status != "RESERVED" {
		t.Fatalf("reopened room must accept the cancelled slot again: %+v %v", reopened, err)
	}
	for _, check := range []struct {
		query, id string
		want      string
	}{
		{"SELECT status FROM d_catalog_rooms WHERE id=?", empty, "DISABLED"},
		{"SELECT status FROM d_catalog_rooms WHERE id=?", personal, "ACTIVE"},
		{"SELECT COUNT(*) FROM d_catalog_seats WHERE room_id=? AND active=1", personal, "1"},
		{"SELECT COUNT(*) FROM d_room_enables WHERE room_id=? AND actor_id='test-admin'", personal, "1"},
		{"SELECT COUNT(*) FROM d_room_disables WHERE room_id=?", personal, "1"},
	} {
		var got string
		if err = db.QueryRowContext(ctx, check.query, check.id).Scan(&got); err != nil || got != check.want {
			t.Fatalf("%s: %q want %q (%v)", check.query, got, check.want, err)
		}
	}
}
