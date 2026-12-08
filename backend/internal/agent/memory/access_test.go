package memory

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	agent "yingce/backend/internal/agent"
)

type stubStore struct {
	records map[string]agent.Record
	loadErr error
	saveErr error
	loads   int
	saves   int
}

func (s *stubStore) Load(_ context.Context, scope agent.Scope) (agent.Record, error) {
	s.loads++
	if s.loadErr != nil {
		return agent.Record{}, s.loadErr
	}
	return s.records[scope.OwnerID], nil
}

func (s *stubStore) Save(_ context.Context, record agent.Record) error {
	s.saves++
	if s.saveErr != nil {
		return s.saveErr
	}
	s.records[record.Scope.OwnerID] = record
	return nil
}

type stubPolicy struct {
	deny  bool
	calls []string
}

func (p *stubPolicy) Allow(_ context.Context, scope agent.Scope, action string) error {
	p.calls = append(p.calls, scope.OwnerID+":"+action)
	if p.deny {
		return errors.New("denied")
	}
	return nil
}

func validScope() agent.Scope {
	return agent.Scope{OwnerID: "user-1", BusinessType: "canvas", BusinessID: "canvas-1"}
}

func TestMemoryAccessHappyPath(t *testing.T) {
	store := &stubStore{records: map[string]agent.Record{}}
	policy := &stubPolicy{}
	access := Access{Store: store, Policy: policy}
	scope := validScope()
	record := agent.Record{Scope: scope, Revision: 1, Payload: json.RawMessage(`{"entries":[]}`)}
	if err := access.Save(context.Background(), scope, record); err != nil {
		t.Fatal(err)
	}
	loaded, err := access.Load(context.Background(), scope)
	if err != nil || loaded.Revision != 1 {
		t.Fatalf("Load() = %#v, %v", loaded, err)
	}
	if len(policy.calls) != 2 || policy.calls[0] != "user-1:memory.write" || policy.calls[1] != "user-1:memory.read" {
		t.Fatalf("policy calls = %#v", policy.calls)
	}
}

func TestMemoryAccessFailsClosedOnMissingPortsAndScope(t *testing.T) {
	ctx := context.Background()
	scope := validScope()
	record := agent.Record{Scope: scope, Revision: 1, Payload: json.RawMessage(`{}`)}
	cases := []struct {
		name   string
		access Access
		scope  agent.Scope
		want   error
	}{
		{"nil store", Access{Policy: &stubPolicy{}}, scope, ErrStoreRequired},
		{"nil policy", Access{Store: &stubStore{}}, scope, ErrPolicyRequired},
		{"empty owner", Access{Store: &stubStore{}, Policy: &stubPolicy{}}, agent.Scope{BusinessType: "canvas", BusinessID: "c"}, ErrScopeRequired},
		{"blank business type", Access{Store: &stubStore{}, Policy: &stubPolicy{}}, agent.Scope{OwnerID: "u", BusinessType: " ", BusinessID: "c"}, ErrScopeRequired},
		{"empty business id", Access{Store: &stubStore{}, Policy: &stubPolicy{}}, agent.Scope{OwnerID: "u", BusinessType: "canvas"}, ErrScopeRequired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.access.Load(ctx, tc.scope); !errors.Is(err, tc.want) {
				t.Fatalf("Load() error = %v, want %v", err, tc.want)
			}
			if err := tc.access.Save(ctx, tc.scope, record); !errors.Is(err, tc.want) {
				t.Fatalf("Save() error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestMemoryAccessDeniedPolicyDoesNotTouchStore(t *testing.T) {
	store := &stubStore{records: map[string]agent.Record{}}
	access := Access{Store: store, Policy: &stubPolicy{deny: true}}
	scope := validScope()
	if _, err := access.Load(context.Background(), scope); err == nil {
		t.Fatal("denied load must fail")
	}
	if err := access.Save(context.Background(), scope, agent.Record{Scope: scope}); err == nil {
		t.Fatal("denied save must fail")
	}
	if store.loads != 0 || store.saves != 0 {
		t.Fatalf("store touched after denial: loads=%d saves=%d", store.loads, store.saves)
	}
}

func TestMemoryAccessRejectsMismatchedOrInvalidRecord(t *testing.T) {
	scope := validScope()
	store := &stubStore{records: map[string]agent.Record{}}
	access := Access{Store: store, Policy: &stubPolicy{}}
	if err := access.Save(context.Background(), scope, agent.Record{Scope: agent.Scope{OwnerID: "other"}}); !errors.Is(err, ErrScopeMismatch) {
		t.Fatalf("mismatched save error = %v", err)
	}
	if err := access.Save(context.Background(), scope, agent.Record{Scope: scope, Revision: -1}); !errors.Is(err, ErrRevisionInvalid) {
		t.Fatalf("negative revision error = %v", err)
	}
	if err := access.Save(context.Background(), scope, agent.Record{Scope: scope, Payload: json.RawMessage(`{`)}); !errors.Is(err, ErrPayloadInvalid) {
		t.Fatalf("invalid payload error = %v", err)
	}
	store.records[scope.OwnerID] = agent.Record{Scope: agent.Scope{OwnerID: "other"}, Revision: 1}
	if _, err := access.Load(context.Background(), scope); !errors.Is(err, ErrRecordScopeMismatch) {
		t.Fatalf("mismatched load error = %v", err)
	}
}

func TestMemoryAccessPropagatesStoreErrors(t *testing.T) {
	store := &stubStore{loadErr: errors.New("db down"), saveErr: errors.New("db down")}
	access := Access{Store: store, Policy: &stubPolicy{}}
	scope := validScope()
	if _, err := access.Load(context.Background(), scope); err == nil {
		t.Fatal("load error must propagate")
	}
	if err := access.Save(context.Background(), scope, agent.Record{Scope: scope}); err == nil {
		t.Fatal("save error must propagate")
	}
}
