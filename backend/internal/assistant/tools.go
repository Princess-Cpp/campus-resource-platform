package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// prepare only reads public endpoints. A proposal is never a successful write.
// IDs and record versions in a proposal always come from those responses.
func prepare(ctx context.Context, api Caller, in Intent) (Result, error) {
	switch in.Action {
	case "search_seats", "book_seat", "apply_room":
		return findSpace(ctx, api, in)
	case "report_fault":
		return reportFault(ctx, api, in)
	case "list_bookings", "cancel_booking", "list_applications", "withdraw_application", "list_orders", "cancel_order":
		return personalRecords(ctx, api, in)
	default:
		return Result{Message: "你想预约座位、申请整间教室，还是办理报修？"}, nil
	}
}

const (
	bookingsPath     = "/api/v1/m1/bookings"
	applicationsPath = "/api/v1/m2/applications"
	ordersPath       = "/api/v1/m3/workorders"
	choiceLimit      = 6
)

var campusZone = time.FixedZone("Asia/Shanghai", 8*60*60)
var malformedData = errors.New("invalid business API response")

func getData(ctx context.Context, api Caller, path string, out any) error {
	raw, err := api.Call(ctx, "GET", path, nil, "")
	if err != nil {
		return err
	}
	// Empty slices may arrive as JSON null. Unmarshaling into the zero-value
	// collection preserves the usual empty-state message for those endpoints.
	if json.Unmarshal(raw, out) != nil {
		return malformedData
	}
	return nil
}

func proposal(action, path, summary string, params map[string]any) (Result, error) {
	body, err := json.Marshal(params)
	if err != nil {
		return Result{}, err
	}
	op := &Operation{Action: action, Path: path, Summary: summary, Body: body}
	return Result{Message: "请核对以下内容，确认后才会提交。", Operation: op}, nil
}

type toolSeat struct {
	ID, Label string
	Outlet    bool
}
type toolRoom struct {
	ID, Name, Area, Status string
	Capacity               int
	Seats                  []toolSeat
}

func compact(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(s), ""))
}

func (r toolRoom) matches(in Intent) bool {
	area := compact(r.Area)
	if in.Area != "" && area != compact(in.Area) {
		return false
	}
	if in.Room == "" || strings.EqualFold(in.Room, r.ID) {
		return true
	}
	// Support "A楼101教室" for a catalog entry such as "A楼 / 自习室101".
	trim := func(s string) string {
		s = strings.TrimPrefix(compact(s), area)
		s = strings.TrimSuffix(strings.TrimSuffix(s, "教室"), "室")
		return strings.TrimPrefix(strings.TrimPrefix(s, "自习室"), "教室")
	}
	want, name := trim(in.Room), trim(r.Name)
	return want != "" && (want == name || (strings.HasSuffix(area, "楼") && want == strings.TrimSuffix(area, "楼")+name))
}

func (s toolSeat) matches(name string) bool {
	if name == "" || strings.EqualFold(name, s.ID) {
		return true
	}
	want := strings.TrimSuffix(strings.TrimSuffix(compact(name), "座位"), "号")
	return want != "" && want == compact(s.Label)
}

