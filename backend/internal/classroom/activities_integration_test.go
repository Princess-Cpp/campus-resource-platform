package classroom_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"campus-resource-platform/backend/internal/booking"
	"campus-resource-platform/backend/internal/classroom"
)

func (h *harness) activities(token, query string) classroom.Page {
	h.t.Helper()
	status, raw := h.request("GET", "/m2/activities"+query, token, "", nil)
	var result struct{ Data classroom.Page }
	if status != 200 || json.Unmarshal(raw, &result) != nil {
		h.t.Fatalf("activities: %d %s", status, raw)
	}
	return result.Data
}

func TestM2VenueActivitiesAndRedaction(t *testing.T) {
	h := setup(t)
	b := h.create("activity")
	h.code(401, "UNAUTHENTICATED", "GET", "/m2/activities", "", "", nil)
	for _, actor := range []string{"student-demo", "department-demo"} {
		h.code(403, "FORBIDDEN", "GET", "/m2/activities", actor, "", nil)
	}
	h.code(400, "INVALID_INPUT", "GET", "/m2/activities?pageSize=101", "venue-demo", "", nil)
	h.code(400, "INVALID_INPUT", "GET", "/m2/activities?status=SUBMITTED", "venue-demo", "", nil)
	dep := h.action(b, "department-demo", "APPROVE", "dep")
	replay := h.action(b, "department-demo", "APPROVE", "dep")
	pending := h.action(dep, "venue-demo", "APPROVE", "final")
	if dep.Snapshot.ContactRef != "" || replay.Snapshot.ContactRef != "" || pending.Snapshot.ContactRef != "" {
		t.Fatal("approval or replay exposed the owner's contact reference")
	}
	if h.activities("venue-demo", "").Total != 0 {
		t.Fatal("pending resource confirmation appeared as approved")
	}
	b = h.run(pending)
	if b.Snapshot.ContactRef != "campus-email" || b.Status != "APPROVED" {
		t.Fatal("approval lost the owner's saved details")
	}
	page := h.activities("venue-demo", "?roomId=room-101&from=2030-01-11&to=2030-01-11")
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != b.ID || page.Items[0].Snapshot.ContactRef != "" {
		t.Fatalf("incorrect venue list: %+v", page)
	}
	if h.activities("venue-demo", "?roomId=room-102").Total != 0 || h.activities("other-area", "").Total != 0 {
		t.Fatal("room filter or area isolation failed")
	}
	venue := h.directory.Tokens["venue-demo"]
	late := venue
	late.ID = "joined-after-approval"
	h.directory.Tokens["late"] = late
	moved := venue
	moved.Areas = []string{"B楼"}
	h.directory.Tokens["moved"] = moved
	for _, actor := range []string{"moved", "late"} {
		if h.activities(actor, "").Total != 0 {
			t.Fatalf("unexpected visibility for %s", actor)
		}
		h.code(404, "NOT_FOUND", "GET", "/m2/applications/"+b.ID, actor, "", nil)
	}
	q := classroom.ActionRequest{Action: "TERMINATE", ExpectedVersion: b.Version, Comment: "临时安全检查"}
	path := "/m2/applications/" + b.ID + "/actions"
	for _, at := range []time.Time{b.StartAt.Add(-time.Nanosecond), b.EndAt} {
		h.now = at
		h.code(409, "INVALID_STATE", "POST", path, "venue-demo", "outside", q)
	}
	h.now = b.StartAt
	readOnly := venue
	readOnly.Permissions = []string{"approval.final"}
	h.directory.Tokens["read-only"] = readOnly
	owner := h.directory.Tokens["student-demo"]
	owner.Permissions, owner.Areas = venue.Permissions, venue.Areas
	h.directory.Tokens["self"] = owner
	for _, actor := range []string{"self", "read-only", "department-demo"} {
		h.code(403, "FORBIDDEN", "POST", path, actor, "forbidden", q)
	}
	q.Comment = "  "
	h.code(409, "INVALID_STATE", "POST", path, "venue-demo", "missing", q)
	q.Comment = "临时安全检查"
	stop := h.application("POST", path, "venue-demo", "stop", q)
	if stop.Snapshot.ContactRef != "" || stop.SyncStatus != "PENDING" || h.activities("venue-demo", "").Total != 1 {
		t.Fatal("termination must remain visible until release is confirmed")
	}
	done := h.run(stop)
	replay = h.application("POST", path, "venue-demo", "stop", q)
	if done.Status != "TERMINATED" || replay.Status != done.Status || replay.Snapshot.ContactRef != "" || h.activities("venue-demo", "").Total != 0 {
		t.Fatal("terminal state or replay did not match the confirmed release")
	}
}

// Advance M1 through its public API so M2's next release gets an immutable
// VERSION_CONFLICT receipt. No M1 table is modified directly by this fixture.
func (h *harness) releaseConflict(terminate bool) classroom.Application {
	h.t.Helper()
	b := h.create("drift")
	b = h.run(h.action(h.action(b, "department-demo", "APPROVE", "dep"), "venue-demo", "APPROVE", "final"))
	extra := booking.Operation{OperationID: booking.ID(), SourceBusinessID: b.ID, SourceModule: "M2", Action: "RELEASE_SOURCE", SourceVersion: b.SourceVersion + 4, RoomID: b.RoomID}
	if status, raw := h.request("POST", "/internal/resources/operations", testM2ServiceToken, extra.OperationID, extra); status != 200 {
		h.t.Fatalf("advance source: %d %s", status, raw)
	}
	if terminate {
		h.now = b.StartAt
		b = h.run(h.action(b, "venue-demo", "TERMINATE", "stop"))
	} else {
		b = h.run(h.action(b, "student-demo", "CANCEL", "cancel"))
	}
	if b.Status != "APPROVED" || b.SyncStatus != "FAILED" || b.LastError != "VERSION_CONFLICT" {
		h.t.Fatalf("expected a definitive release conflict, got %+v", b)
	}
	return b
}

