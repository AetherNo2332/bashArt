package journal

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/audit/api"
	"bashart/backend/foundation/tx"
)

// fakeStore is a pure in-memory api.Journal: no DB, no HTTP, no filesystem.
type fakeStore struct {
	mu   sync.Mutex
	rows []api.Entry
	fail error
}

func (f *fakeStore) Insert(_ context.Context, entry api.Entry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	f.rows = append(f.rows, entry)
	return nil
}

func (f *fakeStore) InsertTx(_ context.Context, txn tx.Tx, entry api.Entry) error {
	if txn == nil {
		return errors.New("nil transaction")
	}
	return f.Insert(context.Background(), entry)
}

func (f *fakeStore) Page(_ context.Context, filter api.Filter) ([]api.Entry, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []api.Entry
	for _, row := range f.rows {
		if filter.ActorUserID != "" && row.ActorUserID != filter.ActorUserID {
			continue
		}
		if filter.Action != "" && row.Action != filter.Action {
			continue
		}
		out = append(out, row)
	}
	return out, int64(len(out)), nil
}

func newJournal(t *testing.T, store Store) *T {
	t.Helper()
	now := time.Date(2026, 12, 14, 9, 30, 0, 0, time.UTC)
	var seq int
	var mu sync.Mutex
	inner, err := New(Deps{
		Store: store,
		Now:   func() time.Time { return now },
		NewID: func() (string, error) {
			mu.Lock()
			defer mu.Unlock()
			seq++
			return "id-" + string(rune('0'+seq)), nil
		},
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner
}

func TestNew_RequiresPorts(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
	if _, err := New(Deps{Store: &fakeStore{}}); err == nil {
		t.Fatal("missing clock/id accepted")
	}
}

func TestAppend_RejectsMissingActor(t *testing.T) {
	inner := newJournal(t, &fakeStore{})
	if err := inner.Append(context.Background(), api.Entry{Action: "x", TargetType: "user"}); !errors.Is(err, api.ErrInvalidEntry) {
		t.Fatalf("err = %v", err)
	}
}

func TestAppend_FillsIdentityAndWrapsFailures(t *testing.T) {
	store := &fakeStore{}
	inner := newJournal(t, store)
	if err := inner.Append(context.Background(), api.Entry{ActorUserID: "a1", Action: "x", TargetType: "user"}); err != nil {
		t.Fatalf("append: %v", err)
	}
	if len(store.rows) != 1 || store.rows[0].ID != "id-1" || store.rows[0].CreatedAt.IsZero() {
		t.Fatalf("row not prepared: %+v", store.rows)
	}

	store.fail = errors.New("disk gone")
	err := inner.Append(context.Background(), api.Entry{ActorUserID: "a1", Action: "x", TargetType: "user"})
	if !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestQuery_RejectsLimitAboveMax(t *testing.T) {
	inner := newJournal(t, &fakeStore{})
	if _, _, err := inner.Query(context.Background(), api.Filter{Limit: api.MaxPageLimit + 1}); !errors.Is(err, api.ErrLimitOutOfRange) {
		t.Fatalf("err = %v", err)
	}
}

func TestAppend_IsConcurrencySafe(t *testing.T) {
	store := &fakeStore{}
	inner := newJournal(t, store)
	const workers = 64
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			if err := inner.Append(context.Background(), api.Entry{ActorUserID: "a", Action: "x", TargetType: "user"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	// The id sequence is shared, so uniqueness is the invariant under test.
	seen := map[string]bool{}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.rows) != workers {
		t.Fatalf("rows = %d, want %d", len(store.rows), workers)
	}
	for _, row := range store.rows {
		if seen[row.ID] {
			t.Fatalf("duplicate id %q", row.ID)
		}
		seen[row.ID] = true
	}
}
