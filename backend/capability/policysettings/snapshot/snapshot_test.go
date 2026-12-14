package snapshot

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"bashart/backend/capability/policysettings/api"
)

// newSnapshot is the fake-Deps constructor: no DB, no HTTP, no filesystem.
func newSnapshot(t *testing.T, raw map[string]json.RawMessage) *Snapshot {
	t.Helper()
	snap, err := New(Deps{Raw: raw})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return snap
}

func TestNew_RejectsUnusableRows(t *testing.T) {
	if _, err := New(Deps{Raw: map[string]json.RawMessage{"": json.RawMessage(`true`)}}); !errors.Is(err, api.ErrInvalidKey) {
		t.Fatalf("empty key accepted: %v", err)
	}
	if _, err := New(Deps{Raw: map[string]json.RawMessage{"flag": nil}}); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("nil value accepted: %v", err)
	}
	if _, err := New(Deps{}); err != nil {
		t.Fatalf("nil map must be a valid empty snapshot: %v", err)
	}
}

func TestSnapshot_TypedReads(t *testing.T) {
	snap := newSnapshot(t, map[string]json.RawMessage{
		api.KeyAutoRefundEnabled:    json.RawMessage(`true`),
		api.KeyEmailDomainWhitelist: json.RawMessage(`["a.example","b.example"]`),
		"upload_limit":              json.RawMessage(`1024`),
	})

	enabled, err := snap.Bool(api.KeyAutoRefundEnabled)
	if err != nil || !enabled {
		t.Fatalf("bool = %v, %v", enabled, err)
	}
	domains, err := snap.Strings(api.KeyEmailDomainWhitelist)
	if err != nil || len(domains) != 2 || domains[0] != "a.example" {
		t.Fatalf("strings = %v, %v", domains, err)
	}
	limit, err := snap.Int64("upload_limit")
	if err != nil || limit != 1024 {
		t.Fatalf("int64 = %d, %v", limit, err)
	}
}

func TestSnapshot_MissingKeyFailsClosed(t *testing.T) {
	snap := newSnapshot(t, nil)

	if got, err := snap.Bool(api.KeyAutoRefundEnabled); !errors.Is(err, api.ErrMissingKey) || got {
		t.Fatalf("bool = %v, %v: want ErrMissingKey and no zero value", got, err)
	}
	if got, err := snap.Int64("upload_limit"); !errors.Is(err, api.ErrMissingKey) || got != 0 {
		t.Fatalf("int64 = %d, %v", got, err)
	}
	if got, err := snap.Strings(api.KeyEmailDomainWhitelist); !errors.Is(err, api.ErrMissingKey) || got != nil {
		t.Fatalf("strings = %v, %v", got, err)
	}
}

func TestSnapshot_InvalidValueFailsClosed(t *testing.T) {
	snap := newSnapshot(t, map[string]json.RawMessage{
		api.KeyAutoRefundEnabled:    json.RawMessage(`"yes"`),
		api.KeyEmailDomainWhitelist: json.RawMessage(`"a.example"`),
		"upload_limit":              json.RawMessage(`1.5`),
	})

	if got, err := snap.Bool(api.KeyAutoRefundEnabled); !errors.Is(err, api.ErrInvalidValue) || got {
		t.Fatalf("bool = %v, %v: want ErrInvalidValue and no zero value", got, err)
	}
	if got, err := snap.Int64("upload_limit"); !errors.Is(err, api.ErrInvalidValue) || got != 0 {
		t.Fatalf("int64 = %d, %v", got, err)
	}
	if got, err := snap.Strings(api.KeyEmailDomainWhitelist); !errors.Is(err, api.ErrInvalidValue) || got != nil {
		t.Fatalf("strings = %v, %v", got, err)
	}
}

func TestSnapshot_IsSafeForConcurrentReaders(t *testing.T) {
	snap := newSnapshot(t, map[string]json.RawMessage{
		api.KeyAutoRefundEnabled: json.RawMessage(`true`),
	})
	const readers = 32
	var wg sync.WaitGroup
	wg.Add(readers)
	for i := 0; i < readers; i++ {
		go func() {
			defer wg.Done()
			if enabled, err := snap.Bool(api.KeyAutoRefundEnabled); err != nil || !enabled {
				t.Errorf("bool = %v, %v", enabled, err)
			}
		}()
	}
	wg.Wait()
}
