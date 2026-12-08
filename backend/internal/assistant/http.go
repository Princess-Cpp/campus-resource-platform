package assistant

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

type agent struct {
	db           *sql.DB
	model        *deepSeek
	authenticate func(*http.Request) (*http.Cookie, error)
}

func Register(r *gin.Engine, db *sql.DB, apiKey, model string, authenticate func(*http.Request) (*http.Cookie, error)) {
	a := &agent{db: db, authenticate: authenticate}
	if apiKey != "" {
		a.model = newDeepSeek(apiKey, model)
	}
	r.GET("/api/v1/assistant/session", a.handle)
	r.POST("/api/v1/assistant/turn", a.handle)
}

func decodeTurn(r *http.Request) (turn, error) {
	var t turn
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(&t) != nil || d.Decode(&struct{}{}) != io.EOF {
		return t, errors.New("invalid json")
	}
	t.Message = strings.TrimSpace(t.Message)
	fields := 0
	for _, ok := range []bool{t.Reset, t.Choice != "", t.Confirm != "", t.Message != ""} {
		if ok {
			fields++
		}
	}
	if fields != 1 || utf8.RuneCountInString(t.Message) > 1000 || len(t.Choice) > 64 || len(t.Confirm) > 64 {
		return t, errors.New("invalid input")
	}
	return t, nil
}

func (a *agent) handle(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	ctx := c.Request.Context()
	fail := func(status int, code string) {
		c.JSON(status, gin.H{"error": gin.H{"code": code}, "correlationId": c.GetString("trace")})
	}
	cookie, err := a.authenticate(c.Request)
	if err != nil || cookie == nil || cookie.Value == "" {
		fail(401, "UNAUTHENTICATED")
		return
	}
	h := sha256.Sum256([]byte(cookie.Value))
	key := hex.EncodeToString(h[:])
	s, err := a.load(ctx, key)
	if err != nil {
		fail(503, "DEPENDENCY_UNAVAILABLE")
		return
	}
	if c.Request.Method == http.MethodPost {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
		t, err := decodeTurn(c.Request)
		if err != nil {
			fail(400, "INVALID_INPUT")
			return
		}
		// Use the actual listening socket, never Host, forwarded headers or model output.
		local, ok := c.Request.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
		if !ok {
			fail(503, "DEPENDENCY_UNAVAILABLE")
			return
		}
		api := publicAPI{base: "http://" + local.String(), cookie: cookie, csrf: c.GetHeader("X-CSRF-Token"), trace: c.GetString("trace")}
		if err = a.advance(ctx, key, api, &s, t); errors.Is(err, errStale) {
			s, err = a.load(ctx, key)
			if err == nil && (s.LastID != t.Confirm || t.Confirm == "") {
				s.View.Message = "会话已变化，请核对当前进度，再选择下一步。\n" + s.View.Message
			}
		}
		if err != nil {
			fail(503, "DEPENDENCY_UNAVAILABLE")
			return
		}
	}
	s.View.Mode = "local"
	if a.model != nil {
		s.View.Mode = "deepseek"
	}
	c.JSON(200, gin.H{"data": s.View, "correlationId": c.GetString("trace")})
}

func Cleanup(ctx context.Context, db *sql.DB) {
	for {
		_, _ = db.ExecContext(ctx, "DELETE FROM d_assistant_sessions WHERE expires_at<=UTC_TIMESTAMP(6) LIMIT 500")
		select {
		case <-ctx.Done():
			return
		case <-time.After(15 * time.Minute):
		}
	}
}
