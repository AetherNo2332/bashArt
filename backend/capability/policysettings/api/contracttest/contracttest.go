// Package contracttest runs the policysettings contract against any
// implementation. It depends only on api/ plus an in-memory double and a tiny
// audit stub, so it is the consumer-side proof that the contract is
// implementable, that a write is visible to the next read, that revision CAS is
// enforced and that every accepted write reaches the audit recorder.
package contracttest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/policysettings/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// Deps is the port bundle the constructor under test receives.
//
// It is an alias because guard G3 lets api/deps.go ports be named only by
// assembly/, the package's own module.go and api/**: a caller that lives in the
// domain root (the capability's own contract test) names contracttest.Deps
// instead of api.Deps.
type Deps = api.Deps

// AuditStub is a zero-IO audit recorder: it proves the capability calls the
// governance hook without pulling the real audit capability into this package.
type AuditStub struct {
	mu       sync.Mutex
	entries  []auditmodel.Entry
	FailNext error
}

// AppendTx implements the audit sink: only a real open transaction is accepted,
// so a hook that forgot to pass its transaction is caught.
func (a *AuditStub) AppendTx(ctx context.Context, txn tx.Tx, entry auditmodel.Entry) error {
	_ = ctx
	if txn == nil {
		return errors.New("contracttest: AppendTx requires an open transaction")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.FailNext != nil {
		err := a.FailNext
		a.FailNext = nil
		return err
	}
	a.entries = append(a.entries, entry)
	return nil
}

// Entries returns a copy of the recorded entries.
func (a *AuditStub) Entries() []auditmodel.Entry {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]auditmodel.Entry, len(a.entries))
	copy(out, a.entries)
	return out
}

// memoryTx is the transaction token the in-memory double hands to the audit
// callback. Values are applied under one mutex; the token only proves the
// callback receives a non-nil transaction view.
type memoryTx struct{}

func (memoryTx) Exec(_ context.Context, _ string, _ ...any) (int64, error) { return 0, nil }
func (memoryTx) Query(_ context.Context, _ string, _ ...any) (tx.Rows, error) {
	return nil, errors.New("memoryTx: no query expected")
}

// Memory is a zero-IO double for the api.Values port. It mirrors the SQL
// adapter's revision semantics and rolls back its tentative write when the
// audit callback fails, so the contract suite exercises the same behaviour any
// real store must provide.
type Memory struct {
	mu           sync.Mutex
	rows         map[string]api.Setting
	Audit        *AuditStub
	Now          func() time.Time
	FailSet      error
	FailGet      error
	FailSnapshot error
	FailSeed     error
}

// NewMemory builds an empty double.
func NewMemory() *Memory {
	return &Memory{rows: map[string]api.Setting{}, Audit: &AuditStub{}}
}

// Deps returns the port bundle with the audit recorder wired in.
func (m *Memory) Deps() api.Deps {
	now := m.Now
	if now == nil {
		fixed := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
		now = func() time.Time { return fixed }
	}
	audit := m.Audit
	if audit == nil {
		audit = &AuditStub{}
		m.Audit = audit
	}
	return api.Deps{Values: m, Now: now, Audit: audit}
}

// Get implements api.Values.
func (m *Memory) Get(_ context.Context, key string) (api.Setting, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailGet != nil {
		return api.Setting{}, false, m.FailGet
	}
	setting, ok := m.rows[key]
	return setting, ok, nil
}

// Set implements api.Values with revision CAS and an in-memory rollback if the
// audit callback fails.
func (m *Memory) Set(_ context.Context, setting api.Setting, expectedRevision int64, then func(tx.Tx) error) (api.Setting, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailSet != nil {
		return api.Setting{}, m.FailSet
	}
	if expectedRevision < 0 {
		return api.Setting{}, api.ErrInvalidValue
	}
	previous, existed := m.rows[setting.Key]
	switch {
	case expectedRevision == 0:
		if existed {
			return api.Setting{}, api.ErrRevisionConflict
		}
		setting.Revision = 1
	default:
		if !existed || previous.Revision != expectedRevision {
			return api.Setting{}, api.ErrRevisionConflict
		}
		setting.Revision = expectedRevision + 1
		setting.CreatedAt = previous.CreatedAt
	}
	// Tentative write: rolled back below when the audit callback fails.
	m.rows[setting.Key] = setting
	if then != nil {
		if err := then(memoryTx{}); err != nil {
			if existed {
				m.rows[setting.Key] = previous
			} else {
				delete(m.rows, setting.Key)
			}
			return api.Setting{}, err
		}
	}
	return setting, nil
}

