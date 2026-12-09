package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Only decode fields that are safe and useful for the current user's result.
// Do not query a detail endpoint with a model-generated ID: staff may also be
// authorized for other people's records there.
type personalRecord struct {
	ID, RoomID, RoomName, SeatID, SeatLabel, Area string
	Status, State, SyncStatus, SyncState          string
	Version                                       int64
	StartAt, EndAt, CreatedAt                     time.Time
	Description                                   string
	Details                                       struct{ Purpose string }
	AllowedActions                                []string
}

type recordKind struct {
	api, title, cancelAction, cancelLabel string
	link                                  Link
}

func kindFor(action string) recordKind {
	switch action {
	case "list_bookings", "book_seat", "cancel_booking":
		return recordKind{bookingsPath, "预约", "cancel_booking", "取消预约", Link{Label: "我的预约", Path: "/m1/bookings"}}
	case "list_applications", "apply_room", "withdraw_application":
		return recordKind{applicationsPath, "申请", "withdraw_application", "撤回申请", Link{Label: "我的申请", Path: "/m2/applications"}}
	case "list_orders", "report_fault", "cancel_order":
		return recordKind{ordersPath, "工单", "cancel_order", "取消工单", Link{Label: "我的报修", Path: "/m3/workorders"}}
	}
	return recordKind{}
}

func (k recordKind) detail(id string) Link {
	switch k.api {
	case applicationsPath:
		return Link{Label: "查看申请详情", Path: k.link.Path + "?applicationId=" + url.QueryEscape(id)}
	case ordersPath:
		return Link{Label: "查看工单详情", Path: k.link.Path + "/" + url.PathEscape(id)}
	}
	return k.link
}

var recordID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func (r personalRecord) matches(in Intent) bool {
	if in.Target != "" && !strings.EqualFold(r.ID, strings.TrimSpace(in.Target)) {
		return false
	}
	start := r.StartAt
	if start.IsZero() {
		start = r.CreatedAt
	}
	start = start.In(campusZone)
	if in.Date != "" && start.Format(time.DateOnly) != in.Date || in.Start != "" && start.Format("15:04") != in.Start || in.End != "" && r.EndAt.In(campusZone).Format("15:04") != in.End {
		return false
	}
	room := toolRoom{ID: r.RoomID, Name: r.RoomName, Area: r.Area}
	seat := toolSeat{ID: r.SeatID, Label: r.SeatLabel}
	return room.matches(in) && seat.matches(in.Seat)
}

func (r personalRecord) status(k recordKind) string {
	if r.SyncState != "" && r.SyncState != "IDLE" || r.SyncStatus != "" && r.SyncStatus != "IDLE" {
		if r.SyncState == "PENDING" || r.SyncStatus == "PENDING" {
			return "资源同步中，请稍后查看"
		}
		return "资源状态待核对"
	}
	state := r.Status
	if k.api == ordersPath {
		state = r.State
	}
	if state == "CANCELLED" && k.api == applicationsPath {
		return "已撤销"
	}
	return map[string]string{
		"RESERVED": "已预约", "CHECKED_IN": "已签到", "FINISHED": "已结束", "CANCELLED": "已取消",
		"SUBMITTED": "待院系审批", "DEPARTMENT_APPROVED": "待场地审批", "APPROVED": "已批准", "REJECTED": "已驳回", "EXPIRED": "已过期", "TERMINATED": "已终止",
		"REPORTED": "待派单", "ASSIGNED": "已派单", "IN_PROGRESS": "维修中", "AWAITING_ACCEPTANCE": "待验收", "COMPLETED": "已完成",
	}[state]
}

func (r personalRecord) label() string {
	place := r.RoomName
	if r.SeatLabel != "" {
		place += " " + r.SeatLabel
	}
	if !r.StartAt.IsZero() {
		return place + " · " + r.StartAt.In(campusZone).Format("2006-01-02 15:04") + "–" + r.EndAt.In(campusZone).Format("15:04")
	}
	if !r.CreatedAt.IsZero() {
		return place + " · " + r.CreatedAt.In(campusZone).Format("2006-01-02 15:04")
	}
	return place
}

func (r personalRecord) summary(k recordKind) string {
	label := r.label() + " · " + r.status(k)
	detail := r.Details.Purpose
	if k.api == ordersPath {
		detail = r.Description
	}
	if detail != "" {
		text := []rune(strings.Join(strings.Fields(detail), " "))
		if len(text) > 36 {
			text = append(text[:36], '…')
		}
		label += "\n" + string(text)
	}
	return label + "\n" + k.title + "编号 " + r.ID
}

func (r personalRecord) canCancel(k recordKind) bool {
	// Presentation hints only. The destination service authorizes the actual request.
	switch k.api {
	case bookingsPath:
		return r.Status == "RESERVED" && time.Now().Before(r.StartAt)
	case applicationsPath:
		return r.SyncStatus == "IDLE" && (r.Status == "SUBMITTED" || r.Status == "DEPARTMENT_APPROVED" || r.Status == "APPROVED") && time.Now().Before(r.StartAt)
	case ordersPath:
		return r.SyncState == "IDLE" && (r.State == "REPORTED" || r.State == "ASSIGNED")
	}
	return false
}

