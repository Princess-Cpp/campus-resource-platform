package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"campus-resource-platform/backend/internal/booking"
	"campus-resource-platform/backend/internal/common/catalog"
	"campus-resource-platform/backend/migrations"
)

func TestSQLCatalogResourceOperations(t *testing.T) {
	dsn := os.Getenv("CATALOG_TEST_DSN")
	if dsn == "" {
		t.Skip("CATALOG_TEST_DSN not set; requires isolated MySQL database")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	var name string
	if err := db.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "campus_catalog_check" {
		t.Fatal("catalog test requires campus_catalog_check")
	}
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}

	store := catalog.Store{DB: db}
	sqlCatalog := m1Catalog{Store: store}
	now := time.Date(2030, 1, 10, 0, 0, 0, 0, time.UTC)
	start, end, deadline := now.Add(2*time.Hour), now.Add(3*time.Hour), now.Add(time.Hour)
	for _, tc := range []struct {
		name          string
		status        catalog.Status
		contradictory bool
		wantHold      bool
		wantBlock     bool
	}{
		{name: "active", status: catalog.Active, wantHold: true, wantBlock: true},
		{name: "disabled", status: catalog.Disabled, wantBlock: true},
		{name: "retired", status: catalog.Retired},
		{name: "active_with_false_flag", status: catalog.Active, contradictory: true},
		{name: "disabled_with_true_flag", status: catalog.Disabled, contradictory: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			roomID := booking.ID()
			seatID := roomID + "-seat"
			raw, err := json.Marshal([]catalog.Room{{
				ID: roomID, Name: tc.name, Area: "test-area", Capacity: 30, Status: tc.status,
				OpenHour: 8, CloseHour: 22, Seats: []catalog.Seat{{ID: seatID, Label: "A1", Active: true}},
			}})
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Provision(ctx, bytes.NewReader(raw)); err != nil {
				t.Fatal(err)
			}
			rooms, err := sqlCatalog.Rooms(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(rooms, func(room booking.Room) bool { return room.ID == roomID })
			if i == -1 || rooms[i].Status != string(tc.status) || rooms[i].Active != (tc.status == catalog.Active) {
				t.Fatalf("SQL catalog did not preserve %s with its derived active flag", tc.status)
			}
			var directory booking.Catalog = sqlCatalog
			if tc.contradictory {
				// SQL persists one status. Inject an inconsistent legacy flag
				// at the provider boundary while keeping the real SQL reads.
				directory = contradictoryCatalog{Catalog: sqlCatalog, roomID: roomID}
			}
			s := booking.New(db, directory, []byte("fictional-local-test-signing-secret"))
			s.Now = func() time.Time { return now }
			server := httptest.NewServer(s.Router(func(_ context.Context, token string) (booking.Actor, error) {
				switch token {
				case "M2", "M3":
					return booking.Actor{Service: token}, nil
				case "student":
					return booking.Actor{ID: "student", Permissions: []string{"booking.create"}}, nil
				default:
					return booking.Actor{}, fmt.Errorf("unknown test actor")
				}
			}))
			t.Cleanup(server.Close)

			hold := booking.Operation{OperationID: booking.ID(), Action: "HOLD_ROOM_INTERVAL", SourceModule: "M2",
				SourceBusinessID: booking.ID(), SourceVersion: 1, RoomID: roomID,
				StartAt: &start, EndAt: &end, DeadlineAt: &deadline}
			checkCatalogOperation(t, server, hold, tc.wantHold)
			if tc.wantHold {
				checkCatalogOperation(t, server, releaseCatalogOperation(hold), true)
			}
			block := booking.Operation{OperationID: booking.ID(), Action: "BLOCK_ROOM_MAINTENANCE", SourceModule: "M3",
				SourceBusinessID: booking.ID(), SourceVersion: 1, RoomID: roomID}
			checkCatalogOperation(t, server, block, tc.wantBlock)
			if tc.wantBlock {
				checkCatalogSource(t, db, block, true)
				checkCatalogOperation(t, server, releaseCatalogOperation(block), true)
			}
			checkCatalogSource(t, db, block, false)
			if !tc.wantHold {
				var response struct{ Error struct{ Code string } }
				code := catalogPOST(t, server, "/m1/bookings", "student", booking.ID(),
					booking.BookRequest{RoomID: roomID, SeatID: seatID, StartAt: start, EndAt: end}, &response)
				if code != http.StatusConflict || response.Error.Code != "RESOURCE_UNAVAILABLE" {
					t.Fatalf("booking after resource operations: HTTP %d %q", code, response.Error.Code)
				}
			}
			var persisted catalog.Status
			if err := db.QueryRowContext(ctx, "SELECT status FROM d_catalog_rooms WHERE id=?", roomID).Scan(&persisted); err != nil {
				t.Fatal(err)
			}
			if persisted != tc.status {
				t.Fatalf("resource operation changed directory status to %s", persisted)
			}
		})
	}
}

func checkCatalogSource(t *testing.T, db *sql.DB, op booking.Operation, wantActive bool) {
	t.Helper()
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM m1_sources WHERE module=? AND business_id=? AND active=1",
		op.SourceModule, op.SourceBusinessID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if (count == 1) != wantActive {
		t.Fatalf("%s: active source count=%d, want active=%t", op.Action, count, wantActive)
	}
}

type contradictoryCatalog struct {
	booking.Catalog
	roomID string
}

func (c contradictoryCatalog) Rooms(ctx context.Context, tx *sql.Tx) ([]booking.Room, error) {
	rooms, err := c.Catalog.Rooms(ctx, tx)
	if err != nil {
		return nil, err
	}
	for i := range rooms {
		if rooms[i].ID == c.roomID {
			rooms[i].Active = !rooms[i].Active
		}
	}
	return rooms, nil
}

func releaseCatalogOperation(op booking.Operation) booking.Operation {
	return booking.Operation{OperationID: booking.ID(), Action: "RELEASE_SOURCE", SourceModule: op.SourceModule,
		SourceBusinessID: op.SourceBusinessID, SourceVersion: op.SourceVersion + 1, RoomID: op.RoomID}
}

func checkCatalogOperation(t *testing.T, server *httptest.Server, op booking.Operation, allow bool) {
	t.Helper()
	var response struct {
		Data  booking.Receipt
		Error struct{ Code string }
	}
	code := catalogPOST(t, server, "/internal/resources/operations", op.SourceModule, op.OperationID, op, &response)
	wantHTTP, wantStatus, wantCode := http.StatusConflict, "FAILED", "RESOURCE_UNAVAILABLE"
	if allow {
		wantHTTP, wantStatus, wantCode = http.StatusOK, "CONFIRMED", ""
	}
	if code != wantHTTP || response.Data.OperationStatus != wantStatus || response.Error.Code != wantCode {
		t.Fatalf("%s: HTTP %d receipt=%s error=%q, want %d %s %q", op.Action,
			code, response.Data.OperationStatus, response.Error.Code, wantHTTP, wantStatus, wantCode)
	}
}

func catalogPOST(t *testing.T, server *httptest.Server, path, token, key string, body, result any) int {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1"+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Idempotency-Key", key)
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(result); err != nil {
		t.Fatalf("%s: HTTP %d: %v", path, res.StatusCode, err)
	}
	return res.StatusCode
}
