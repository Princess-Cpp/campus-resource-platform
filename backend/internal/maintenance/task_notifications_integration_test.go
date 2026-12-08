package maintenance_test

import (
	"context"
	"strings"
	"testing"

	"campus-resource-platform/backend/internal/identity"
	"campus-resource-platform/backend/internal/maintenance"
	maintenancedev "campus-resource-platform/backend/internal/maintenance/dev"
)

func TestTaskNotificationsScopedAndRechecked(t *testing.T) {
	r := setupRepair(t)
	dispatch := r.staff("workorder.dispatch", "A楼")
	otherDispatch := r.staff("workorder.dispatch", "a楼")
	worker := r.staff("workorder.repair", "A楼")
	next := r.staff("workorder.repair", "A楼")
	accept := r.staff("workorder.accept", "A楼")
	otherAccept := r.staff("workorder.accept", "B楼")
	revoked := r.staff("workorder.accept", "A楼")
	// The first repairer also has acceptance permission. They must not get
	// an acceptance task even after the handover removed them as assignee.
	if _, err := r.db.Exec(`INSERT INTO d_user_roles(user_id, role_id)
		SELECT ?,ur.role_id FROM d_user_roles ur JOIN d_role_permissions rp ON rp.role_id=ur.role_id
		WHERE ur.user_id=? AND rp.permission_id='workorder.accept'`, worker.Principal.ID, accept.Principal.ID); err != nil {
		t.Fatal(err)
	}
	checkInbox := func(user identity.Session, kind string, want int, canOpen bool) {
		t.Helper()
		code, raw := r.request("GET", "/notifications", "", user, nil)
		if code != 200 || strings.Contains(string(raw), input().Description) {
			t.Fatalf("unsafe inbox response: %d %s", code, raw)
		}
		var count int
		for _, item := range decode[notificationPage](t, raw).Items {
			if item.Kind == kind {
				count++
				if item.CanOpen != canOpen {
					t.Fatalf("incorrect access on %s: %s", kind, raw)
				}
			}
		}
		if count != want {
			t.Fatalf("wanted %d %s notifications, got %d", want, kind, count)
		}
	}
	o := r.report()
	checkInbox(dispatch, maintenance.DispatchTask, 1, true)
	checkInbox(otherDispatch, maintenance.DispatchTask, 0, false)
	checkInbox(accept, maintenance.DispatchTask, 0, false)
	o = r.assigned(o, dispatch, worker)
	o = r.command(o, worker, "ACCEPT_ASSIGNMENT")
	o = r.command(o, worker, "START")
	r.run(o.Operation.ID)
	o = r.assigned(r.current(o.ID, dispatch).Order, dispatch, next)
	o = r.command(o, next, "ACCEPT_ASSIGNMENT")
	finish := action("FINISH", o.Version, "")
	for i := 0; i < 2; i++ {
		code, raw := r.act(o.ID, "same-finish", next, finish)
		if code != 200 {
			t.Fatalf("finish replay: %d %s", code, raw)
		}
		o = decode[maintenance.Order](t, raw)
	}
	checkInbox(accept, maintenance.AcceptanceTask, 1, true)
	checkInbox(otherAccept, maintenance.AcceptanceTask, 0, false)
	checkInbox(worker, maintenance.AcceptanceTask, 0, false)
	checkInbox(next, maintenance.AcceptanceTask, 0, false)
	checkInbox(revoked, maintenance.AcceptanceTask, 1, true)
	if _, err := r.db.Exec("DELETE FROM d_user_areas WHERE user_id=?", revoked.Principal.ID); err != nil {
		t.Fatal(err)
	}
	checkInbox(revoked, maintenance.AcceptanceTask, 1, false)
	o = r.command(o, accept, "REJECT_ACCEPTANCE")
	r.command(o, next, "FINISH")
	checkInbox(accept, maintenance.AcceptanceTask, 2, true)
	checkInbox(revoked, maintenance.AcceptanceTask, 1, false)
	notificationDirectory(r.harness)
	var sent []string
	r.service.NotificationSender = notificationSendFunc(func(_ context.Context, user, key string) error {
		if strings.HasSuffix(key, ":"+maintenance.AcceptanceTask) || strings.HasSuffix(key, ":"+maintenance.DispatchTask) {
			sent = append(sent, user)
		}
		return nil
	})
	if err := r.service.DispatchNotifications(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || sent[0] != accept.Principal.ID {
		t.Fatalf("obsolete stage, completed dispatch or revoked recipient received a reminder: %v", sent)
	}
}

func TestTaskNotificationsRequireCurrentFixtureRole(t *testing.T) {
	h := setup(t)
	d := &maintenancedev.Directory{Store: h.auth, Staff: []maintenancedev.StaffBinding{
		{UserID: h.b.Principal.ID, RequiredRole: "student", Areas: []string{"A楼"}, Permissions: []string{"workorder.dispatch"}},
	}}
	h.service.Events = maintenancedev.Events{Directory: d}
	h.service.NotificationRecipients = d
	h.report()
	if _, err := h.db.Exec("DELETE FROM d_user_roles WHERE user_id=? AND role_id='student'", h.b.Principal.ID); err != nil {
		t.Fatal(err)
	}
	h.report()
	if err := h.service.DispatchNotifications(context.Background()); err != nil {
		t.Fatal(err)
	}
	var count, suppressed int
	if err := h.db.QueryRow(`SELECT COUNT(*),COALESCE(SUM(status='SUPPRESSED'),0) FROM m3_outbox
		WHERE recipient_id=? AND kind=?`, h.b.Principal.ID, maintenance.DispatchTask).Scan(&count, &suppressed); err != nil || count != 1 || suppressed != 1 {
		t.Fatal("fixture role revocation failed", count, suppressed, err)
	}
}
