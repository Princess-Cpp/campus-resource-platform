package assistant

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"campus-resource-platform/backend/migrations"
	"github.com/go-sql-driver/mysql"
)

// Inject a lost reply at the transport boundary. The packaged browser suite
// separately verifies the real module's idempotent writes through public HTTP.
type lostReply struct{ keys []string }

func (l *lostReply) Call(_ context.Context, method, path string, body json.RawMessage, key string) (json.RawMessage, error) {
	if method != "POST" || path != ordersPath || string(body) != `{"roomId":"room-101"}` {
		return nil, errors.New("unexpected operation")
	}
	l.keys = append(l.keys, key)
	if len(l.keys) == 1 {
		return nil, errUnavailable
	}
	return json.RawMessage(`{"id":"WO-recovery","state":"REPORTED","roomName":"自习室101"}`), nil
}

func TestAssistantLostReplyRecovery(t *testing.T) {
	dsn := os.Getenv("M3_E2E_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated campus_m3_e2e_check")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || cfg.DBName != "campus_m3_e2e_check" {
		t.Fatal("isolated database required")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal("cannot open test database")
	}
	defer db.Close()
	ctx := t.Context()
	if err = migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	a := &agent{db: db}
	key := nonce() + nonce()
	defer db.Exec("DELETE FROM d_assistant_sessions WHERE session_hash=?", key)
	s := state{}
	s.display(Result{Operation: &Operation{Action: "report_fault", Path: ordersPath, Summary: "测试报修", Body: json.RawMessage(`{"roomId":"room-101"}`)}}, Intent{})
	id := s.View.Confirmation.ID
	if err = a.save(ctx, key, &s); err != nil {
		t.Fatal(err)
	}
	stale := s
	l := &lostReply{}
	if err = a.confirm(ctx, key, l, &s, id); err != nil || !s.View.Pending {
		t.Fatal("unknown write not retained", err)
	}
	if err = a.confirm(ctx, key, l, &stale, id); !errors.Is(err, errStale) {
		t.Fatal("stale duplicate accepted")
	}
	a = &agent{db: db}
	s, err = a.load(ctx, key)
	if err != nil || !s.View.Pending || s.View.Confirmation.ID != id {
		t.Fatal("pending operation not recovered", err)
	}
	if err = a.advance(ctx, key, l, &s, turn{Reset: true}); err != nil || !s.View.Pending {
		t.Fatal("pending operation was dropped")
	}
	if err = a.confirm(ctx, key, l, &s, id); err != nil || s.View.Pending || s.Operation != nil || s.LastID != id {
		t.Fatal("retry failed", err)
	}
	if err = a.confirm(ctx, key, l, &s, id); err != nil || len(l.keys) != 2 || l.keys[0] != id || l.keys[1] != id {
		t.Fatal("retry changed id or repeated completed write")
	}
}