func findSpace(ctx context.Context, api Caller, in Intent) (Result, error) {
	missing := []string{}
	if in.Date == "" {
		missing = append(missing, "日期")
	}
	if in.Start == "" || in.End == "" {
		missing = append(missing, "起止时间（整点）")
	}
	if in.Action == "apply_room" {
		in.Purpose = strings.TrimSpace(in.Purpose)
		if in.Room == "" && in.Area == "" {
			missing = append(missing, "区域或教室")
		}
		if in.Attendees < 1 {
			missing = append(missing, "参加人数")
		}
		if n := utf8.RuneCountInString(in.Purpose); n < 10 || n > 500 {
			missing = append(missing, "活动用途（10–500 字）")
		}
	}
	if len(missing) > 0 {
		return Result{Message: "请补充" + strings.Join(missing, "、") + "。"}, nil
	}
	parse := func(clock string) (time.Time, error) {
		return time.ParseInLocation("2006-01-02 15:04", in.Date+" "+clock, campusZone)
	}
	start, e1 := parse(in.Start)
	end, e2 := parse(in.End)
	if e1 != nil || e2 != nil || !start.Before(end) || start.Minute() != 0 || end.Minute() != 0 {
		return Result{Message: "请给出同一天内有效的整点时段，例如明天 14:00 到 16:00。"}, nil
	}
	params := url.Values{"startAt": {start.Format(time.RFC3339)}, "endAt": {end.Format(time.RFC3339)}}
	if in.Area != "" {
		params.Set("area", compact(in.Area))
	}
	if in.Action == "apply_room" {
		return applyRoom(ctx, api, in, params)
	}
	if in.Outlet {
		params.Set("outlet", "true")
	}
	var available []struct {
		Room toolRoom
		Seat toolSeat
	}
	if err := getData(ctx, api, "/api/v1/resources/availability?"+params.Encode(), &available); err != nil {
		return Result{}, err
	}
	var choices []Option
	for _, entry := range available {
		room, seat := entry.Room, entry.Seat
		if !room.matches(in) || !seat.matches(in.Seat) || (in.Outlet && !seat.Outlet) {
			continue
		}
		if room.ID == "" || seat.ID == "" || room.Name == "" || seat.Label == "" {
			return Result{}, malformedData
		}
		pick := in
		pick.Action, pick.Room, pick.Seat = "book_seat", room.ID, seat.ID
		label := room.Area + " " + room.Name + " · " + seat.Label
		if seat.Outlet {
			label += "（有插座）"
		}
		choices = append(choices, Option{Label: label, Intent: pick})
	}
	when := in.Date + " " + in.Start + "–" + in.End
	if len(choices) == 0 {
		return Result{Message: when + " 没有符合条件的空座，请换一个座位、地点或时段。", Links: []Link{{Label: "查找座位", Path: "/m1/search"}}}, nil
	}
	if in.Action == "book_seat" && len(choices) == 1 && (in.Area != "" || in.Room != "" || in.Seat != "") {
		pick := choices[0]
		return proposal(in.Action, bookingsPath, "预约座位 · "+pick.Label+"\n"+when, map[string]any{
			"roomId": pick.Intent.Room, "seatId": pick.Intent.Seat,
			"startAt": params.Get("startAt"), "endAt": params.Get("endAt"),
		})
	}
	msg := fmt.Sprintf("%s 有 %d 个可用座位。请选择要预约的座位。", when, len(choices))
	if len(choices) > choiceLimit {
		msg += fmt.Sprintf("先显示前 %d 个，也可以补充教室或座位号。", choiceLimit)
	}
	return Result{Message: msg, Options: choices[:min(len(choices), choiceLimit)], Done: in.Action == "search_seats"}, nil
}

func applyRoom(ctx context.Context, api Caller, in Intent, params url.Values) (Result, error) {
	params.Set("capacity", strconv.Itoa(in.Attendees))
	var rooms []toolRoom
	if err := getData(ctx, api, "/api/v1/m2/rooms?"+params.Encode(), &rooms); err != nil {
		return Result{}, err
	}
	var choices []Option
	for _, r := range rooms {
		if !r.matches(in) {
			continue
		}
		if r.ID == "" || r.Name == "" {
			return Result{}, malformedData
		}
		pick := in
		pick.Room = r.ID
		choices = append(choices, Option{Label: fmt.Sprintf("%s %s（可容纳 %d 人）", r.Area, r.Name, r.Capacity), Intent: pick})
	}
	if len(choices) == 0 {
		return Result{Message: "该时段没有满足地点和人数要求的可申请教室。请调整时段、地点或人数。", Links: []Link{{Label: "申请教室", Path: "/m2/apply"}}}, nil
	}
	if len(choices) > 1 {
		return Result{Message: "有多间教室符合要求，请选一间。", Options: choices[:min(len(choices), choiceLimit)]}, nil
	}
	var session struct {
		Actor struct {
			ContactRefs []string
			Permissions []string
		}
	}
	if err := getData(ctx, api, "/api/v1/m2/session", &session); err != nil {
		return Result{}, err
	}
	if !slices.Contains(session.Actor.Permissions, "classroom.apply") {
		return Result{Message: "当前账号没有申请整间教室的权限。", Done: true}, nil
	}
	if len(session.Actor.ContactRefs) == 0 || session.Actor.ContactRefs[0] == "" {
		return Result{Message: "当前账号没有可用于申请的通知联系方式，请先联系管理员配置。", Done: true}, nil
	}
	selected := choices[0]
	summary := fmt.Sprintf("申请整间教室 · %s\n%s %s–%s · %d 人\n%s\n使用账号默认联系方式，提交后进入审批。", selected.Label, in.Date, in.Start, in.End, in.Attendees, in.Purpose)
	return proposal(in.Action, applicationsPath, summary, map[string]any{
		"roomId": selected.Intent.Room, "startAt": params.Get("startAt"), "endAt": params.Get("endAt"),
		"attendees": in.Attendees, "purpose": in.Purpose, "contactRef": session.Actor.ContactRefs[0],
	})
}