func TestM2ReleaseVersionRecovery(t *testing.T) {
	h := setup(t)
	b := h.releaseConflict(false)
	path := "/m2/applications/" + b.ID + "/retry"
	body := map[string]any{"expectedVersion": b.Version}
	h.code(403, "FORBIDDEN", "POST", path, "department-demo", "", body)
	h.code(404, "NOT_FOUND", "POST", path, "student2", "", body)
	if !b.CanRetry {
		t.Fatal("owner cannot resolve their cancellation")
	}
	retry := h.application("POST", path, "student-demo", "", body)
	h.code(409, "VERSION_CONFLICT", "POST", path, "student-demo", "", body)
	if retry.OperationID == b.OperationID || retry.SourceVersion != 6 || retry.SyncStatus != "PENDING" || retry.Status != "APPROVED" {
		t.Fatalf("incorrect release retry: %+v", retry)
	}
	done := h.run(retry)
	if done.Status != "CANCELLED" || done.SyncStatus != "IDLE" || done.LastError != "" {
		t.Fatalf("failed to recover: %+v", done)
	}
	receipt, found, err := h.s.Resources.Lookup(context.Background(), b.OperationID)
	if err != nil || !found || receipt.ErrorCode != "VERSION_CONFLICT" {
		t.Fatal("original failure receipt was lost")
	}
	var n int
	if err := h.db.QueryRow("SELECT COUNT(*) FROM m2_operations WHERE application_id=? AND state='DONE'", b.ID).Scan(&n); err != nil || n != 3 {
		t.Fatalf("want exactly the hold, failed release and replacement release, got %d (%v)", n, err)
	}
}

func TestM2ConcurrentReleaseRecovery(t *testing.T) {
	h := setup(t)
	b := h.releaseConflict(false)
	results := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() {
			status, _ := h.request("POST", "/m2/applications/"+b.ID+"/retry", "student-demo", "", map[string]any{"expectedVersion": b.Version})
			results <- status
		}()
	}
	first, second := <-results, <-results
	if !((first == 200 && second == 409) || (second == 200 && first == 409)) {
		t.Fatalf("expected exactly one accepted retry, got %d and %d", first, second)
	}
	var pending int
	if err := h.db.QueryRow("SELECT COUNT(*) FROM m2_operations WHERE application_id=? AND state='PENDING'", b.ID).Scan(&pending); err != nil || pending != 1 {
		t.Fatalf("expected one pending release, got %d (%v)", pending, err)
	}
	if done := h.run(h.get(b.ID)); done.Status != "CANCELLED" || done.SyncStatus != "IDLE" {
		t.Fatal("concurrent retry did not converge")
	}
}

func TestM2TerminationConflictRequiresAuthorizedRetry(t *testing.T) {
	h := setup(t)
	b := h.releaseConflict(true)
	path := "/m2/applications/" + b.ID
	body := map[string]any{"expectedVersion": b.Version}
	if b.CanRetry || !h.application("GET", path, "venue-demo", "", nil).CanRetry {
		t.Fatal("incorrect retry permissions on details")
	}
	h.code(403, "FORBIDDEN", "POST", path+"/retry", "student-demo", "", body)
	retry := h.application("POST", path+"/retry", "venue-demo", "", body)
	if retry.Snapshot.ContactRef != "" || h.run(retry).Status != "TERMINATED" {
		t.Fatal("termination retry leaked contact or lost its original intent")
	}
}

func TestM2ReleaseRecoveryFailsClosed(t *testing.T) {
	h := setup(t)
	b := h.releaseConflict(false)
	path := "/m2/applications/" + b.ID + "/retry"
	body := map[string]any{"expectedVersion": b.Version}
	real := h.s.Resources
	receipt, found, err := real.Lookup(context.Background(), b.OperationID)
	if err != nil || !found {
		t.Fatal("missing original receipt")
	}
	for _, scenario := range []string{"missing-receipt", "wrong-room", "stale-version", "different-module", "duplicate-source"} {
		t.Run(scenario, func(t *testing.T) {
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if scenario == "missing-receipt" {
					http.NotFound(w, r)
					return
				}
				if r.URL.Path != "/api/v1/internal/resources/sources" {
					json.NewEncoder(w).Encode(map[string]any{"data": receipt})
					return
				}
				source := map[string]any{"sourceModule": "M2", "sourceBusinessId": b.ID, "roomId": b.RoomID, "sourceVersion": 5, "active": true, "kind": "ROOM"}
				list := []any{source}
				switch scenario {
				case "wrong-room":
					source["roomId"] = "another-room"
				case "stale-version":
					source["sourceVersion"] = 1
				case "different-module":
					source["sourceModule"] = "M3"
				case "duplicate-source":
					list = append(list, source)
				}
				json.NewEncoder(w).Encode(map[string]any{"data": list})
			}))
			defer proxy.Close()
			h.s.Resources = &classroom.HTTPResources{BaseURL: proxy.URL, Token: testM2ServiceToken}
			if scenario == "missing-receipt" {
				h.code(503, "DEPENDENCY_UNAVAILABLE", "POST", path, "student-demo", "", body)
			} else {
				h.code(409, "VERSION_CONFLICT", "POST", path, "student-demo", "", body)
			}
			if current := h.get(b.ID); current.OperationID != b.OperationID || current.Version != b.Version || current.SyncStatus != "FAILED" {
				t.Fatal("unsafe replacement after inconclusive resource check")
			}
		})
	}
}
