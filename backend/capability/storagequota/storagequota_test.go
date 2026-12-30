package storagequota

import (
	"testing"
	"time"

	"bashart/backend/capability/storagequota/api"
	"bashart/backend/capability/storagequota/api/contracttest"
	"bashart/backend/capability/storagequota/policy"
)

// TestStorageQuotaContract runs the api/contracttest suite against the wired
// module. Run is generic so this file never has to name api.Deps: ports
// declared in api/deps.go may only be referenced by assembly/, module.go and
// api/** (guard G3).
func TestStorageQuotaContract(t *testing.T) {
	contracttest.Run(t, func(deps contracttest.Deps) (contracttest.Contract, error) {
		return New(deps)
	})
}

func TestNew_ValidatesRequiredPorts(t *testing.T) {
	if _, err := New(contracttest.Deps{}); err == nil {
		t.Fatal("empty deps accepted")
	}
	fixture := contracttest.NewMemoryStore()
	if _, err := New(contracttest.Deps{Store: fixture}); err == nil {
		t.Fatal("nil Now clock accepted")
	}
}

// TestGracePeriodConstantsSingleSource pins the 7-day grace window to one
// source: the fixed fallback duration and the default-policy day count must
// agree, and neither may drift.
func TestGracePeriodConstantsSingleSource(t *testing.T) {
	if api.DefaultGracePeriodDays != 7 {
		t.Fatalf("DefaultGracePeriodDays = %d, want 7", api.DefaultGracePeriodDays)
	}
	if api.StorageOverLimitGracePeriod != 7*24*time.Hour {
		t.Fatalf("StorageOverLimitGracePeriod = %s, want %s", api.StorageOverLimitGracePeriod, 7*24*time.Hour)
	}
	if got := time.Duration(policy.DefaultPolicy().GracePeriodDays) * 24 * time.Hour; got != api.StorageOverLimitGracePeriod {
		t.Fatalf("default policy grace = %s, want %s", got, api.StorageOverLimitGracePeriod)
	}
}
