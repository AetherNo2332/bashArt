package shortplay

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/task"
)

type fakeResultApplier struct {
	calls int
	lease task.ExecutionLease
	err   error
}

func (f *fakeResultApplier) ApplyTaskResult(_ context.Context, lease task.ExecutionLease) error {
	f.calls++
	f.lease = lease
	return f.err
}

func validLease() task.ExecutionLease {
	return task.ExecutionLease{
		TaskID:       "task-1",
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-a"},
		WorkerID:     "worker-1",
		Target:       identity.ResourceRef{Kind: KindShortplay, ID: "shortplay-a"},
		GrantID:      "grant-1",
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
		Epoch:        1,
		ExpiresAt:    time.Now().Add(time.Hour),
	}
}

func TestNewMaterializerRequiresApplier(t *testing.T) {
	if _, err := NewMaterializer(nil); !errors.Is(err, ErrResultApplierMissing) {
		t.Fatalf("want ErrResultApplierMissing, got %v", err)
	}
}

func TestLeaseMaterializerDelegatesValidLease(t *testing.T) {
	applier := &fakeResultApplier{}
	materializer, err := NewMaterializer(applier)
	if err != nil {
		t.Fatalf("materializer: %v", err)
	}
	lease := validLease()
	if err := materializer.MaterializeLeased(context.Background(), lease); err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if applier.calls != 1 || applier.lease.TaskID != lease.TaskID {
		t.Fatalf("applier calls=%d lease=%+v", applier.calls, applier.lease)
	}
}

func TestLeaseMaterializerFailsClosed(t *testing.T) {
	applier := &fakeResultApplier{}
	materializer, _ := NewMaterializer(applier)
	cases := map[string]func(*task.ExecutionLease){
		"empty task":   func(lease *task.ExecutionLease) { lease.TaskID = "" },
		"wrong target": func(lease *task.ExecutionLease) { lease.Target.Kind = "canvas" },
		"empty target": func(lease *task.ExecutionLease) { lease.Target.ID = "" },
		"wrong owner":  func(lease *task.ExecutionLease) { lease.Owner.Kind = identity.OwnerKind("service") },
	}
	for name, mutate := range cases {
		lease := validLease()
		mutate(&lease)
		if err := materializer.MaterializeLeased(context.Background(), lease); err == nil {
			t.Fatalf("%s must fail closed", name)
		}
	}
	if applier.calls != 0 {
		t.Fatalf("applier must not run, calls=%d", applier.calls)
	}
	if err := materializer.MaterializeLeased(nil, validLease()); !errors.Is(err, ErrLeaseInvalid) {
		t.Fatalf("nil context => %v", err)
	}
}

func TestLeaseMaterializerPropagatesApplierError(t *testing.T) {
	applier := &fakeResultApplier{err: errors.New("write failed")}
	materializer, _ := NewMaterializer(applier)
	if err := materializer.MaterializeLeased(context.Background(), validLease()); err == nil || err.Error() != "write failed" {
		t.Fatalf("want applier error, got %v", err)
	}
}
