package http

import (
	"context"
	"database/sql"
	"fmt"
	nethttp "net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"bashart/backend/capability/agent/api/dto"
	"bashart/backend/capability/agent/store"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

// httpOwnerGate is the permissive default for the injected store owner gate.
type httpOwnerGate struct{}

func (httpOwnerGate) CheckActiveOwner(context.Context, string) error { return nil }

// httpRunOccupancy is the permissive default for the cleanup occupancy port.
type httpRunOccupancy struct{}

func (httpRunOccupancy) InFlightForRun(context.Context, string, string) (bool, error) {
	return false, nil
}

// httpSuspendableGate lets one test flip the trusted account status.
type httpSuspendableGate struct{ suspended atomic.Bool }

func (g *httpSuspendableGate) CheckActiveOwner(context.Context, string) error {
	if g.suspended.Load() {
		return fmt.Errorf("identity: denied: account status suspended")
	}
	return nil
}

// TestQueuePromoteAndResumeDeniedForSuspendedOwner proves the management entry
// maps the trusted store gate to 403 and leaves the queue untouched, even when
// the caller-resolution layer has already handed over a caller id.
func TestQueuePromoteAndResumeDeniedForSuspendedOwner(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-http-lifecycle.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	seq := 0
	gate := &httpSuspendableGate{}
	st, err := store.New(store.Deps{
		DB: store.WrapSQL(db), Dialect: store.SQLite, Now: func() time.Time { return now },
		NewID:     func() (string, error) { seq++; return fmt.Sprintf("id_%03d", seq), nil },
		OwnerGate: gate, RunOccupancy: httpRunOccupancy{},
	})
	if err != nil {
		t.Fatal(err)
	}
	sent, err := st.SendFirst(ctx, store.SendInput{
		UserID: "alice", ScopeType: "drama", ScopeID: "work_01", IdempotencyKey: "http-susp-1",
		Fingerprint: "fp-http-susp-1", Text: "hello", DefinitionID: "platform.agent", DefinitionVersion: 1,
		ModelID: "model_a", SelectionsJSON: "[]", SkillIDsJSON: "[]", Mode: "queue",
	})
	if err != nil {
		t.Fatalf("SendFirst: %v", err)
	}
	paused := true
	q, err := st.UpdateQueue(ctx, "alice", sent.SessionID, 1, &paused, "")
	if err != nil || q.Revision != 2 {
		t.Fatalf("pause: %+v %v", q, err)
	}

	send, err := NewSend(SendDeps{Store: st, Definitions: sendUnitDefs{}, Scopes: sendUnitScopes{}, Authorizer: sendUnitAuth{}})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := New(Deps{
		Send: send, Store: st,
		ResolveCaller: func(r *nethttp.Request) (dto.Caller, error) {
			return dto.Caller{UserID: strings.TrimSpace(r.Header.Get("X-User"))}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := nethttp.NewServeMux()
	handler.Register(mux)

	gate.suspended.Store(true)
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(nethttp.MethodPost, "/agent/sessions/"+sent.SessionID+"/queue", strings.NewReader(body))
		req.Header.Set("X-User", "alice")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	promote := fmt.Sprintf(`{"revision":2,"promote_message_id":%q}`, sent.MessageID)
	if rec := post(promote); rec.Code != nethttp.StatusForbidden || !strings.Contains(rec.Body.String(), "queue_update_failed") {
		t.Fatalf("suspended promote = %d %s, want 403 queue_update_failed", rec.Code, rec.Body.String())
	}
	if rec := post(`{"revision":2,"paused":false}`); rec.Code != nethttp.StatusForbidden {
		t.Fatalf("suspended resume = %d %s, want 403", rec.Code, rec.Body.String())
	}
	after, items, err := st.GetQueue(ctx, "alice", sent.SessionID)
	if err != nil || after.Revision != 2 || !after.Paused || len(items) != 1 || items[0].Promoted {
		t.Fatalf("suspended queue requests changed durable state: %+v %+v %v", after, items, err)
	}
	if got := statusOf(store.ErrOwnerInactive); got != nethttp.StatusForbidden {
		t.Fatalf("statusOf(ErrOwnerInactive) = %d, want 403", got)
	}

	// Re-activation makes the same promote succeed through the same route.
	gate.suspended.Store(false)
	if rec := post(promote); rec.Code != nethttp.StatusOK {
		t.Fatalf("promote after reactivation = %d %s", rec.Code, rec.Body.String())
	}
	after, items, err = st.GetQueue(ctx, "alice", sent.SessionID)
	if err != nil || after.Revision != 3 || !items[0].Promoted {
		t.Fatalf("promoted queue state = %+v %+v %v", after, items, err)
	}
}
