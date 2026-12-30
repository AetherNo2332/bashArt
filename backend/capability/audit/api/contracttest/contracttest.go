// Package contracttest runs the audit capability contract against any
// implementation. It depends only on api/ plus an in-memory Journal fake, so it
// is the consumer-side proof that the contract is implementable and that the
// ledger cannot be rewritten.
package contracttest

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/audit/api"
	"bashart/backend/foundation/requestmeta"
	"bashart/backend/foundation/tx"
)

// memoryJournal is a zero-IO api.Journal: the fact that it fits in this file is
// the evidence that api/ exposes ports, not a repository handle.
type memoryJournal struct {
	entries  []api.Entry
	failNext bool
}

func (m *memoryJournal) Insert(_ context.Context, entry api.Entry) error {
	if m.failNext {
		m.failNext = false
		return errors.New("journal down")
	}
	m.entries = append(m.entries, entry)
	return nil
}

func (m *memoryJournal) InsertTx(_ context.Context, _ tx.Tx, entry api.Entry) error {
	return m.Insert(context.Background(), entry)
}

// noopTx is an open-transaction token for the contract double. The in-memory
// journal ignores it; the real adapter runs its INSERT on it.
type noopTx struct{}

func (noopTx) Exec(_ context.Context, _ string, _ ...any) (int64, error) { return 0, nil }
func (noopTx) Query(_ context.Context, _ string, _ ...any) (tx.Rows, error) {
	return nil, errors.New("noopTx: no query expected")
}

func (m *memoryJournal) Page(_ context.Context, filter api.Filter) ([]api.Entry, int64, error) {
	var out []api.Entry
	for _, e := range m.entries {
		if filter.ActorUserID != "" && e.ActorUserID != filter.ActorUserID {
			continue
		}
		if filter.Action != "" && e.Action != filter.Action {
			continue
		}
		out = append(out, e)
	}
	return out, int64(len(out)), nil
}

func fakeDeps() (api.Deps, *memoryJournal) {
	journal := &memoryJournal{}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	seq := 0
	return api.Deps{
		Journal: journal,
		Now:     func() time.Time { return now },
		NewID: func() (string, error) {
			seq++
			return "entry-" + strconv.Itoa(seq), nil
		},
		Redact: func(in map[string]string) map[string]string {
			out := make(map[string]string, len(in))
			for k, v := range in {
				if strings.Contains(strings.ToLower(k), "token") {
					out[k] = "[REDACTED]"
					continue
				}
				out[k] = v
			}
			return out
		},
	}, journal
}

// Deps / Recorder are contracttest-facing aliases so a root-level test can wire
// the module without naming api/deps.go ports directly (guard G3).
type Deps = api.Deps
type Recorder = api.Recorder

