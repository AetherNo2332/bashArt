package observability

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"bashart/backend/capability/observability/api"
	"bashart/backend/capability/observability/api/contracttest"
)

// TestModule_BuildsFromTheContractDependencyStatement runs the api/contracttest
// suite against the wired module. Run is generic so this file never names
// api.Deps: ports declared in api/deps.go may only be referenced by assembly/,
// module.go and api/** (guard G3), and a root-level test is none of those.
func TestModule_BuildsFromTheContractDependencyStatement(t *testing.T) {
	contracttest.Run(t, New)
}

func TestModule_ReadsEveryAxisThroughTheInjectedPorts(t *testing.T) {
	deps, ports := contracttest.NewDeps()
	module, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	snapshot, err := module.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if snapshot.Database.MaxOpenConnections != 20 || snapshot.Redis.HitRatePercent != 75 {
		t.Fatalf("snapshot = %+v, want both axes from the ports", snapshot)
	}
	if snapshot.Redis.Pool.TotalConns != 6 || snapshot.Redis.Pool.Hits != 120 {
		t.Fatalf("redis.pool = %+v, want the pool port counters", snapshot.Redis.Pool)
	}
	if snapshot.Process.Goroutines < 1 {
		t.Fatalf("goroutines = %d, want the runtime axis of this process", snapshot.Process.Goroutines)
	}
	if ports.DatabaseErr != nil {
		t.Fatal("unexpected database failure")
	}
}

func TestModule_RefusesToSnapshotAnUnwiredProcess(t *testing.T) {
	deps, _ := contracttest.NewDeps()
	deps.Database = nil
	module, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := module.Snapshot(context.Background()); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("err = %v, want api.ErrUnavailable", err)
	}
	if process := module.ProcessSnapshot(); process.Process.Goroutines < 1 {
		t.Fatalf("the process axis must stay readable, goroutines = %d", process.Process.Goroutines)
	}
}

// TestModule_ReadOnlyBoundary fixes the B7 read-only boundary at the module
// level: the capability exposes only the two read methods, and no method name
// carries a write, mutation, clear or refresh axis. The HTTP surface keeps its
// own GET-only guard.
func TestModule_ReadOnlyBoundary(t *testing.T) {
	typ := reflect.TypeOf(Module{})
	want := map[string]bool{"ProcessSnapshot": true, "Snapshot": true}
	writeMarkers := []string{"Create", "Update", "Delete", "Set", "Reset", "Clear", "Refresh", "Submit", "Save", "Post", "Write", "Flush"}
	for i := 0; i < typ.NumMethod(); i++ {
		name := typ.Method(i).Name
		if !want[name] {
			t.Fatalf("module exposes unexpected method %q; only read methods are allowed", name)
		}
		for _, marker := range writeMarkers {
			if strings.Contains(name, marker) {
				t.Fatalf("method %q carries a write-axis marker %q", name, marker)
			}
		}
	}
}
