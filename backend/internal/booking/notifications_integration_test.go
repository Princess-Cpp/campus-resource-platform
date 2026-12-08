package booking_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"campus-resource-platform/backend/internal/common/outbox"
)

func TestBookingInboxAndDelivery(t *testing.T) {
	h := setupHide(t)
	id := h.book("seat-101-01", 2, "inbox")
	ctx := context.Background()
	q := outbox.Bookings(h.db, h.s.Now)
	type notice struct {
		EventID, Kind, Status string
		ReadAt                *time.Time
	}
	list := func() []notice {
		t.Helper()
		status, raw := h.call("GET", "/m1/notifications", "student-demo", "", nil)
		var res struct{ Data []notice }
		if status != 200 || json.Unmarshal(raw, &res) != nil {
			t.Fatalf("inbox: %d %s", status, raw)
		}
		return res.Data
	}
	if data := list(); len(data) != 1 || data[0].Kind != "CREATED" || data[0].ReadAt != nil {
		t.Fatalf("missing creation: %+v", data)
	}
	path := "/m1/notifications/" + list()[0].EventID + "/read"
	for _, v := range []struct {
		actor  string
		status int
	}{{"student2", 404}, {"student-demo", 200}, {"student-demo", 200}} {
		if result, _ := h.call("POST", path, v.actor, "", nil); result != v.status {
			t.Fatal(v, result)
		}
	}
	if list()[0].ReadAt == nil {
		t.Fatal("read status lost")
	}
	var calls atomic.Int32
	send := func(_ context.Context, e outbox.Event) error {
		calls.Add(1)
		if e.BusinessID != id || e.Kind != "CREATED" {
			t.Error("unexpected event")
		}
		return errors.New("SMTP offline")
	}
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := q.Dispatch(ctx, send); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 || list()[0].Status != "PENDING" {
		t.Fatal("duplicate claim or failed send misreported")
	}
	h.now = h.now.Add(time.Minute)
	if err := q.Dispatch(ctx, func(context.Context, outbox.Event) error { return outbox.ErrUnconfigured }); err != nil {
		t.Fatal(err)
	}
	if list()[0].Status != "UNCONFIGURED" {
		t.Fatal("missing channel reported delivered")
	}
	h.now = h.now.Add(time.Minute)
	if err := q.Dispatch(ctx, func(context.Context, outbox.Event) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if list()[0].Status != "DELIVERED" || list()[0].ReadAt == nil {
		t.Fatal("delivery lost read state")
	}
	h.now = h.now.Add(103 * time.Minute)
	if err := h.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if len(list()) != 2 {
		t.Fatal("missing reminder")
	}
	if status, _ := h.call("POST", "/m1/bookings/"+id+"/cancel", "student-demo", "", nil); status != 200 {
		t.Fatal(status)
	}
	if data := list(); len(data) != 2 || data[0].Kind != "CANCELLED" {
		t.Fatalf("cancellation did not replace stale reminder: %+v", data)
	}
	sent := 0
	if err := q.Dispatch(ctx, func(ctx context.Context, e outbox.Event) error {
		ok, err := h.s.NotificationCurrent(ctx, e.BusinessID, e.Recipient, e.Kind)
		if err != nil {
			return err
		}
		if !ok {
			return outbox.ErrSuppressed
		}
		if e.Kind != "CANCELLED" {
			t.Error("stale reminder sent")
		}
		sent++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if sent != 1 {
		t.Fatal("expected one cancellation", sent)
	}
}

// A timeout can leave an SMTP reply in flight while a second process has
// already reclaimed the event. The delayed acknowledgement must not win.
func TestBookingNotificationLeaseRecovery(t *testing.T) {
	h := setupHide(t)
	h.book("seat-101-01", 2, "lease-recovery")
	ctx := context.Background()
	q := outbox.Bookings(h.db, h.s.Now)
	var first, second string
	err := q.Dispatch(ctx, func(ctx context.Context, e outbox.Event) error {
		first = e.ID
		h.now = h.now.Add(31 * time.Second)
		if err := q.Dispatch(ctx, func(_ context.Context, v outbox.Event) error { second = v.ID; return nil }); err != nil {
			t.Fatal(err)
		}
		return errors.New("old connection timed out")
	})
	if err != nil || first == "" || first != second {
		t.Fatal("lease did not recover the original event", err)
	}
	var state string
	var attempts int
	if err = h.db.QueryRow("SELECT status,attempts FROM m1_outbox WHERE event_id=?", first).Scan(&state, &attempts); err != nil || state != "DELIVERED" || attempts != 2 {
		t.Fatal("obsolete sender replaced the newer result", state, attempts, err)
	}
}
