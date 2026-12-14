// Package contracttest runs the policysettings contract against any
// implementation. It depends only on api/ plus an in-memory double, so it is the
// consumer-side proof that the contract is implementable, that a write is visible
// to the next read, and that every rejection happens before anything is stored.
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
)

// Deps is the port bundle the constructor under test receives.
//
// It is an alias because guard G3 lets api/deps.go ports be named only by
// assembly/, the package's own module.go and api/**: a caller that lives in the
// domain root (the capability's own contract test) names contracttest.Deps
// instead of api.Deps.
type Deps = api.Deps

// Memory is a zero-IO double for both ports of the capability (api.Values and
// api.Version). It is exported for the same reason as Deps: the domain-root
// tests need a shared table without naming a deps.go port.
type Memory struct {
	mu       sync.Mutex
	rows     map[string]api.Setting
	versions []string

	// Now is the injected clock used by Deps (nil means a fixed instant).
	Now func() time.Time
	// Validate is the optional validator passed to Deps.
	Validate func(key string, raw json.RawMessage) error

	// FailSet, FailGet, FailSnapshot and FailPublish inject a transport failure.
	FailSet      error
	FailGet      error
	FailSnapshot error
	FailPublish  error
}

// NewMemory builds an empty double.
func NewMemory() *Memory {
	return &Memory{rows: map[string]api.Setting{}}
}

// Deps returns the port bundle with the broadcast port wired in.
func (m *Memory) Deps() api.Deps { return m.deps(true) }

// Degraded returns the port bundle of a topology without a broadcast port, which
// must still store and read values.
func (m *Memory) Degraded() api.Deps { return m.deps(false) }

func (m *Memory) deps(withVersion bool) api.Deps {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.Now
	if now == nil {
		fixed := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
		now = func() time.Time { return fixed }
	}
	deps := api.Deps{Values: m, Now: now, Validate: m.Validate}
	if withVersion {
		deps.Version = m
	}
	return deps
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

// Set implements api.Values.
func (m *Memory) Set(_ context.Context, setting api.Setting) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailSet != nil {
		return m.FailSet
	}
	// Mirror the upsert: created_at is written on insert only.
	if existing, ok := m.rows[setting.Key]; ok {
		setting.CreatedAt = existing.CreatedAt
	}
	m.rows[setting.Key] = setting
	return nil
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

// Publish implements api.Version.
func (m *Memory) Publish(_ context.Context, versionKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailPublish != nil {
		return m.FailPublish
	}
	m.versions = append(m.versions, versionKey)
	return nil
}

// Publishes reports how many version bumps were broadcast.
func (m *Memory) Publishes() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.versions)
}

// VersionKeys returns the broadcast keys in publish order.
func (m *Memory) VersionKeys() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.versions))
	copy(out, m.versions)
	return out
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

// Seed plants a row verbatim, bypassing every rule the implementation applies.
// It exists so a test can prove that a corrupt or legacy row fails closed on the
// read side instead of turning into a zero value.
func (m *Memory) Seed(key string, raw json.RawMessage) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[key] = api.Setting{
		Key:       key,
		Value:     raw,
		UpdatedBy: "seeded",
		CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
}

