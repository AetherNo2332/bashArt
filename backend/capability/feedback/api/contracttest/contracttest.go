// Package contracttest exercises the capability/feedback public contract
// against an in-memory Store port without a database, HTTP server or wall clock.
package contracttest

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/feedback/api"
	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// Contract is the combined capability surface exercised by Run.
type Contract interface {
	api.UserFeedback
	api.AdminFeedback
}

// Deps aliases api.Deps so root package tests can run without naming api.Deps.
type Deps = api.Deps

// MemoryStore is an in-memory Store implementation for contract testing.
type MemoryStore struct {
	mu   sync.Mutex
	rows map[string]api.Feedback
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{rows: map[string]api.Feedback{}}
}

// Create implements api.Store.
func (m *MemoryStore) Create(_ context.Context, fb api.Feedback, then func(tx.Tx) error) (api.Feedback, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.rows[fb.ID]; exists {
		return api.Feedback{}, api.ErrConflict
	}
	if then != nil {
		if err := then(nil); err != nil {
			return api.Feedback{}, err
		}
	}
	m.rows[fb.ID] = fb
	return fb, nil
}

// Get implements api.Store.
func (m *MemoryStore) Get(_ context.Context, id string) (api.Feedback, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	fb, ok := m.rows[id]
	return fb, ok, nil
}

// ListMine implements api.Store.
func (m *MemoryStore) ListMine(_ context.Context, userID string, query api.ListMineQuery) ([]api.Feedback, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var filtered []api.Feedback
	for _, fb := range m.rows {
		if fb.UserID != userID {
			continue
		}
		if query.Status != "" && fb.Status != query.Status {
			continue
		}
		filtered = append(filtered, fb)
	}
	return pageRows(filtered, query.Page, query.PageSize), int64(len(filtered)), nil
}

// AdminList implements api.Store.
func (m *MemoryStore) AdminList(_ context.Context, query api.AdminListQuery) ([]api.Feedback, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	kw := strings.ToLower(strings.TrimSpace(query.Keyword))
	var filtered []api.Feedback
	for _, fb := range m.rows {
		if query.Status != "" && fb.Status != query.Status {
			continue
		}
		if query.Category != "" && fb.Category != query.Category {
			continue
		}
		if query.UserID != "" && fb.UserID != query.UserID {
			continue
		}
		if kw != "" && !strings.Contains(strings.ToLower(fb.Title), kw) && !strings.Contains(strings.ToLower(fb.Content), kw) {
			continue
		}
		filtered = append(filtered, fb)
	}
	return pageRows(filtered, query.Page, query.PageSize), int64(len(filtered)), nil
}

// Update implements api.Store.
func (m *MemoryStore) Update(_ context.Context, fb api.Feedback, expectedRevision int64, then func(tx.Tx) error) (api.Feedback, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.rows[fb.ID]
	if !ok {
		return api.Feedback{}, api.ErrNotFound
	}
	if current.Revision != expectedRevision {
		return api.Feedback{}, api.ErrConflict
	}
	if then != nil {
		if err := then(nil); err != nil {
			return api.Feedback{}, err
		}
	}
	m.rows[fb.ID] = fb
	return fb, nil
}

// Archive implements api.Store.
func (m *MemoryStore) Archive(_ context.Context, id string, archivedAt time.Time, expectedRevision int64, then func(tx.Tx) error) (api.Feedback, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.rows[id]
	if !ok {
		return api.Feedback{}, api.ErrNotFound
	}
	if current.Revision != expectedRevision {
		return api.Feedback{}, api.ErrConflict
	}
	if current.Status == api.StatusArchived {
		return current, nil
	}
	if then != nil {
		if err := then(nil); err != nil {
			return api.Feedback{}, err
		}
	}
	current.Status = api.StatusArchived
	current.ArchivedAt = &archivedAt
	current.UpdatedAt = archivedAt
	current.Revision = expectedRevision + 1
	m.rows[id] = current
	return current, nil
}

