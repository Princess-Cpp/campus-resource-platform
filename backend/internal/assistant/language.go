package assistant

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	sensitive       = regexp.MustCompile(`(?i)sk-[a-z0-9_-]{12,}|密码|密钥|验证码|签到码|cookie|bearer\s|[\w.+-]+@[\w.-]+\.[a-z]+|1[3-9]\d{9}`)
	roomPattern     = regexp.MustCompile(`(?i)(?:楼|自习室|教室|房间|^)\s*([0-9]{3,5})(?:室|教室)?|([0-9]{3,5})(?:室|教室)`)
	areaPattern     = regexp.MustCompile(`(?i)[a-zA-Z0-9一二三四五六七八九十]楼`)
	seatPattern     = regexp.MustCompile(`(?i)[a-z][0-9]{2,3}\b`)
	targetPattern   = regexp.MustCompile(`(?i)(?:WO-)?[a-f0-9]{32}`)
	calendarPattern = regexp.MustCompile(`(?:(20\d{2})[-年/.])?(\d{1,2})[月/.\-](\d{1,2})[日号]?`)
	hourPattern     = regexp.MustCompile(`(凌晨|早上|上午|中午|下午|午后|晚上|晚)?\s*([0-9]{1,2}|[零一二两三四五六七八九十]{1,3})(?:[:：]([0-9]{2})|[点时](半|[0-9]{1,2}分?)?)`)
	countPattern    = regexp.MustCompile(`人数(?:是|为|有|：|:)?\s*([0-9]{1,4}|[一二两三四五六七八九十]{1,3})|([0-9]{1,4}|[一二两三四五六七八九十]{1,3})\s*(?:个)?\s*(?:人|位|名)`)
	purposePattern  = regexp.MustCompile(`(?:用途(?:是|为)?|用于|用来|目的(?:是|为)?|举办|举行|进行)[：:]?(.+)`)
	ordinalPattern  = regexp.MustCompile(`^(?:就|选|要|选择|帮我选|帮我订|订)?第?([1-9一二三四五六七八九])(?:个|条|间|号|张|项|把)?(?:吧|就行)?[。！]?$`)
	// Match a separate room-selection question at the end, keeping punctuation inside the purpose.
	roomQuestionSuffix = regexp.MustCompile(
		`(?:^|[。.!！；;，,\n])\s*(?:请问[，,]?\s*)?` +
			`(?:哪一?[间个]|哪些|有没有|还有|有)(?:合适的?|可用的?|空闲的?|空的?)?(?:教室|房间|场地)` +
			`[^。.!！?？；;，,\n]*[？?]\s*$`)
)

func chineseInt(s string) int {
	if s == "" {
		return 0
	}
	if n, e := strconv.Atoi(s); e == nil {
		return n
	}
	s = strings.ReplaceAll(s, "两", "二")
	if l, r, ok := strings.Cut(s, "十"); ok {
		n := 1
		if l != "" {
			n = chineseInt(l)
		}
		return n*10 + chineseInt(r)
	}
	for i, r := range []rune("零一二三四五六七八九") {
		if string(r) == s {
			return i
		}
	}
	return 0
}
func ordinal(s string) int {
	if m := ordinalPattern.FindStringSubmatch(s); m != nil {
		return chineseInt(m[1]) - 1
	}
	return -1
}

