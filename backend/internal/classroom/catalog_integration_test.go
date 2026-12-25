package classroom_test

import (
	"context"
	"strings"
	"testing"

	"campus-resource-platform/backend/internal/common/catalog"
	"campus-resource-platform/backend/internal/dev"
)

func TestCatalogPersistsLifecycleAndScopesReporting(t *testing.T) {
	h := setup(t)
	for _, stmt := range []string{"DELETE FROM d_catalog_seats", "DELETE FROM d_catalog_rooms"} {
		if _, err := h.db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	store := catalog.Store{DB: h.db}
	if err := dev.SeedCatalogDevelopment(ctx, store); err != nil {
		t.Fatal(err)
	}
	// Test arrangement uses only the dedicated isolated database.
	if _, err := h.db.Exec("UPDATE d_catalog_rooms SET status='DISABLED' WHERE id='room-101'"); err != nil {
		t.Fatal(err)
	}
	const manifest = `[
		{"id":"retired","name":"Retired","area":"A楼","capacity":20,"status":"RETIRED","openHour":8,"closeHour":22},
		{"id":"private","name":"Private","area":"B楼","department":"EE","capacity":10,"status":"ACTIVE","openHour":8,"closeHour":22}
	]`
	for range 2 {
		if err := store.Provision(ctx, strings.NewReader(manifest)); err != nil {
			t.Fatal(err)
		}
	}
	if err := dev.SeedCatalogDevelopment(ctx, store); err != nil {
		t.Fatal(err)
	}
	freshStore := catalog.Store{DB: h.db}
	rooms, err := freshStore.ReportableRooms(ctx, "CS", nil)
	if err != nil || len(rooms) != 1 || rooms[0].ID != "room-101" ||
		rooms[0].Status != catalog.Disabled || rooms[0].Capacity != 30 || len(rooms[0].Seats) != 30 {
		t.Fatalf("reportable room or retained lifecycle differs: %+v %v", rooms, err)
	}
	rooms, err = freshStore.ReportableRooms(ctx, "CS", []string{"B楼"})
	if err != nil || len(rooms) != 2 || rooms[0].ID != "private" || rooms[1].ID != "room-101" {
		t.Fatalf("scoped reporting directory differs: %+v %v", rooms, err)
	}
	const conflicting = `[
		{"id":"new-room","name":"New room","area":"B楼","capacity":12,"status":"ACTIVE","openHour":8,"closeHour":22},
		{"id":"room-101","name":"Different name","area":"A楼","capacity":30,"status":"ACTIVE","openHour":8,"closeHour":22}
	]`
	if err := store.Provision(ctx, strings.NewReader(conflicting)); err == nil {
		t.Fatal("provisioning overwrote an existing room")
	}
	all, err := freshStore.Rooms(ctx, nil)
	if err != nil || len(all) != 3 {
		t.Fatalf("conflicting manifest left partial data: %+v %v", all, err)
	}
}