// Delete implements api.Store.
func (m *MemoryStore) Delete(_ context.Context, id string, then func(tx.Tx) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.rows[id]; !ok {
		return api.ErrNotFound
	}
	if then != nil {
		if err := then(nil); err != nil {
			return err
		}
	}
	delete(m.rows, id)
	return nil
}

func pageRows(rows []api.Feedback, page, pageSize int) []api.Feedback {
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].CreatedAt.Equal(rows[j].CreatedAt) {
			return rows[i].CreatedAt.After(rows[j].CreatedAt)
		}
		return rows[i].ID > rows[j].ID
	})
	start := (page - 1) * pageSize
	if start >= len(rows) {
		return []api.Feedback{}
	}
	end := start + pageSize
	if end > len(rows) {
		end = len(rows)
	}
	return rows[start:end]
}

type fixedClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fixedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

type seqIDGen struct {
	mu  sync.Mutex
	seq int
}

func (g *seqIDGen) NewID() (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.seq++
	return fmt.Sprintf("fb-%03d", g.seq), nil
}

type memAudit struct {
	mu      sync.Mutex
	entries []audit.Entry
}

func (a *memAudit) AppendTx(_ context.Context, _ tx.Tx, entry audit.Entry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries = append(a.entries, entry)
	return nil
}

type mapAdminCheck struct {
	admins map[string]bool
}

func (a mapAdminCheck) IsAdmin(_ context.Context, actor string) (bool, error) {
	return a.admins[actor], nil
}

