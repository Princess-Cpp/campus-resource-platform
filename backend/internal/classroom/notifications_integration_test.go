package classroom_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"campus-resource-platform/backend/internal/common/outbox"
)

func TestApplicationInboxScopeAndRetry(t *testing.T) {
	h := setup(t)
	b := h.create("notify")
	type notice struct {
		EventID, ApplicationID, Kind, Status string
		ReadAt                               *time.Time
	}
	list := func(actor string) []notice {
		t.Helper()
		status, raw := h.request("GET", "/m2/notifications", actor, "", nil)
		var res struct{ Data []notice }
		if status != 200 || json.Unmarshal(raw, &res) != nil {
			t.Fatalf("%d %s", status, raw)
		}
		return res.Data
	}
	dep := list("department-demo")
	if len(dep) != 1 || dep[0].ApplicationID != b.ID || len(list("other-dept")) != 0 || len(list("venue-demo")) != 0 {
		t.Fatal("wrong recipient", dep)
	}
	path := "/m2/notifications/" + dep[0].EventID + "/read"
	if res, _ := h.request("POST", path, "student-demo", "", nil); res != 404 {
		t.Fatal(res)
	}
	for i := 0; i < 2; i++ {
		if res, _ := h.request("POST", path, "department-demo", "", nil); res != 200 {
			t.Fatal(res)
		}
	}
	if list("department-demo")[0].ReadAt == nil || list("student-demo")[0].ReadAt != nil {
		t.Fatal("incorrect read ownership")
	}
	b = h.action(b, "department-demo", "APPROVE", "approve")
	if len(list("department-demo")) != 0 || len(list("venue-demo")) != 1 {
		t.Fatal("stale or missing task")
	}
	if res, _ := h.request("POST", path, "department-demo", "", nil); res != 404 {
		t.Fatal("obsolete task still readable")
	}
	q := outbox.Applications(h.db, h.s.Now)
	ctx := context.Background()
	if err := q.Dispatch(ctx, func(ctx context.Context, e outbox.Event) error {
		a, err := h.directory.Authenticate(ctx, "department-demo")
		if err != nil {
			return err
		}
		if e.Recipient == a.ID {
			ok, err := h.s.NotificationCurrent(ctx, a, e.ID)
			if err != nil || ok {
				t.Error("stale task eligible for delivery", err)
			}
			return outbox.ErrSuppressed
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if list("venue-demo")[0].Status != "DELIVERED" {
		t.Fatal("venue missing mail acknowledgement")
	}
	b = h.run(h.action(b, "venue-demo", "APPROVE", "final"))
	if b.Status != "APPROVED" || len(list("venue-demo")) != 0 || len(list("student-demo")) < 3 {
		t.Fatal("approval did not close task or inform student")
	}
}
