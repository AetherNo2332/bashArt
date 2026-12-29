package defaults

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/skills/api"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/tx"
)

type fakeClock struct{ now time.Time }

func (c fakeClock) Now() time.Time { return c.now }

type fakeAuthz struct{}

func (fakeAuthz) Authorize(_ context.Context, p identity.Principal, req identity.AccessRequest) error {
	if req.Capability == identity.CapAdmin && p.Role != "admin" {
		return errors.New("admin required")
	}
	return nil
}

type fakeStore struct {
	snaps map[string]api.AgentSkillDefaultsSnapshot
}

func (s *fakeStore) GetAgentSkillDefaults(_ context.Context, scope string) (api.AgentSkillDefaultsSnapshot, error) {
	return s.snaps[scope], nil
}

func (s *fakeStore) SaveAgentSkillDefaults(_ context.Context, actor, scope string, expectedRevision int64, items []api.AgentSkillDefaultInput, now time.Time, _ func(tx.Tx) error) (api.AgentSkillDefaultsSnapshot, error) {
	cur := s.snaps[scope]
	if cur.Revision != expectedRevision {
		return api.AgentSkillDefaultsSnapshot{}, api.ErrRevisionConflict
	}
	rows := make([]api.AgentSkillDefault, 0, len(items))
	for _, it := range items {
		dangling := it.SkillID == "missing"
		var bytes int64
		if !dangling {
			bytes = 40
		}
		rows = append(rows, api.AgentSkillDefault{
			Scope: scope, SkillID: it.SkillID, VersionID: it.VersionID, SortOrder: it.SortOrder,
			Enabled: it.Enabled, Revision: expectedRevision + 1, UpdatedBy: actor, UpdatedAt: now,
			TotalBytes: bytes, Dangling: dangling,
		})
	}
	snap := api.AgentSkillDefaultsSnapshot{Scope: scope, Revision: expectedRevision + 1, Items: rows, UpdatedBy: actor, UpdatedAt: now}
	s.snaps[scope] = snap
	return snap, nil
}

func TestDefaultsCASAndTokenEstimate(t *testing.T) {
	fs := &fakeStore{snaps: map[string]api.AgentSkillDefaultsSnapshot{}}
	f, err := New(Deps{Store: fs, Clock: fakeClock{now: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)}, Authorizer: fakeAuthz{}})
	if err != nil {
		t.Fatal(err)
	}
	admin := identity.Principal{UserID: "admin-1", Role: "admin"}
	user := identity.Principal{UserID: "user-1", Role: "user"}

	if _, err := f.Get(context.Background(), user, "global"); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("non-admin err = %v, want ErrForbidden", err)
	}
	if _, err := f.Update(context.Background(), admin, api.UpdateAgentSkillDefaultsInput{Scope: "unknown"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("bad scope err = %v, want ErrInvalidRequest", err)
	}

	snap, err := f.Update(context.Background(), admin, api.UpdateAgentSkillDefaultsInput{
		Scope:            api.DefaultScopeDrama,
		ExpectedRevision: 0,
		Items: []api.AgentSkillDefaultInput{
			{SkillID: "live", SortOrder: 1, Enabled: true},
			{SkillID: "disabled", SortOrder: 2, Enabled: false},
			{SkillID: "missing", SortOrder: 3, Enabled: true},
		},
	})
	if err != nil {
		t.Fatalf("update defaults: %v", err)
	}
	if snap.Revision != 1 || snap.TotalBytes != 40 || snap.EstimatedTokens != 10 || snap.DanglingCount != 1 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if _, err := f.Update(context.Background(), admin, api.UpdateAgentSkillDefaultsInput{
		Scope:            api.DefaultScopeDrama,
		ExpectedRevision: 0,
	}); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale defaults err = %v, want ErrRevisionConflict", err)
	}
}
