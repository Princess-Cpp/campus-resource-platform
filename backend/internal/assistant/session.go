package assistant

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type turn struct {
	Message string `json:"message"`
	Choice  string `json:"choice"`
	Confirm string `json:"confirm"`
	Reset   bool   `json:"reset"`
}
type choice struct {
	Label string `json:"label"`
	Value string `json:"value"`
}
type confirmation struct {
	ID      string `json:"id"`
	Summary string `json:"summary"`
}
type view struct {
	Message      string        `json:"message"`
	Options      []choice      `json:"options,omitempty"`
	Links        []Link        `json:"links,omitempty"`
	Confirmation *confirmation `json:"confirmation,omitempty"`
	Pending      bool          `json:"pending,omitempty"`
	Welcome      bool          `json:"welcome,omitempty"`
	Mode         string        `json:"mode"`
}

// One snapshot per authenticated browser session. No chat transcript, credentials
// or model output is stored. A pending operation survives a server restart.
type state struct {
	View       view
	Draft      Intent
	Options    []Intent
	Operation  *Operation
	LastID     string
	LeaseUntil time.Time
	revision   int64
}

func nonce() string {
	var buf [16]byte
	rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}

func (s *state) display(result Result, draft Intent) {
	*s = state{revision: s.revision, View: view{Message: result.Message, Links: result.Links}, Operation: result.Operation}
	if !result.Done || draft.Action == "search_seats" {
		s.Draft = draft
	}
	for _, opt := range result.Options {
		s.View.Options = append(s.View.Options, choice{opt.Label, nonce()})
		s.Options = append(s.Options, opt.Intent)
	}
	if result.Operation != nil {
		s.View.Confirmation = &confirmation{nonce(), result.Operation.Summary}
	}
}

func (s *state) welcome() {
	*s = state{revision: s.revision, View: view{Message: "想找自习座位、申请整间教室，还是报修？告诉我你要办的事。", Welcome: true}}
}

var errStale = errors.New("stale turn")

func (a *agent) load(ctx context.Context, key string) (state, error) {
	var s state
	var data []byte
	var active bool
	err := a.db.QueryRowContext(ctx, "SELECT revision,state,expires_at>UTC_TIMESTAMP(6) FROM d_assistant_sessions WHERE session_hash=?", key).Scan(&s.revision, &data, &active)
	if err == sql.ErrNoRows || err == nil && !active {
		s.welcome()
		return s, nil
	}
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(data, &s)
	return s, err
}

// Compare-and-swap instead of holding a DB transaction during HTTP calls.
func (a *agent) save(ctx context.Context, key string, s *state) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	ttl := 30
	if s.View.Pending {
		ttl = 24 * 60
	}
	var r sql.Result
	if s.revision == 0 {
		r, err = a.db.ExecContext(ctx, "INSERT IGNORE INTO d_assistant_sessions(session_hash,revision,state,expires_at) VALUES (?,1,?,TIMESTAMPADD(MINUTE,?,UTC_TIMESTAMP(6)))", key, data, ttl)
	} else {
		r, err = a.db.ExecContext(ctx, "UPDATE d_assistant_sessions SET revision=revision+1,state=?,expires_at=TIMESTAMPADD(MINUTE,?,UTC_TIMESTAMP(6)) WHERE session_hash=? AND revision=?", data, ttl, key, s.revision)
	}
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errStale
	}
	s.revision++
	return nil
}

func (a *agent) confirm(ctx context.Context, key string, api Caller, s *state, id string) error {
	if s.LastID == id {
		return nil
	}
	if s.Operation == nil || s.View.Confirmation == nil || s.View.Confirmation.ID != id {
		return errStale
	}
	if s.LeaseUntil.After(time.Now()) {
		return nil
	}
	s.View.Pending = true
	s.View.Message = "正在核对原操作的结果，请勿重复发起。"
	s.LeaseUntil = time.Now().Add(12 * time.Second)
	if err := a.save(ctx, key, s); err != nil {
		return err
	}
	op := *s.Operation
	data, err := api.Call(ctx, "POST", op.Path, op.Body, id)
	var result Result
	if err == nil {
		result, err = receipt(op, data)
	}
	if err != nil {
		var e *apiError
		if !errors.As(err, &e) || e.code == "OPERATION_PENDING" || e.code == "DEPENDENCY_UNAVAILABLE" {
			s.View.Message = "暂时无法确认结果。请重试原操作，系统将沿用同一提交编号。"
			s.LeaseUntil = time.Time{}
			return a.save(ctx, key, s)
		}
		result = Result{Message: describe(err), Done: true}
	}
	s.display(result, Intent{})
	s.LastID = id
	return a.save(ctx, key, s)
}

func (a *agent) advance(ctx context.Context, key string, api Caller, s *state, t turn) error {
	if t.Confirm != "" {
		return a.confirm(ctx, key, api, s, t.Confirm)
	}
	if s.View.Pending {
		return nil
	}
	if t.Reset || oneOf(t.Message, "算了", "不要了", "取消", "放弃", "重新开始", "重来", "不确认", "不办了", "暂不执行") {
		s.welcome()
		return a.save(ctx, key, s)
	}
	s.View.Welcome = false
	in := Intent{}
	if t.Choice != "" {
		for i, c := range s.View.Options {
			if c.Value == t.Choice {
				in = s.Options[i]
				break
			}
		}
		if in.Action == "" {
			return errStale
		}
	} else if i := ordinal(t.Message); i >= 0 && len(s.Options) > 0 {
		if s.Draft.Action == "" {
			s.View.Message = "请点击对应记录的操作按钮，或告诉我要办理的记录编号。"
			return nil
		}
		if i >= len(s.Options) {
			s.View.Message = "请从当前列出的选项中选一个。"
			return nil
		}
		in = s.Options[i]
	} else {
		if oneOf(t.Message, "确认", "确认执行", "是", "好的", "确定", "提交") && s.Operation != nil {
			s.View.Message = "请核对下方内容，再点击确认执行。"
			return nil
		}
		if sensitive.MatchString(t.Message) {
			s.View.Message = "请去掉密码、密钥、邮箱、手机号或签到码后再发。"
			return nil
		}
		var err error
		in, err = a.parse(ctx, t.Message, s.Draft)
		if err != nil {
			var upstream *upstreamError
			if errors.As(err, &upstream) {
				code := ""
				if upstream.code != "" {
					code = " " + upstream.code
				}
				s.View.Message = fmt.Sprintf("DeepSeek 请求失败（HTTP %d%s）。请检查 API Key、模型名和额度；服务端日志已记录状态与错误码。", upstream.status, code)
			} else {
				s.View.Message = "DeepSeek 暂时无法理解这条消息，请稍后重试，或直接从对应业务页面办理。"
			}
			return nil
		}
	}
	if !validIntent(in) {
		s.View.Message = "你想查座位、申请教室，还是报修？请一次说一件事，或补充上一步需要的信息。"
		return nil
	}
	result, err := prepare(ctx, api, in)
	if err != nil {
		result = Result{Message: describe(err)}
	}
	s.display(result, in)
	return a.save(ctx, key, s)
}

func oneOf(s string, choices ...string) bool {
	for _, v := range choices {
		if strings.TrimSpace(s) == v {
			return true
		}
	}
	return false
}
