package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
)

// A read-only boundary for unit tests. The packaged end-to-end checks use the
// actual public services, user cookie and CSRF, including the later POST.
type toolReads struct {
	t    *testing.T
	read func(*url.URL) string
}

func (a toolReads) Call(_ context.Context, method, path string, body json.RawMessage, key string) (json.RawMessage, error) {
	a.t.Helper()
	if method != "GET" || len(body) != 0 || key != "" {
		a.t.Fatalf("issued a write while preparing an action: %s %s", method, path)
	}
	u, err := url.ParseRequestURI(path)
	if err != nil {
		a.t.Fatal(err)
	}
	return json.RawMessage(a.read(u)), nil
}

func TestAssistantMissingFieldsDoNotIssueOperations(t *testing.T) {
	api := toolReads{t, func(u *url.URL) string { t.Fatalf("unexpected lookup: %v", u); return "" }}
	for _, tc := range []struct {
		in   Intent
		want string
	}{
		{Intent{Action: "apply_room"}, "区域或教室"},
		{Intent{Action: "apply_room", Area: "A楼", Date: "2030-01-12", Start: "10:00", End: "12:00", Attendees: 12, Purpose: "开会"}, "活动用途"},
		{Intent{Action: "search_seats", Date: "2030-02-30", Start: "10:00", End: "12:00"}, "整点"},
		{Intent{Action: "book_seat", Date: "2030-02-20", Start: "10:30", End: "12:00"}, "整点"},
		{Intent{Action: "report_fault", Room: "101", Description: "灯坏了"}, "故障"},
		{Intent{Action: "report_fault", Room: "101", Description: "教室前排照明灯一直闪烁", Category: "LIGHTING"}, "紧急"},
		{Intent{Action: "approve_application"}, "你想"},
	} {
		result, err := prepare(t.Context(), api, tc.in)
		if err != nil || result.Done || result.Operation != nil || !strings.Contains(result.Message, tc.want) {
			t.Errorf("%s: %+v (%v)", tc.in.Action, result, err)
		}
	}
}

func TestAssistantSeatSelectionRechecksAvailability(t *testing.T) {
	remaining := true
	api := toolReads{t, func(u *url.URL) string {
		q := u.Query()
		if u.Path != "/api/v1/resources/availability" || q.Get("area") != "A楼" || q.Get("startAt") != "2030-01-12T10:00:00+08:00" || q.Get("endAt") != "2030-01-12T12:00:00+08:00" {
			t.Fatalf("wrong query: %s", u)
		}
		if !remaining {
			return "[]"
		}
		return `[{"room":{"id":"r1","name":"自习室101","area":"A楼"},"seat":{"id":"s1","label":"A01","outlet":true}},{"room":{"id":"r1","name":"自习室101","area":"A楼"},"seat":{"id":"s2","label":"A02"}}]`
	}}
	req := Intent{Action: "search_seats", Date: "2030-01-12", Area: "A楼", Room: "101教室", Start: "10:00", End: "12:00"}
	found, err := prepare(t.Context(), api, req)
	if err != nil || len(found.Options) != 2 || !found.Done || found.Operation != nil {
		t.Fatalf("search: %+v %v", found, err)
	}
	choice := found.Options[1].Intent
	res, err := prepare(t.Context(), api, choice)
	if err != nil || res.Operation == nil || res.Operation.Path != bookingsPath || !strings.Contains(string(res.Operation.Body), `"seatId":"s2"`) || !strings.Contains(res.Operation.Summary, "A02") {
		t.Fatalf("proposal: %+v %v", res.Operation, err)
	}
	remaining = false
	changed, err := prepare(t.Context(), api, choice)
	if err != nil || changed.Operation != nil || !strings.Contains(changed.Message, "没有") {
		t.Fatalf("changed: %+v %v", changed, err)
	}
}