var faultCategories = []struct{ code, label string }{{"LIGHTING", "照明"}, {"POWER", "电源"}, {"FURNITURE", "桌椅"}, {"DOOR_WINDOW", "门窗"}, {"OTHER", "其他"}}

func reportFault(ctx context.Context, api Caller, in Intent) (Result, error) {
	in.Description = strings.TrimSpace(in.Description)
	if n := utf8.RuneCountInString(in.Description); n < 10 || n > 1000 {
		return Result{Message: "请用 10–1000 字描述具体故障，例如“教室前排照明灯持续闪烁，影响阅读”。"}, nil
	}
	category := ""
	var options []Option
	for _, kind := range faultCategories {
		if kind.code == in.Category {
			category = kind.label
			break
		}
		pick := in
		pick.Category = kind.code
		options = append(options, Option{Label: kind.label, Intent: pick})
	}
	if category == "" {
		return Result{Message: "请选择故障类别。", Options: options}, nil
	}
	urgency := map[string]string{"NORMAL": "一般", "URGENT": "紧急（待复核）"}[in.Urgency]
	if urgency == "" {
		normal, urgent := in, in
		normal.Urgency, urgent.Urgency = "NORMAL", "URGENT"
		return Result{Message: "这次报修是一般还是紧急？", Options: []Option{{Label: "一般", Intent: normal}, {Label: "紧急", Intent: urgent}}}, nil
	}
	var rooms []toolRoom
	if err := getData(ctx, api, "/api/v1/m3/rooms", &rooms); err != nil {
		return Result{}, err
	}
	var matched []toolRoom
	for _, room := range rooms {
		if room.Status != "RETIRED" && room.matches(in) {
			matched = append(matched, room)
		}
	}
	if len(matched) == 0 {
		return Result{Message: "没有找到对应的可报修教室，请核对楼栋和教室名称。"}, nil
	}
	if len(matched) > 1 || in.Room == "" {
		res := Result{Message: "请指定故障所在的教室。"}
		for _, r := range matched[:min(choiceLimit, len(matched))] {
			pick := in
			pick.Room = r.ID
			res.Options = append(res.Options, Option{Label: r.Area + " " + r.Name, Intent: pick})
		}
		return res, nil
	}
	room := matched[0]
	if room.ID == "" || room.Name == "" {
		return Result{}, malformedData
	}
	loc := room.Area + " " + room.Name
	params := map[string]any{"roomId": room.ID, "category": in.Category, "description": in.Description, "severity": in.Urgency}
	if in.Seat != "" {
		var matches []toolSeat
		for _, seat := range room.Seats {
			if seat.matches(in.Seat) {
				matches = append(matches, seat)
			}
		}
		if len(matches) != 1 || matches[0].ID == "" {
			res := Result{Message: "请核对 " + loc + " 的故障座位号。"}
			for _, s := range room.Seats[:min(choiceLimit, len(room.Seats))] {
				pick := in
				pick.Room, pick.Seat = room.ID, s.ID
				res.Options = append(res.Options, Option{Label: s.Label, Intent: pick})
			}
			return res, nil
		}
		params["seatId"] = matches[0].ID
		loc += " · " + matches[0].Label
	}
	return proposal(in.Action, ordersPath, "提交报修 · "+loc+"\n"+category+" · "+urgency+"\n"+in.Description, params)
}