// Delete implements api.RowRemover: the missing row reports ErrMissingKey, and
// a failed audit callback restores the tentative deletion.
func (m *Memory) Delete(_ context.Context, key string, then func(tx.Tx) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	previous, existed := m.rows[key]
	if !existed {
		return api.ErrMissingKey
	}
	delete(m.rows, key)
	if then != nil {
		if err := then(memoryTx{}); err != nil {
			m.rows[key] = previous
			return err
		}
	}
	return nil
}

// Seed implements api.Values: insert only when absent.
func (m *Memory) Seed(_ context.Context, setting api.Setting) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailSeed != nil {
		return false, m.FailSeed
	}
	if _, ok := m.rows[setting.Key]; ok {
		return false, nil
	}
	setting.Revision = 1
	m.rows[setting.Key] = setting
	return true, nil
}

// Snapshot implements api.Values.
func (m *Memory) Snapshot(_ context.Context, keys []string) (map[string]api.Setting, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailSnapshot != nil {
		return nil, m.FailSnapshot
	}
	out := make(map[string]api.Setting, len(keys))
	for _, key := range keys {
		if setting, ok := m.rows[key]; ok {
			out[key] = setting
		}
	}
	return out, nil
}

// Row returns one stored row as the double holds it.
func (m *Memory) Row(key string) (api.Setting, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	setting, ok := m.rows[key]
	return setting, ok
}

// Len reports how many rows are stored.
func (m *Memory) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.rows)
}

// Plant writes a row verbatim, bypassing every rule the implementation applies.
// It exists so a test can prove that a corrupt or legacy row fails closed on the
// read side instead of turning into a zero value.
func (m *Memory) Plant(key string, raw json.RawMessage) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[key] = api.Setting{
		Key:       key,
		Value:     raw,
		UpdatedBy: "seeded",
		CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Revision:  1,
	}
}