func has(s string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func actionOf(s string) string {
	cancel := has(s, "取消", "撤回", "撤销", "撤掉", "退掉", "不想要", "退订")
	query := has(s, "我的", "历史", "记录", "状态", "进度", "到哪", "哪些", "查", "看看", "列表", "审批到", "怎么样了", "处理完", "维修情况")
	switch {
	case has(s, "工单", "报修", "维修单", "故障", "坏了", "不亮", "不制冷", "灯闪", "漏水", "闪烁", "没电"):
		if cancel {
			return "cancel_order"
		}
		if query {
			return "list_orders"
		}
		return "report_fault"
	case has(s, "整间", "整室", "整教室", "借教室", "场地", "申请", "教室") && !has(s, "空座", "座位", "自习位", "空位"):
		if cancel {
			return "withdraw_application"
		}
		if query && !has(s, "我要申请", "帮我申请") {
			return "list_applications"
		}
		return "apply_room"
	case has(s, "座位", "空位", "空座", "自习", "订座", "预约", "订位", "有位", "有座", "找座"):
		if cancel {
			return "cancel_booking"
		}
		if has(s, "我的", "历史", "记录", "状态", "已预约", "预约情况", "预约了", "预约列表") {
			return "list_bookings"
		}
		if has(s, "空座", "空位", "有位", "有座", "可用", "查询", "查一下", "找", "哪些", "还有座") {
			return "search_seats"
		}
		return "book_seat"
	}
	return ""
}

func readDateTime(s string, now time.Time, in *Intent) {
	for i, w := range []string{"今天", "明天", "后天", "大后天"} {
		if strings.Contains(s, w) {
			if has(s, "大后天") {
				i = 3
			}
			in.Date = now.AddDate(0, 0, i).Format("2006-01-02")
			break
		}
	}
	if m := calendarPattern.FindStringSubmatch(s); m != nil && !(strings.Contains(s, ":") && strings.Contains(m[0], "-") && m[1] == "") {
		y := now.Year()
		if m[1] != "" {
			y = chineseInt(m[1])
		}
		in.Date = fmt.Sprintf("%04d-%02d-%02d", y, chineseInt(m[2]), chineseInt(m[3]))
	}
	var times []string
	period := ""
	for _, m := range hourPattern.FindAllStringSubmatch(s, -1) {
		if m[1] != "" {
			period = m[1]
		}
		h := chineseInt(m[2])
		if oneOf(period, "下午", "午后", "晚上", "晚", "中午") && h < 12 {
			h += 12
		}
		minutes := m[3]
		if minutes == "" {
			minutes = strings.TrimSuffix(m[4], "分")
		}
		n := chineseInt(minutes)
		if minutes == "半" {
			n = 30
		}
		times = append(times, fmt.Sprintf("%02d:%02d", h, n))
	}
	if len(times) > 0 {
		in.Start = times[0]
		in.End = ""
	}
	if len(times) > 1 {
		in.End = times[1]
	}
}

func localIntent(text string, prev Intent, now time.Time) Intent {
	s := strings.Join(strings.Fields(text), " ")
	in := Intent{Action: actionOf(s)}
	if in.Action == "" || (oneOf(prev.Action, "apply_room", "report_fault") && in.Action == "book_seat" && !has(s, "预约", "座位", "订座")) {
		in.Action = prev.Action
	}
	if in.Action == "" {
		return in
	}
	if m := targetPattern.FindString(s); m != "" {
		in.Target = m
		s = strings.Replace(s, m, "", 1)
	}
	readDateTime(s, now, &in)
	if m := areaPattern.FindString(strings.ReplaceAll(s, " ", "")); m != "" {
		in.Area = strings.ToUpper(m)
	}
	if m := roomPattern.FindStringSubmatch(s); m != nil && !strings.HasPrefix(s, m[0]+"-") {
		in.Room = m[1] + m[2]
	}
	if m := seatPattern.FindString(s); m != "" {
		in.Seat = strings.ToUpper(m)
	}
	if has(s, "插座", "插电", "电源位", "充电") && !has(s, "不要插座", "不需要插座") {
		in.Outlet = true
	}
	if oneOf(prev.Action, "search_seats", "book_seat") && in.Seat != "" && !has(s, "查", "有吗") {
		in.Action = "book_seat"
	}
	if in.Action == "apply_room" {
		if m := countPattern.FindStringSubmatch(s); m != nil {
			n := m[1]
			if n == "" {
				n = m[2]
			}
			in.Attendees = chineseInt(n)
		}
		if m := purposePattern.FindStringSubmatch(text); m != nil {
			in.Purpose = strings.TrimSpace(m[1])
		} else if has(s, "讨论", "排练", "研讨", "班会", "会议", "答辩", "讲座", "培训", "团建") {
			parts := strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("，,。；;", r) })
			for _, p := range parts {
				if has(p, "讨论", "排练", "研讨", "班会", "会议", "答辩", "讲座", "培训", "团建") {
					in.Purpose = strings.TrimSpace(p)
					break
				}
			}
			if in.Purpose == "" {
				in.Purpose = text
			}
		} else if prev.Purpose == "" && prev.Action == "apply_room" && in.Attendees == 0 && in.Date == "" && in.Start == "" && in.Room == "" && in.Area == "" {
			// Only a purpose-less reply can itself be the purpose. Later replies
			// are usually slot answers and must not overwrite what was collected.
			in.Purpose = text
		}
	}
	if in.Action == "report_fault" {
		switch {
		case has(s, "灯", "照明"):
			in.Category = "LIGHTING"
		case has(s, "插座", "电源", "断电", "没电"):
			in.Category = "POWER"
		case has(s, "桌", "椅", "家具"):
			in.Category = "FURNITURE"
		case has(s, "门", "窗"):
			in.Category = "DOOR_WINDOW"
		case has(s, "其他", "空调", "漏水", "投影"):
			in.Category = "OTHER"
		}
		if has(s, "一般", "普通", "不紧急", "不急") {
			in.Urgency = "NORMAL"
		} else if has(s, "紧急", "很急", "加急") {
			in.Urgency = "URGENT"
		}
		if len([]rune(s)) >= 10 && (prev.Description == "" || has(s, "故障", "坏了", "闪烁", "不亮", "维修", "报修", "描述", "影响")) {
			in.Description = text
		}
	}
	return in
}

