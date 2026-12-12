package drama

import (
	"context"
	"testing"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/task"
)

type fakeResultApplier struct {
	leases []task.ExecutionLease
}

func (f *fakeResultApplier) ApplyTaskResult(_ context.Context, lease task.ExecutionLease) error {
	f.leases = append(f.leases, lease)
	return nil
}

func dramaLease() task.ExecutionLease {
	return task.ExecutionLease{
		TaskID:   "task-1",
		Owner:    identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-a"},
		WorkerID: "worker-1",
		Target:   identity.ResourceRef{Kind: KindDramaProject, ID: "project-a"},
	}
}

func TestNewMaterializerRequiresApplier(t *testing.T) {
	if _, err := NewMaterializer(nil); err != ErrResultApplierMissing {
		t.Fatalf("nil applier error = %v", err)
	}
}

func TestLeaseMaterializerDelegatesValidatedLease(t *testing.T) {
	applier := &fakeResultApplier{}
	materializer, err := NewMaterializer(applier)
	if err != nil {
		t.Fatal(err)
	}
	lease := dramaLease()
	if err := materializer.MaterializeLeased(context.Background(), lease); err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if len(applier.leases) != 1 || applier.leases[0].TaskID != "task-1" {
		t.Fatalf("applier leases = %+v", applier.leases)
	}
}

func TestLeaseMaterializerFailsClosed(t *testing.T) {
	applier := &fakeResultApplier{}
	materializer, _ := NewMaterializer(applier)
	cases := []struct {
		name  string
		ctx   context.Context
		lease task.ExecutionLease
	}{
		{"nil context", nil, dramaLease()},
		{"missing task", context.Background(), func() task.ExecutionLease {
			lease := dramaLease()
			lease.TaskID = ""
			return lease
		}()},
		{"missing owner", context.Background(), func() task.ExecutionLease {
			lease := dramaLease()
			lease.Owner = identity.OwnerScope{}
			return lease
		}()},
		{"wrong target kind", context.Background(), func() task.ExecutionLease {
			lease := dramaLease()
			lease.Target = identity.ResourceRef{Kind: "canvas", ID: "project-a"}
			return lease
		}()},
	}
	for _, tc := range cases {
		if err := materializer.MaterializeLeased(tc.ctx, tc.lease); err == nil {
			t.Fatalf("%s: materialize must fail closed", tc.name)
		}
	}
	if len(applier.leases) != 0 {
		t.Fatalf("applier must not be called, got %+v", applier.leases)
	}
}
