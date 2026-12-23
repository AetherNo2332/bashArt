package storagequota

import (
	"testing"

	"bashart/backend/capability/storagequota/api/contracttest"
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