// Merge only compatible slots. A switch of business never carries over a
// previous target, date, room or description.
func merge(prev, in Intent) Intent {
	if in.Action == "" {
		return Intent{}
	}
	if prev.Action != in.Action && !(oneOf(prev.Action, "book_seat", "search_seats") && oneOf(in.Action, "book_seat", "search_seats")) {
		return in
	}
	if in.Area != "" && in.Area != prev.Area {
		prev.Room = ""
		prev.Seat = ""
	}
	if in.Room != "" && in.Room != prev.Room {
		prev.Seat = ""
	}
	if in.Start != "" && in.Start != prev.Start {
		prev.End = ""
	}
	dst := []*string{&in.Date, &in.Start, &in.End, &in.Area, &in.Room, &in.Seat, &in.Target, &in.Purpose, &in.Description, &in.Category, &in.Urgency}
	for i, v := range []string{prev.Date, prev.Start, prev.End, prev.Area, prev.Room, prev.Seat, prev.Target, prev.Purpose, prev.Description, prev.Category, prev.Urgency} {
		if *dst[i] == "" {
			*dst[i] = v
		}
	}
	if in.Attendees == 0 {
		in.Attendees = prev.Attendees
	}
	in.Outlet = in.Outlet || prev.Outlet
	return in
}

func validIntent(in Intent) bool {
	return oneOf(in.Action, "search_seats", "book_seat", "list_bookings", "cancel_booking", "apply_room", "list_applications", "withdraw_application", "report_fault", "list_orders", "cancel_order") &&
		(in.Target == "" || recordID.MatchString(in.Target)) && len(in.Room) <= 150 && len(in.Seat) <= 100 && len(in.Area) <= 100 && in.Attendees >= 0
}

func (a *agent) parse(ctx context.Context, text string, prev Intent) (Intent, error) {
	now := time.Now().In(campusZone)
	var in Intent
	if a.model != nil {
		var err error
		in, err = a.model.extract(ctx, text, prev.Action, now)
		if err != nil {
			return Intent{}, err
		}
	} else {
		in = localIntent(text, prev, now)
	}
	if in.Action == "report_fault" && (in.Description != "" || has(text, "闪烁", "坏了", "不亮", "漏水", "不制冷", "没电", "故障描述", "影响")) {
		// Preserve the reporter’s words, including details lost to model compression.
		if len([]rune(text)) >= 10 && (prev.Description == "" || len([]rune(in.Description)) >= 10 || has(text, "闪烁", "坏了", "故障", "报修", "影响", "描述")) {
			in.Description = text
		} else if !strings.Contains(text, in.Description) {
			in.Description = ""
		}
	}
	if in.Purpose != "" && !strings.Contains(text, in.Purpose) {
		in.Purpose = ""
	}
	if in.Action == "apply_room" {
		in.Purpose = strings.TrimSpace(roomQuestionSuffix.ReplaceAllString(in.Purpose, ""))
	}
	if has(text, "不需要插座", "不要插座", "不用插座") {
		prev.Outlet = false
		in.Outlet = false
	}
	return merge(prev, in), nil
}
