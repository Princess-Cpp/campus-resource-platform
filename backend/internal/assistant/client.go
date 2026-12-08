package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

var publicRead = regexp.MustCompile(`^/api/v1/(resources/availability|m1/bookings|m2/(session|rooms|applications(/[A-Za-z0-9_-]+)?)|m3/(session|rooms|workorders(/[A-Za-z0-9_-]+)?))$`)
var publicWrite = regexp.MustCompile(`^/api/v1/(m1/bookings(/[A-Za-z0-9_-]+/cancel)?|m2/applications(/[A-Za-z0-9_-]+/actions)?|m3/workorders(/[A-Za-z0-9_-]+/actions)?)$`)
var noRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
var localHTTP = &http.Client{Timeout: 8 * time.Second, CheckRedirect: noRedirect, Transport: &http.Transport{MaxIdleConnsPerHost: 8, IdleConnTimeout: 30 * time.Second}}
var errUnavailable = errors.New("unavailable")

type apiError struct {
	status int
	code   string
}

func (e *apiError) Error() string { return e.code }

type publicAPI struct {
	base, csrf, trace string
	cookie            *http.Cookie
}

func (api publicAPI) Call(ctx context.Context, method, path string, body json.RawMessage, key string) (json.RawMessage, error) {
	u, err := url.ParseRequestURI(path)
	if err != nil || u.RawPath != "" || u.IsAbs() || u.Host != "" ||
		!(method == "GET" && publicRead.MatchString(u.Path) && key == "" && len(body) == 0 ||
			method == "POST" && publicWrite.MatchString(u.Path) && u.RawQuery == "" && key != "") {
		return nil, &apiError{403, "FORBIDDEN"}
	}
	req, err := http.NewRequestWithContext(ctx, method, api.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, errUnavailable
	}
	req.AddCookie(api.cookie)
	req.Header.Set("X-Correlation-Id", api.trace)
	if method == "POST" {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", api.csrf)
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := localHTTP.Do(req)
	if err != nil {
		return nil, errUnavailable
	}
	defer res.Body.Close()
	var env struct {
		Data  json.RawMessage
		Error struct{ Code string }
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil || json.Unmarshal(raw, &env) != nil {
		return nil, errUnavailable
	}
	if res.StatusCode >= 400 && res.StatusCode < 500 && env.Error.Code != "" {
		return nil, &apiError{res.StatusCode, env.Error.Code}
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || env.Error.Code != "" || len(env.Data) == 0 {
		return nil, errUnavailable
	}
	return env.Data, nil
}

func describe(err error) string {
	var e *apiError
	if !errors.As(err, &e) {
		return "暂时无法获取业务结果，请稍后重试。"
	}
	messages := map[string]string{
		"RESOURCE_CONFLICT":     "该时段已被占用，请换一个时段或位置。",
		"RESOURCE_UNAVAILABLE":  "该位置暂不可用，请重新查询。",
		"INVALID_INPUT":         "业务系统未接受这组参数，请检查开放时间、预约日期和填写内容。",
		"INVALID_STATE":         "记录当前状态或办理时间不允许这项操作。",
		"VERSION_CONFLICT":      "记录已发生变化，请重新查询后再操作。",
		"NOT_FOUND":             "找不到这条记录，或你没有查看权限。",
		"CLOSED":                "所选时间不在开放时段内，请更换时段。",
		"APPROVERS_UNAVAILABLE": "当前没有可用的审批人，请联系管理员。",
		"FORBIDDEN":             "当前账号没有这项操作的权限。",
		"UNAUTHENTICATED":       "登录已过期，请重新登录。",
		"CSRF_INVALID":          "会话已变化，请刷新页面。",
	}
	if s := messages[e.code]; s != "" {
		return s
	}
	return "该操作未获业务系统受理，请在对应模块核对记录。"
}