func TestAssistantApplicationUsesRealRoomAndAccountContact(t *testing.T) {
	var contact string
	api := toolReads{t, func(u *url.URL) string {
		switch u.Path {
		case "/api/v1/m2/rooms":
			if u.Query().Get("capacity") != "12" {
				t.Fatal("capacity was not sent")
			}
			return `[{"id":"r1","name":"自习室101","area":"A楼","capacity":30},{"id":"r2","name":"自习室102","area":"A楼","capacity":50}]`
		case "/api/v1/m2/session":
			return `{"actor":{"contactRefs":["` + contact + `"],"permissions":["classroom.apply"]}}`
		}
		t.Fatalf("unknown endpoint: %s", u)
		return ""
	}}
	in := Intent{Action: "apply_room", Date: "2030-01-12", Area: "A楼", Start: "10:00", End: "12:00", Attendees: 12, Purpose: "软件工程课程讨论和汇报排练"}
	found, err := prepare(t.Context(), api, in)
	if err != nil || len(found.Options) != 2 || found.Operation != nil {
		t.Fatalf("expected a room choice: %v %+v", err, found)
	}
	pick := found.Options[1].Intent
	blocked, err := prepare(t.Context(), api, pick)
	if err != nil || blocked.Operation != nil {
		t.Fatalf("no contact: %v %+v", err, blocked)
	}
	contact = "account-contact-ref"
	result, err := prepare(t.Context(), api, pick)
	if err != nil || result.Operation == nil || result.Operation.Path != applicationsPath {
		t.Fatalf("proposal: %v %+v", err, result)
	}
	op := result.Operation
	if !strings.Contains(string(op.Body), `"roomId":"r2"`) || !strings.Contains(string(op.Body), contact) || strings.Contains(op.Summary, contact) || !strings.Contains(op.Summary, in.Purpose) {
		t.Fatalf("incorrect confirmation: %+v", op)
	}
}

func TestAssistantReportDoesNotDropInvalidSeat(t *testing.T) {
	api := toolReads{t, func(u *url.URL) string {
		if u.Path != "/api/v1/m3/rooms" {
			t.Fatalf("wrong catalog: %s", u)
		}
		return `[{"id":"r1","name":"自习室101","area":"A楼","status":"DISABLED","seats":[{"id":"s1","label":"A01"}]}]`
	}}
	in := Intent{Action: "report_fault", Room: "A楼101教室", Seat: "A02", Description: "教室靠窗位置的灯一直闪烁", Urgency: "URGENT", Category: "LIGHTING"}
	changed, err := prepare(t.Context(), api, in)
	if err != nil || changed.Operation != nil || len(changed.Options) != 1 {
		t.Fatalf("invalid seat: %+v %v", changed, err)
	}
	res, err := prepare(t.Context(), api, changed.Options[0].Intent)
	if err != nil || res.Operation == nil || res.Operation.Path != ordersPath || !strings.Contains(string(res.Operation.Body), `"seatId":"s1"`) || !strings.Contains(string(res.Operation.Body), `"severity":"URGENT"`) || !strings.Contains(res.Operation.Summary, "待复核") {
		t.Fatalf("proposal: %v %+v", err, res.Operation)
	}
}

func TestAssistantOnlyTargetsCurrentUsersRecords(t *testing.T) {
	for _, tc := range []struct{ list, cancel, path, id, row, endpoint string }{
		{"list_bookings", "cancel_booking", bookingsPath, "b1", `{"id":"b1","status":"RESERVED","roomName":"101","startAt":"2099-01-01T08:00:00Z","endAt":"2099-01-01T09:00:00Z"}`, "/b1/cancel"},
		{"list_applications", "withdraw_application", applicationsPath, "a1", `{"id":"a1","status":"SUBMITTED","syncStatus":"IDLE","version":7,"roomName":"102","startAt":"2099-01-01T08:00:00Z","endAt":"2099-01-01T09:00:00Z"}`, "/a1/actions"},
		{"list_orders", "cancel_order", ordersPath, "WO-1", `{"id":"WO-1","state":"REPORTED","syncState":"IDLE","version":7,"roomName":"103","allowedActions":["CANCEL"]}`, "/WO-1/actions"},
	} {
		t.Run(tc.cancel, func(t *testing.T) {
			allowed := true
			api := toolReads{t, func(u *url.URL) string {
				if tc.path == ordersPath && u.Path == ordersPath+"/WO-1" {
					if !allowed {
						return strings.Replace(tc.row, `["CANCEL"]`, `[]`, 1)
					}
					return tc.row
				}
				if u.Path != tc.path || (tc.path == ordersPath && u.Query().Get("view") != "mine") {
					t.Fatalf("unexpected endpoint: %s", u)
				}
				if tc.path == bookingsPath {
					return "[" + tc.row + "]"
				}
				return `{"items":[` + tc.row + `],"total":1}`
			}}
			list, err := prepare(t.Context(), api, Intent{Action: tc.list})
			if err != nil || !list.Done || list.Operation != nil || !strings.Contains(list.Message, tc.id) {
				t.Fatalf("list: %v %+v", err, list)
			}
			for _, target := range []string{"other-user", "../internal/resources/operations"} {
				other, err := prepare(t.Context(), api, Intent{Action: tc.cancel, Target: target})
				if err != nil || other.Operation != nil || strings.Contains(other.Message, tc.id) {
					t.Fatalf("other user: %v %+v", err, other)
				}
			}
			choose, err := prepare(t.Context(), api, Intent{Action: tc.cancel})
			if err != nil || choose.Operation != nil || len(choose.Options) != 1 {
				t.Fatalf("missing target: %v %+v", err, choose)
			}
			res, err := prepare(t.Context(), api, choose.Options[0].Intent)
			if err != nil || res.Operation == nil || res.Operation.Path != tc.path+tc.endpoint || !strings.Contains(res.Operation.Summary, tc.id) {
				t.Fatalf("proposal: %v %+v", err, res.Operation)
			}
			if tc.path != bookingsPath && !strings.Contains(string(res.Operation.Body), `"expectedVersion":7`) {
				t.Fatalf("missing authoritative version: %+v", res.Operation)
			}
			if tc.path == ordersPath {
				allowed = false
				stale, err := prepare(t.Context(), api, choose.Options[0].Intent)
				if err != nil || stale.Operation != nil {
					t.Fatalf("stale order: %v %+v", err, stale)
				}
			}
		})
	}
}

