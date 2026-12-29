package curation

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"bashart/backend/capability/skills/api"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/tx"
)

type fakeClock struct{ now time.Time }

func (c fakeClock) Now() time.Time { return c.now }

type seqID struct{ n int }

func (g *seqID) NewID() (string, error) {
	g.n++
	return fmt.Sprintf("cur-%d", g.n), nil
}

type fakeAuthz struct{}

func (fakeAuthz) Authorize(_ context.Context, p identity.Principal, req identity.AccessRequest) error {
	if req.Capability == identity.CapAdmin && p.Role != "admin" {
		return errors.New("admin required")
	}
	return nil
}

type fakeStore struct{ snap api.CurationSnapshot }

func (s *fakeStore) GetCuration(_ context.Context) (api.CurationSnapshot, error) { return s.snap, nil }

func (s *fakeStore) SaveCuration(_ context.Context, actor string, in api.UpdateCurationInput, now time.Time, _ func(tx.Tx) error) (api.CurationSnapshot, error) {
	if s.snap.Revision != in.ExpectedRevision {
		return api.CurationSnapshot{}, api.ErrRevisionConflict
	}
	s.snap = api.CurationSnapshot{
		Revision: in.ExpectedRevision + 1, Roots: in.Roots, Categories: in.Categories,
		Assignments: in.Assignments, UpdatedBy: actor, UpdatedAt: now,
	}
	return s.snap, nil
}

func TestCurationValidationAndCAS(t *testing.T) {
	fs := &fakeStore{}
	f, err := New(Deps{Store: fs, Clock: fakeClock{now: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)}, IDGen: &seqID{}, Authorizer: fakeAuthz{}})
	if err != nil {
		t.Fatal(err)
	}
	admin := identity.Principal{UserID: "admin-1", Role: "admin"}
	user := identity.Principal{UserID: "user-1", Role: "user"}

	if _, err := f.Update(context.Background(), user, api.UpdateCurationInput{}); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("non-admin err = %v, want ErrForbidden", err)
	}
	if _, err := f.Update(context.Background(), admin, api.UpdateCurationInput{
		Roots:      []api.CurationRoot{{RootTag: "video", Label: "Video", Enabled: true}},
		Categories: []api.CurationCategory{{RootTag: "missing", Name: "Bad", Enabled: true}},
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("unknown root err = %v, want ErrInvalidRequest", err)
	}

	updated, err := f.Update(context.Background(), admin, api.UpdateCurationInput{
		ExpectedRevision: 0,
		Roots:            []api.CurationRoot{{RootTag: "video", Label: "Video", SortOrder: 1, Enabled: true}},
		Categories:       []api.CurationCategory{{ID: "cat-1", RootTag: "video", Name: "Drama", SortOrder: 1, Enabled: true}},
		Assignments:      []api.CurationAssignment{{SkillID: "s1", RootTag: "video", CategoryID: "cat-1"}},
	})
	if err != nil || updated.Revision != 1 || len(updated.Roots) != 1 || updated.Roots[0].ID == "" {
		t.Fatalf("updated = %+v err=%v", updated, err)
	}
	if _, err := f.Update(context.Background(), admin, api.UpdateCurationInput{ExpectedRevision: 0}); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale err = %v, want ErrRevisionConflict", err)
	}
}