// Run exercises every api.Store method with one positive and one decisive
// negative case.
func Run(t *testing.T, newStore func(api.Deps) (api.Store, error)) {
	t.Helper()

	t.Run("set_then_get_round_trips_and_broadcasts_once", func(t *testing.T) {
		memory, store := newStoreWith(t, newStore, true)
		if err := store.Set(context.Background(), "admin-1", api.KeyAutoRefundEnabled, json.RawMessage(`true`)); err != nil {
			t.Fatalf("set: %v", err)
		}
		setting, ok, err := store.Get(context.Background(), api.KeyAutoRefundEnabled)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if !ok {
			t.Fatalf("%s not found after set", api.KeyAutoRefundEnabled)
		}
		if string(setting.Value) != `true` {
			t.Fatalf("value = %q, want true", string(setting.Value))
		}
		if setting.UpdatedBy != "admin-1" {
			t.Fatalf("updated_by = %q", setting.UpdatedBy)
		}
		if setting.CreatedAt.IsZero() || setting.UpdatedAt.IsZero() {
			t.Fatalf("timestamps not filled: %+v", setting)
		}
		if memory.Publishes() != 1 {
			t.Fatalf("publishes = %d, want exactly 1", memory.Publishes())
		}
		if keys := memory.VersionKeys(); len(keys) != 1 || keys[0] != api.VersionKey {
			t.Fatalf("published keys = %v, want [%s]", keys, api.VersionKey)
		}
	})

	t.Run("set_rejects_unknown_key_before_storing", func(t *testing.T) {
		memory, store := newStoreWith(t, newStore, true)
		err := store.Set(context.Background(), "admin-1", "no_such_switch", json.RawMessage(`true`))
		if !errors.Is(err, api.ErrUnknownKey) {
			t.Fatalf("want ErrUnknownKey, got %v", err)
		}
		if memory.Len() != 0 {
			t.Fatalf("rejected write stored %d rows", memory.Len())
		}
		if memory.Publishes() != 0 {
			t.Fatalf("rejected write broadcast %d versions", memory.Publishes())
		}
	})

	t.Run("set_rejects_invalid_json_before_storing", func(t *testing.T) {
		memory, store := newStoreWith(t, newStore, true)
		for _, raw := range []string{``, `   `, `null`, `{`, `{"a":}`} {
			err := store.Set(context.Background(), "admin-1", api.KeyAllowUserS3, json.RawMessage(raw))
			if !errors.Is(err, api.ErrInvalidValue) {
				t.Fatalf("value %q: want ErrInvalidValue, got %v", raw, err)
			}
		}
		if memory.Len() != 0 {
			t.Fatalf("rejected writes stored %d rows", memory.Len())
		}
		if memory.Publishes() != 0 {
			t.Fatalf("rejected writes broadcast %d versions", memory.Publishes())
		}
	})

	t.Run("set_rejects_missing_actor", func(t *testing.T) {
		memory, store := newStoreWith(t, newStore, true)
		err := store.Set(context.Background(), "  ", api.KeyAllowUserS3, json.RawMessage(`false`))
		if !errors.Is(err, api.ErrInvalidActor) {
			t.Fatalf("want ErrInvalidActor, got %v", err)
		}
		if memory.Len() != 0 {
			t.Fatalf("rejected write stored %d rows", memory.Len())
		}
	})

	t.Run("set_without_broadcast_port_still_stores", func(t *testing.T) {
		memory, store := newStoreWith(t, newStore, false)
		if err := store.Set(context.Background(), "admin-1", api.KeyAllowUserS3, json.RawMessage(`false`)); err != nil {
			t.Fatalf("set without version port: %v", err)
		}
		if _, ok, err := store.Get(context.Background(), api.KeyAllowUserS3); err != nil || !ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		if memory.Publishes() != 0 {
			t.Fatalf("nil version port broadcast %d versions", memory.Publishes())
		}
	})

	t.Run("get_reports_absent_key_as_absence", func(t *testing.T) {
		_, store := newStoreWith(t, newStore, true)
		setting, ok, err := store.Get(context.Background(), api.KeySMSEmailRegistration)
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
		memory, store := newStoreWith(t, newStore, true)
		memory.Seed(api.KeyAutoRefundEnabled, json.RawMessage(`true`))
		memory.Seed(api.KeyEmailDomainWhitelist, json.RawMessage(`["a.example"]`))
		snap, err := store.Snapshot(context.Background(), []string{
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
		_, store := newStoreWith(t, newStore, true)
		keys := make([]string, api.MaxSnapshotKeys+1)
		for i := range keys {
			keys[i] = fmt.Sprintf("key_%03d", i)
		}
		if _, err := store.Snapshot(context.Background(), keys); !errors.Is(err, api.ErrInvalidKey) {
			t.Fatalf("want ErrInvalidKey, got %v", err)
		}
	})

	t.Run("snapshot_of_nothing_is_empty_not_an_error", func(t *testing.T) {
		_, store := newStoreWith(t, newStore, true)
		snap, err := store.Snapshot(context.Background(), nil)
		if err != nil {
			t.Fatalf("snapshot: %v", err)
		}
		if len(snap.Values) != 0 {
			t.Fatalf("values = %v", snap.Values)
		}
	})

	t.Run("store_failure_is_classified", func(t *testing.T) {
		memory, store := newStoreWith(t, newStore, true)
		memory.FailGet = errors.New("connection reset")
		if _, _, err := store.Get(context.Background(), api.KeyAutoRefundEnabled); !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("want ErrStoreUnavailable, got %v", err)
		}
		memory.FailGet = nil
		memory.FailSet = errors.New("disk gone")
		if err := store.Set(context.Background(), "admin-1", api.KeyAutoRefundEnabled, json.RawMessage(`true`)); !errors.Is(err, api.ErrStoreUnavailable) {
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
func newStoreWith(t *testing.T, newStore func(api.Deps) (api.Store, error), withVersion bool) (*Memory, api.Store) {
	t.Helper()
	memory := NewMemory()
	deps := memory.Deps()
	if !withVersion {
		deps = memory.Degraded()
	}
	store, err := newStore(deps)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return memory, store
}