// Run exercises every Recorder method with one positive and one decisive
// negative case.
func Run(t *testing.T, newRecorder func(Deps) (Recorder, error)) {
	t.Helper()
	ctx := context.Background()

	t.Run("append_persists_with_identity_and_timestamp", func(t *testing.T) {
		deps, journal := fakeDeps()
		rec, err := newRecorder(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		err = rec.Append(ctx, api.Entry{
			ActorUserID: "admin-1",
			Action:      "user.suspend",
			TargetType:  "user",
			TargetID:    "user-9",
			Summary:     "suspended for abuse",
			Metadata:    map[string]string{"request_id": "r-1", "session_token": "leak"},
		})
		if err != nil {
			t.Fatalf("append: %v", err)
		}
		if len(journal.entries) != 1 {
			t.Fatalf("journal rows = %d", len(journal.entries))
		}
		got := journal.entries[0]
		if got.ID == "" || got.CreatedAt.IsZero() {
			t.Fatalf("store did not fill identity/timestamp: %+v", got)
		}
		if got.Metadata["session_token"] != "[REDACTED]" {
			t.Fatalf("metadata not redacted: %v", got.Metadata)
		}
	})

	t.Run("append_tx_persists_with_reason_and_correlation_ids", func(t *testing.T) {
		deps, journal := fakeDeps()
		rec, err := newRecorder(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		err = rec.AppendTx(ctx, noopTx{}, api.Entry{
			ActorUserID: "admin-1",
			Action:      "billing.admin_grant",
			TargetType:  "billing_user",
			TargetID:    "user-9",
			Summary:     "admin grant 100 microcredits to user-9",
			Reason:      "manual correction",
			RequestID:   "req-1",
			TraceID:     "trace-1",
		})
		if err != nil {
			t.Fatalf("append tx: %v", err)
		}
		if len(journal.entries) != 1 {
			t.Fatalf("journal rows = %d", len(journal.entries))
		}
		got := journal.entries[0]
		if got.Reason != "manual correction" || got.RequestID != "req-1" || got.TraceID != "trace-1" {
			t.Fatalf("correlation fields lost: %+v", got)
		}
	})

	t.Run("append_fills_correlation_from_requestmeta", func(t *testing.T) {
		deps, journal := fakeDeps()
		rec, err := newRecorder(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		bound := requestmeta.Bind(context.Background(), "req-ctx", "trace-ctx")
		err = rec.Append(bound, api.Entry{ActorUserID: "admin-1", Action: "x", TargetType: "user"})
		if err != nil {
			t.Fatalf("append: %v", err)
		}
		got := journal.entries[0]
		if got.RequestID != "req-ctx" || got.TraceID != "trace-ctx" {
			t.Fatalf("correlation ids = %q / %q, want req-ctx / trace-ctx", got.RequestID, got.TraceID)
		}
	})

	t.Run("append_tx_fills_correlation_from_requestmeta", func(t *testing.T) {
		deps, journal := fakeDeps()
		rec, err := newRecorder(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		bound := requestmeta.Bind(context.Background(), "req-tx", "trace-tx")
		err = rec.AppendTx(bound, noopTx{}, api.Entry{ActorUserID: "admin-1", Action: "x", TargetType: "user"})
		if err != nil {
			t.Fatalf("append tx: %v", err)
		}
		got := journal.entries[0]
		if got.RequestID != "req-tx" || got.TraceID != "trace-tx" {
			t.Fatalf("correlation ids = %q / %q, want req-tx / trace-tx", got.RequestID, got.TraceID)
		}
	})

	t.Run("append_keeps_caller_supplied_correlation", func(t *testing.T) {
		deps, journal := fakeDeps()
		rec, err := newRecorder(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		bound := requestmeta.Bind(context.Background(), "req-ctx", "trace-ctx")
		err = rec.Append(bound, api.Entry{
			ActorUserID: "admin-1", Action: "x", TargetType: "user",
			RequestID: "req-body", TraceID: "trace-body",
		})
		if err != nil {
			t.Fatalf("append: %v", err)
		}
		got := journal.entries[0]
		if got.RequestID != "req-body" || got.TraceID != "trace-body" {
			t.Fatalf("correlation ids = %q / %q, want req-body / trace-body", got.RequestID, got.TraceID)
		}
	})

	t.Run("append_leaves_empty_correlation_without_context", func(t *testing.T) {
		deps, journal := fakeDeps()
		rec, err := newRecorder(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		err = rec.Append(context.Background(), api.Entry{ActorUserID: "admin-1", Action: "x", TargetType: "user"})
		if err != nil {
			t.Fatalf("append: %v", err)
		}
		got := journal.entries[0]
		if got.RequestID != "" || got.TraceID != "" {
			t.Fatalf("correlation ids = %q / %q, want empty", got.RequestID, got.TraceID)
		}
		err = rec.AppendTx(context.Background(), noopTx{}, api.Entry{ActorUserID: "admin-1", Action: "x", TargetType: "user"})
		if err != nil {
			t.Fatalf("append tx: %v", err)
		}
		got = journal.entries[1]
		if got.RequestID != "" || got.TraceID != "" {
			t.Fatalf("correlation ids = %q / %q, want empty", got.RequestID, got.TraceID)
		}
	})

	t.Run("append_tx_requires_a_transaction", func(t *testing.T) {
		deps, _ := fakeDeps()
		rec, err := newRecorder(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		err = rec.AppendTx(ctx, nil, api.Entry{ActorUserID: "a", Action: "x", TargetType: "user"})
		if !errors.Is(err, api.ErrInvalidEntry) {
			t.Fatalf("want ErrInvalidEntry for nil tx, got %v", err)
		}
	})

	t.Run("append_rejects_missing_actor", func(t *testing.T) {
		deps, _ := fakeDeps()
		rec, err := newRecorder(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		err = rec.Append(ctx, api.Entry{Action: "user.suspend", TargetType: "user"})
		if !errors.Is(err, api.ErrInvalidEntry) {
			t.Fatalf("want ErrInvalidEntry, got %v", err)
		}
	})

	t.Run("append_wraps_store_failure", func(t *testing.T) {
		deps, journal := fakeDeps()
		journal.failNext = true
		rec, err := newRecorder(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		err = rec.Append(ctx, api.Entry{ActorUserID: "a", Action: "x", TargetType: "user"})
		if err == nil {
			t.Fatal("store failure swallowed")
		}
		if !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("want ErrStoreUnavailable, got %v", err)
		}
	})

	t.Run("query_defaults_limit_and_filters", func(t *testing.T) {
		deps, _ := fakeDeps()
		rec, err := newRecorder(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		for _, actor := range []string{"a1", "a1", "a2"} {
			if err := rec.Append(ctx, api.Entry{ActorUserID: actor, Action: "x", TargetType: "user"}); err != nil {
				t.Fatalf("append: %v", err)
			}
		}
		entries, total, err := rec.Query(ctx, api.Filter{ActorUserID: "a1"})
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		if total != 2 || len(entries) != 2 {
			t.Fatalf("filter ignored: total=%d len=%d", total, len(entries))
		}
	})

	t.Run("query_rejects_limit_above_max", func(t *testing.T) {
		deps, _ := fakeDeps()
		rec, err := newRecorder(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		_, _, err = rec.Query(ctx, api.Filter{Limit: api.MaxPageLimit + 1})
		if !errors.Is(err, api.ErrLimitOutOfRange) {
			t.Fatalf("want ErrLimitOutOfRange, got %v", err)
		}
	})

	t.Run("contract_is_append_only", func(t *testing.T) {
		iface := reflect.TypeOf((*api.Recorder)(nil)).Elem()
		var names []string
		for i := 0; i < iface.NumMethod(); i++ {
			names = append(names, iface.Method(i).Name)
		}
		for _, forbidden := range []string{"Update", "Delete", "Remove", "Patch"} {
			for _, name := range names {
				if strings.EqualFold(name, forbidden) {
					t.Fatalf("Recorder exposes %s: the ledger must stay append-only", name)
				}
			}
		}
		if len(names) != 3 {
			t.Fatalf("Recorder methods = %v, want exactly Append, AppendTx and Query", names)
		}
	})
}