// Run exercises the feedback public contract with positive and negative cases.
func Run(t *testing.T, newModule func(Deps) (Contract, error)) {
	t.Helper()
	ctx := context.Background()
	base := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

	fixture := func() (Contract, *memAudit) {
		t.Helper()
		aud := &memAudit{}
		mod, err := newModule(Deps{
			Store:      NewMemoryStore(),
			Audit:      aud,
			Clock:      &fixedClock{now: base},
			IDGen:      &seqIDGen{},
			AdminCheck: mapAdminCheck{admins: map[string]bool{"admin-1": true}},
		})
		if err != nil {
			t.Fatalf("new module: %v", err)
		}
		return mod, aud
	}

	t.Run("submit_and_list_mine_isolates_users", func(t *testing.T) {
		mod, _ := fixture()
		fb1, err := mod.Submit(ctx, "user-1", api.SubmitRequest{
			Category: api.CategoryBug, Title: "Crash on export", Content: "Steps to reproduce",
		})
		if err != nil {
			t.Fatalf("submit user-1: %v", err)
		}
		if fb1.Status != api.StatusOpen || fb1.Revision != 1 || fb1.UserID != "user-1" {
			t.Fatalf("unexpected submitted row: %+v", fb1)
		}
		if _, err := mod.Submit(ctx, "user-2", api.SubmitRequest{
			Category: api.CategoryBilling, Title: "Invoice question", Content: "Need receipt",
		}); err != nil {
			t.Fatalf("submit user-2: %v", err)
		}

		page, err := mod.ListMine(ctx, "user-1", api.ListMineQuery{Page: 1, PageSize: 10})
		if err != nil {
			t.Fatalf("list mine: %v", err)
		}
		if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != fb1.ID {
			t.Fatalf("list mine = %+v", page)
		}
	})

	t.Run("auth_fail_closed", func(t *testing.T) {
		mod, _ := fixture()
		if _, err := mod.Submit(ctx, "", api.SubmitRequest{
			Category: api.CategoryOther, Title: "T", Content: "C",
		}); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("empty actor submit = %v, want ErrUnauthenticated", err)
		}
		if _, err := mod.ListMine(ctx, "", api.ListMineQuery{}); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("empty user list mine = %v, want ErrUnauthenticated", err)
		}
		if _, err := mod.AdminUpdate(ctx, "user-1", "fb-001", api.AdminUpdateRequest{ExpectedRevision: 1}); !errors.Is(err, api.ErrForbidden) {
			t.Fatalf("non-admin update = %v, want ErrForbidden", err)
		}
		if _, err := mod.AdminArchive(ctx, "", "fb-001", 1); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("empty actor archive = %v, want ErrUnauthenticated", err)
		}
		if err := mod.AdminDelete(ctx, "user-1", "fb-001"); !errors.Is(err, api.ErrForbidden) {
			t.Fatalf("non-admin delete = %v, want ErrForbidden", err)
		}
	})

	t.Run("admin_triage_cas_archive_and_delete", func(t *testing.T) {
		mod, aud := fixture()
		created, err := mod.Submit(ctx, "user-1", api.SubmitRequest{
			Category: api.CategoryFeature, Title: "Dark mode", Content: "Please add dark mode",
		})
		if err != nil {
			t.Fatalf("submit: %v", err)
		}

		// Filter via AdminList.
		listed, err := mod.AdminList(ctx, api.AdminListQuery{
			Category: api.CategoryFeature, UserID: "user-1", Keyword: "dark", Page: 1, PageSize: 10,
		})
		if err != nil || listed.Total != 1 || listed.Items[0].ID != created.ID {
			t.Fatalf("admin list = %+v err=%v", listed, err)
		}

		// Update status + reply at revision 1 -> revision 2.
		inProg := api.StatusInProgress
		reply := "Scheduled for next sprint"
		updated, err := mod.AdminUpdate(ctx, "admin-1", created.ID, api.AdminUpdateRequest{
			Status: &inProg, AdminReply: &reply, ExpectedRevision: 1,
		})
		if err != nil {
			t.Fatalf("admin update: %v", err)
		}
		if updated.Status != api.StatusInProgress || updated.AdminReply != reply || updated.RepliedBy != "admin-1" || updated.RepliedAt == nil || updated.Revision != 2 {
			t.Fatalf("updated = %+v", updated)
		}

		// Stale revision rejected with ErrConflict.
		if _, err := mod.AdminUpdate(ctx, "admin-1", created.ID, api.AdminUpdateRequest{
			Status: &inProg, ExpectedRevision: 1,
		}); !errors.Is(err, api.ErrConflict) {
			t.Fatalf("stale update = %v, want ErrConflict", err)
		}

		// Archive at revision 2 -> revision 3.
		archived, err := mod.AdminArchive(ctx, "admin-1", created.ID, 2)
		if err != nil {
			t.Fatalf("admin archive: %v", err)
		}
		if archived.Status != api.StatusArchived || archived.ArchivedAt == nil || archived.Revision != 3 {
			t.Fatalf("archived = %+v", archived)
		}

		// Idempotent archive at current revision returns unchanged row without new audit.
		again, err := mod.AdminArchive(ctx, "admin-1", created.ID, 3)
		if err != nil || again.Revision != 3 {
			t.Fatalf("idempotent archive = %+v err=%v", again, err)
		}

		// Modifying an archived row is rejected with ErrConflict.
		if _, err := mod.AdminUpdate(ctx, "admin-1", created.ID, api.AdminUpdateRequest{
			Status: &inProg, ExpectedRevision: 3,
		}); !errors.Is(err, api.ErrConflict) {
			t.Fatalf("update archived = %v, want ErrConflict", err)
		}

		// Delete succeeds and subsequent get reports ErrNotFound.
		if err := mod.AdminDelete(ctx, "admin-1", created.ID); err != nil {
			t.Fatalf("admin delete: %v", err)
		}
		if _, err := mod.AdminGet(ctx, created.ID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("get after delete = %v, want ErrNotFound", err)
		}

		// Three mutating admin ops audited: update, archive, delete.
		if len(aud.entries) != 3 {
			t.Fatalf("audit entries = %d (%+v), want 3", len(aud.entries), aud.entries)
		}
		if aud.entries[0].Action != "feedback.update" || aud.entries[1].Action != "feedback.archive" || aud.entries[2].Action != "feedback.delete" {
			t.Fatalf("audit actions = %+v", aud.entries)
		}
	})
}