func personalRecords(ctx context.Context, api Caller, in Intent) (Result, error) {
	k := kindFor(in.Action)
	cancel := in.Action == k.cancelAction
	res := Result{Links: []Link{k.link}, Done: !cancel}
	// Booking history does not expose the building. Never infer it from a room
	// number or prepare a cancellation against an unverified location.
	areaUnknown := k.api == bookingsPath && in.Area != ""
	if areaUnknown {
		in.Area = ""
	}
	var records []personalRecord
	// Personal lists are authoritative for ownership and hidden items. Paginate
	// only for a specific target or when more matches are needed.
	for page := 1; ; page++ {
		path := fmt.Sprintf("%s?page=%d&pageSize=100", k.api, page)
		if k.api == ordersPath {
			path += "&view=mine"
		}
		var rows []personalRecord
		more := false
		if k.api == bookingsPath {
			if err := getData(ctx, api, path, &rows); err != nil {
				return Result{}, err
			}
			more = len(rows) == 100
		} else {
			var data struct {
				Items []personalRecord
				Total int
			}
			if err := getData(ctx, api, path, &data); err != nil {
				return Result{}, err
			}
			rows = data.Items
			more = page*100 < data.Total
		}
		for _, r := range rows {
			if !r.matches(in) || (cancel && in.Target == "" && !r.canCancel(k)) {
				continue
			}
			if !recordID.MatchString(r.ID) || r.status(k) == "" {
				return Result{}, malformedData
			}
			records = append(records, r)
			if len(records) >= choiceLimit || in.Target != "" {
				break
			}
		}
		if !more || len(records) >= choiceLimit || (in.Target != "" && len(records) > 0) || len(rows) == 0 {
			break
		}
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
	}
	if len(records) == 0 {
		res.Message = "没有找到符合条件的本人" + k.title + "记录。"
		if cancel && in.Target == "" {
			res.Message = "没有找到可撤销的" + k.title + "记录，请核对编号或时间。"
		}
		return res, nil
	}
	if len(records) == 1 {
		res.Links = []Link{k.detail(records[0].ID)}
	}
	if cancel && in.Target != "" && !areaUnknown {
		r := records[0]
		if !r.canCancel(k) {
			res.Message = r.summary(k) + "\n当前不能" + k.cancelLabel + "。"
			res.Done = true
			return res, nil
		}
		path := k.api + "/" + url.PathEscape(r.ID)
		if k.api == bookingsPath {
			return proposal(in.Action, path+"/cancel", k.cancelLabel+"，将释放座位。\n"+r.summary(k), map[string]any{})
		}
		if k.api == ordersPath {
			var current personalRecord
			if err := getData(ctx, api, path, &current); err != nil {
				return Result{}, err
			}
			if current.ID != r.ID {
				return Result{}, malformedData
			}
			if !slices.Contains(current.AllowedActions, "CANCEL") {
				return Result{Message: "工单状态已变更，目前无法取消。", Links: res.Links, Done: true}, nil
			}
			r = current
		}
		if r.Version <= 0 {
			return Result{}, malformedData
		}
		summary := k.cancelLabel + "\n" + r.summary(k)
		if k.api == applicationsPath && r.Status == "APPROVED" {
			summary += "\n撤销后将申请释放整间教室。"
		}
		return proposal(in.Action, path+"/actions", summary, map[string]any{"action": "CANCEL", "expectedVersion": r.Version})
	}
	var lines []string
	if areaUnknown {
		lines = append(lines, "预约记录中没有楼栋信息，以下按其他条件筛选。请核对教室和座位号。")
	}
	if cancel {
		lines = append(lines, "请选择要办理的记录，选定后还需确认。")
	} else if len(records) == choiceLimit {
		lines = append(lines, fmt.Sprintf("最近的 %d 条匹配记录", len(records)))
	}
	for i, r := range records {
		lines = append(lines, fmt.Sprintf("%d. %s", i+1, r.summary(k)))
		if r.canCancel(k) {
			res.Options = append(res.Options, Option{Label: fmt.Sprintf("%s %d · %s", k.cancelLabel, i+1, r.label()), Intent: Intent{Action: k.cancelAction, Target: r.ID}})
		}
	}
	res.Message = strings.Join(lines, "\n\n")
	return res, nil
}

// No model-generated text is accepted as evidence of success. A withdrawal may
// be acknowledged while the release is still pending, including on replay.
func receipt(op Operation, raw json.RawMessage) (Result, error) {
	k := kindFor(op.Action)
	var r personalRecord
	if k.api == "" || strings.HasPrefix(op.Action, "list_") || json.Unmarshal(raw, &r) != nil || !recordID.MatchString(r.ID) || r.status(k) == "" {
		return Result{}, malformedData
	}
	if op.Action == k.cancelAction {
		expected := k.api + "/" + r.ID + "/actions"
		if k.api == bookingsPath {
			expected = k.api + "/" + r.ID + "/cancel"
		}
		if op.Path != expected {
			return Result{}, malformedData
		}
	} else if op.Path != k.api {
		return Result{}, malformedData
	}
	return Result{Message: k.title + "回执\n" + r.summary(k), Links: []Link{k.detail(r.ID)}, Done: true}, nil
}