// Run exercises the api.Store contract against a Module built over Memory.
func Run(t *testing.T, newStore func(api.Deps) (api.Store, error)) {
	t.Helper()
	ctx := context.Background()

	t.Run("set_then_get_round_trips_revision_and_audits_once", func(t *testing.T) {
		memory, store := newStoreWith(t, newStore)
		setting, err := store.Set(ctx, "admin-1", api.KeyAutoRefundEnabled, json.RawMessage(`true`), 0)
		if err != nil {
			t.Fatalf("set: %v", err)
		}
		if setting.Revision != 1 || setting.Key != api.KeyAutoRefundEnabled {
			t.Fatalf("returned setting = %+v", setting)
		}
		got, ok, err := store.Get(ctx, api.KeyAutoRefundEnabled)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if !ok {
			t.Fatalf("%s not found after set", api.KeyAutoRefundEnabled)
		}
		if string(got.Value) != `true` {
			t.Fatalf("value = %q, want true", string(got.Value))
		}
		if got.UpdatedBy != "admin-1" {
			t.Fatalf("updated_by = %q", got.UpdatedBy)
		}
		if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
			t.Fatalf("timestamps not filled: %+v", got)
		}
		if got.Revision != 1 {
			t.Fatalf("revision = %d, want 1", got.Revision)
		}
		entries := memory.Audit.Entries()
		if len(entries) != 1 {
			t.Fatalf("audit entries = %d, want exactly 1", len(entries))
		}
		audit := entries[0]
		if audit.Action != "policysettings.set" || audit.ActorUserID != "admin-1" ||
			audit.TargetType != "system_setting" || audit.TargetID != api.KeyAutoRefundEnabled {
			t.Fatalf("audit entry = %+v", audit)
		}
		if audit.Metadata["key"] != api.KeyAutoRefundEnabled || audit.Metadata["revision"] != "1" {
			t.Fatalf("audit metadata = %v", audit.Metadata)
		}
		if string(audit.Metadata["value"]) != "" {
			t.Fatalf("audit metadata leaked the raw setting value: %v", audit.Metadata)
		}
	})

	t.Run("set_revision_increments_and_requires_the_current_revision", func(t *testing.T) {
		memory, store := newStoreWith(t, newStore)
		if _, err := store.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), 0); err != nil {
			t.Fatalf("create: %v", err)
		}
		// Create-only on an existing row is a conflict, never an overwrite.
		if _, err := store.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`false`), 0); !errors.Is(err, api.ErrRevisionConflict) {
			t.Fatalf("create on existing row: want ErrRevisionConflict, got %v", err)
		}
		// A stale positive revision is a conflict too.
		if _, err := store.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`false`), 2); !errors.Is(err, api.ErrRevisionConflict) {
			t.Fatalf("stale revision: want ErrRevisionConflict, got %v", err)
		}
		updated, err := store.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`false`), 1)
		if err != nil {
			t.Fatalf("update at current revision: %v", err)
		}
		if updated.Revision != 2 {
			t.Fatalf("revision = %d, want 2", updated.Revision)
		}
		got, ok, err := store.Get(ctx, api.KeyAllowUserS3)
		if err != nil || !ok {
			t.Fatalf("get: ok=%v err=%v", ok, err)
		}
		if string(got.Value) != `false` || got.Revision != 2 {
			t.Fatalf("stored row = %+v", got)
		}
		// Three accepted writes + the two rejected ones: only accepted writes audited.
		if entries := memory.Audit.Entries(); len(entries) != 2 {
			t.Fatalf("audit entries = %d, want 2 (one per accepted write)", len(entries))
		}
	})

	t.Run("set_rejects_unknown_key_before_storing", func(t *testing.T) {
		memory, store := newStoreWith(t, newStore)
		_, err := store.Set(ctx, "admin-1", "no_such_switch", json.RawMessage(`true`), 0)
		if !errors.Is(err, api.ErrUnknownKey) {
			t.Fatalf("want ErrUnknownKey, got %v", err)
		}
		if memory.Len() != 0 {
			t.Fatalf("rejected write stored %d rows", memory.Len())
		}
		if len(memory.Audit.Entries()) != 0 {
			t.Fatalf("rejected write reached the audit recorder")
		}
	})

	t.Run("set_rejects_wrong_type_before_storing", func(t *testing.T) {
		memory, store := newStoreWith(t, newStore)
		for _, raw := range []string{`"yes"`, `1`, `null`, `[]`, `{}`} {
			if _, err := store.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(raw), 0); !errors.Is(err, api.ErrInvalidValue) {
				t.Fatalf("bool key accepted %q: %v", raw, err)
			}
		}
		if _, err := store.Set(ctx, "admin-1", api.KeyEmailDomainWhitelist, json.RawMessage(`"a.example"`), 0); !errors.Is(err, api.ErrInvalidValue) {
			t.Fatalf("strings key accepted a bare string: %v", err)
		}
		if _, err := store.Set(ctx, "admin-1", api.KeyEmailDomainWhitelist, json.RawMessage(`["ok", "  "]`), 0); !errors.Is(err, api.ErrInvalidValue) {
			t.Fatalf("strings key accepted a blank element: %v", err)
		}
		if memory.Len() != 0 {
			t.Fatalf("rejected writes stored %d rows", memory.Len())
		}
	})

	t.Run("set_rejects_invalid_json_before_storing", func(t *testing.T) {
		memory, store := newStoreWith(t, newStore)
		for _, raw := range []string{``, `   `, `null`, `{`, `{"a":}`} {
			_, err := store.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(raw), 0)
			if !errors.Is(err, api.ErrInvalidValue) {
				t.Fatalf("value %q: want ErrInvalidValue, got %v", raw, err)
			}
		}
		if memory.Len() != 0 {
			t.Fatalf("rejected writes stored %d rows", memory.Len())
		}
	})

	t.Run("set_rejects_missing_actor", func(t *testing.T) {
		memory, store := newStoreWith(t, newStore)
		_, err := store.Set(ctx, "  ", api.KeyAllowUserS3, json.RawMessage(`false`), 0)
		if !errors.Is(err, api.ErrInvalidActor) {
			t.Fatalf("want ErrInvalidActor, got %v", err)
		}
		if memory.Len() != 0 {
			t.Fatalf("rejected write stored %d rows", memory.Len())
		}
	})

	t.Run("set_rejects_negative_expected_revision", func(t *testing.T) {
		memory, store := newStoreWith(t, newStore)
		if _, err := store.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`false`), -1); !errors.Is(err, api.ErrInvalidValue) {
			t.Fatalf("want ErrInvalidValue, got %v", err)
		}
		if memory.Len() != 0 || len(memory.Audit.Entries()) != 0 {
			t.Fatalf("negative revision wrote a row or an audit entry")
		}
	})

	t.Run("set_audit_failure_rolls_back_the_value_write", func(t *testing.T) {
		memory, store := newStoreWith(t, newStore)
		memory.Audit.FailNext = errors.New("audit store down")
		if _, err := store.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), 0); err == nil {
			t.Fatal("audit failure swallowed")
		}
		if memory.Len() != 0 {
			t.Fatalf("audit failure left %d rows behind", memory.Len())
		}
	})

	t.Run("get_reports_absent_key_as_absence", func(t *testing.T) {
		_, store := newStoreWith(t, newStore)
		setting, ok, err := store.Get(ctx, api.KeySMSEmailRegistration)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if ok {
			t.Fatalf("absent key reported present: %+v", setting)
		}
		if len(setting.Value) != 0 || setting.Key != "" {
			t.Fatalf("absent key returned a value: %+v", setting)
		}
	})

	t.Run("snapshot_returns_only_keys_with_a_row", func(t *testing.T) {
		memory, store := newStoreWith(t, newStore)
		memory.Plant(api.KeyAutoRefundEnabled, json.RawMessage(`true`))
		memory.Plant(api.KeyEmailDomainWhitelist, json.RawMessage(`["a.example"]`))
		snap, err := store.Snapshot(ctx, []string{
			api.KeyAutoRefundEnabled,
			api.KeyEmailDomainWhitelist,
			api.KeyAllowUserS3,
		})
		if err != nil {
			t.Fatalf("snapshot: %v", err)
		}
		if len(snap.Values) != 2 {
			t.Fatalf("values = %v, want exactly the two configured keys", snap.Values)
		}
		if string(snap.Values[api.KeyAutoRefundEnabled]) != `true` {
			t.Fatalf("value = %q", string(snap.Values[api.KeyAutoRefundEnabled]))
		}
		if _, ok := snap.Values[api.KeyAllowUserS3]; ok {
			t.Fatalf("absent key present in snapshot: %v", snap.Values)
		}
	})

	t.Run("snapshot_rejects_too_many_keys", func(t *testing.T) {
		_, store := newStoreWith(t, newStore)
		keys := make([]string, api.MaxSnapshotKeys+1)
		for i := range keys {
			keys[i] = fmt.Sprintf("key_%03d", i)
		}
		if _, err := store.Snapshot(ctx, keys); !errors.Is(err, api.ErrInvalidKey) {
			t.Fatalf("want ErrInvalidKey, got %v", err)
		}
	})

	t.Run("snapshot_of_nothing_is_empty_not_an_error", func(t *testing.T) {
		_, store := newStoreWith(t, newStore)
		snap, err := store.Snapshot(ctx, nil)
		if err != nil {
			t.Fatalf("snapshot: %v", err)
		}
		if len(snap.Values) != 0 {
			t.Fatalf("values = %v", snap.Values)
		}
	})

	t.Run("store_failure_is_classified", func(t *testing.T) {
		memory, store := newStoreWith(t, newStore)
		memory.FailGet = errors.New("connection reset")
		if _, _, err := store.Get(ctx, api.KeyAutoRefundEnabled); !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("want ErrStoreUnavailable, got %v", err)
		}
		memory.FailGet = nil
		memory.FailSet = errors.New("disk gone")
		if _, err := store.Set(ctx, "admin-1", api.KeyAutoRefundEnabled, json.RawMessage(`true`), 0); !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("want ErrStoreUnavailable, got %v", err)
		}
	})

	t.Run("contract_is_three_verbs_wide", func(t *testing.T) {
		iface := reflect.TypeOf((*api.Store)(nil)).Elem()
		var names []string
		for i := 0; i < iface.NumMethod(); i++ {
			names = append(names, iface.Method(i).Name)
		}
		sort.Strings(names)
		want := []string{"Get", "Set", "Snapshot"}
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("api.Store methods = %v, want %v", names, want)
		}
		for _, forbidden := range []string{"Delete", "Update", "Remove", "Patch", "Reload", "Load"} {
			for _, name := range names {
				if name == forbidden {
					t.Fatalf("api.Store exposes %s: dynamic switches are overwritten, never removed", name)
				}
			}
		}
	})
}

// newStoreWith builds a store plus the double behind it.
func newStoreWith(t *testing.T, newStore func(api.Deps) (api.Store, error)) (*Memory, api.Store) {
	t.Helper()
	memory := NewMemory()
	store, err := newStore(memory.Deps())
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return memory, store
}
