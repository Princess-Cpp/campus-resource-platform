package m2_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"campus-resource-platform/backend/internal/m1"
	"campus-resource-platform/backend/internal/m2"
)

const impactTestCredential = "fictional-test-only-impact-credential"
const impactPath = "/internal/m2/maintenance-impacts"

func TestM2MaintenanceImpactHTTPReleaseAndReplay(t *testing.T) {
	for _, target := range []string{"CANCELLED", "TERMINATED"} {
		t.Run(target, func(t *testing.T) {
			h := setup(t)
			b := h.create("create-impact")
			b = h.action(b, "department-demo", "APPROVE", "approve-department")
			b = h.run(h.action(b, "venue-demo", "APPROVE", "approve-venue"))
			if b.Status != "APPROVED" {
				t.Fatalf("expected approved activity, got %s", b.Status)
			}
			if target == "TERMINATED" {
				h.now = b.StartAt
			}
			block := m1.Operation{OperationID: "maintenance-1", Action: "BLOCK_ROOM_MAINTENANCE", SourceModule: "M3",
				SourceBusinessID: "maintenance-workorder", SourceVersion: 1, RoomID: b.RoomID}
			status, raw := h.request("POST", "/internal/resources/operations", "m3-service", block.OperationID, block)
			var body struct{ Data m1.Receipt }
			if status != http.StatusOK || json.Unmarshal(raw, &body) != nil || body.Data.OperationStatus != "CONFIRMED" {
				t.Fatalf("could not establish maintenance block by HTTP: %d %s", status, raw)
			}
			event := m2.MaintenanceImpact{
				EventID: "m2-impact-1", Type: "ROOM_MAINTENANCE_STARTED", RoomID: b.RoomID,
				SourceModule: "M3", SourceBusinessID: block.SourceBusinessID, SourceVersion: 1,
				ApplicationID: b.ID, ApplicationSourceVersion: b.SourceVersion, OccurredAt: h.now, CorrelationID: "trace",
			}
			h.code(http.StatusUnauthorized, "UNAUTHENTICATED", "POST", impactPath, "student-demo", "", event)
			// A late event with a stale application source version is durable
			// but may not release the currently approved source.
			stale := event
			stale.EventID = "stale-impact"
			stale.ApplicationSourceVersion++
			h.code(http.StatusAccepted, "", "POST", impactPath, impactTestCredential, "", stale)
			if err := h.s.Tick(context.Background()); err != nil {
				t.Fatal(err)
			}
			if current := h.get(b.ID); current.Status != "APPROVED" || current.SyncStatus != "IDLE" {
				t.Fatalf("stale event modified activity: %s %s", current.Status, current.SyncStatus)
			}
			for range 2 {
				h.code(http.StatusAccepted, "", "POST", impactPath, impactTestCredential, "", event)
			}
			conflict := event
			conflict.SourceBusinessID = "another-workorder"
			h.code(http.StatusConflict, "IDEMPOTENCY_CONFLICT", "POST", impactPath, impactTestCredential, "", conflict)

			// Construct a fresh service to prove the accepted event survives a restart.
			receiver := m2.New(h.db, h.directory, &m2.HTTPResources{BaseURL: h.server.URL, Token: "m2-service"})
			receiver.Now = func() time.Time { return h.now }
			if err := receiver.Tick(context.Background()); err != nil {
				t.Fatal(err)
			}
			pending := h.get(b.ID)
			if pending.Status != "APPROVED" || pending.SyncStatus != "PENDING" {
				t.Fatalf("release confirmed prematurely: %s %s", pending.Status, pending.SyncStatus)
			}
			for range 2 {
				if err := receiver.Tick(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			if final := h.get(b.ID); final.Status != target || final.SyncStatus != "IDLE" {
				t.Fatalf("want %s/IDLE, got %s/%s", target, final.Status, final.SyncStatus)
			}
			var activityActive, maintenanceActive bool
			if err := h.db.QueryRow("SELECT active FROM m1_sources WHERE module='M2' AND business_id=?", b.ID).Scan(&activityActive); err != nil {
				t.Fatal(err)
			}
			if err := h.db.QueryRow("SELECT active FROM m1_sources WHERE module='M3' AND business_id=?", block.SourceBusinessID).Scan(&maintenanceActive); err != nil {
				t.Fatal(err)
			}
			if activityActive || !maintenanceActive {
				t.Fatalf("release crossed source boundary: M2=%t M3=%t", activityActive, maintenanceActive)
			}
			var audit, outbox int
			if err := h.db.QueryRow("SELECT COUNT(*) FROM m2_events WHERE application_id=? AND action='MAINTENANCE_CANCEL'", b.ID).Scan(&audit); err != nil {
				t.Fatal(err)
			}
			if err := h.db.QueryRow("SELECT COUNT(*) FROM m2_outbox WHERE application_id=? AND kind='MAINTENANCE_CANCEL'", b.ID).Scan(&outbox); err != nil {
				t.Fatal(err)
			}
			if audit != 1 || outbox != 1 {
				t.Fatalf("event replay duplicated audit or outbox: %d %d", audit, outbox)
			}
		})
	}
}