func TestAssistantReceiptReportsActualState(t *testing.T) {
	op := Operation{Action: "withdraw_application", Path: applicationsPath + "/a1/actions"}
	raw := json.RawMessage(`{"id":"a1","roomName":"101","status":"APPROVED","syncStatus":"PENDING"}`)
	res, err := receipt(op, raw)
	if err != nil || !res.Done || strings.Contains(res.Message, "已撤销") || !strings.Contains(res.Message, "同步中") || len(res.Links) != 1 || !strings.Contains(res.Links[0].Path, "applicationId=a1") {
		t.Fatalf("pending release: %v %+v", err, res)
	}
	for _, s := range []string{"", `{}`, `{"id":"a2","status":"CANCELLED"}`, `{"id":"a1","status":"UNRECOGNIZED"}`} {
		if _, err := receipt(op, json.RawMessage(s)); !errors.Is(err, malformedData) {
			t.Errorf("unexpected receipt accepted: %q", s)
		}
	}
}

func TestAssistantEmptyResponsesAndLocationClarification(t *testing.T) {
	empty := toolReads{t, func(*url.URL) string { return "null" }}
	for _, action := range []string{"search_seats", "apply_room", "list_bookings", "list_applications", "list_orders"} {
		in := Intent{Action: action, Area: "A楼", Date: "2030-01-12", Start: "10:00", End: "12:00", Purpose: "软件工程课程小组期末讨论", Attendees: 12}
		result, err := prepare(t.Context(), empty, in)
		if err != nil || result.Operation != nil || !strings.Contains(result.Message, "没有") {
			t.Errorf("%s: %+v %v", action, result, err)
		}
	}
	onlyRoom := toolReads{t, func(*url.URL) string { return `[{"id":"r1","name":"自习室101","area":"A楼","status":"ACTIVE"}]` }}
	result, err := prepare(t.Context(), onlyRoom, Intent{Action: "report_fault", Description: "教室前排照明灯一直闪烁", Category: "LIGHTING", Urgency: "NORMAL"})
	if err != nil || result.Operation != nil || len(result.Options) != 1 || result.Options[0].Intent.Room != "r1" {
		t.Fatalf("missing location must prompt: %+v %v", result, err)
	}
}

func TestAssistantCannotInferBookingArea(t *testing.T) {
	api := toolReads{t, func(*url.URL) string {
		return `[{"id":"b1","status":"RESERVED","roomName":"101","seatLabel":"A01","startAt":"2099-01-01T08:00:00Z","endAt":"2099-01-01T09:00:00Z"}]`
	}}
	r, err := prepare(t.Context(), api, Intent{Action: "cancel_booking", Area: "A楼", Room: "101", Target: "b1"})
	if err != nil || r.Operation != nil || len(r.Options) != 1 || !strings.Contains(r.Message, "没有楼栋信息") {
		t.Fatalf("ambiguous location: %+v %v", r, err)
	}
}
