package canvasbinding

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/canvas/materializer"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskcontract "yingce/backend/internal/task"
)

func seedLeaseMaterialization(t *testing.T) (*Service, *gorm.DB, *repository.Repository, taskcontract.ExecutionLease) {
	t.Helper()
	_, db, repo, cs, p, req, _ := taskFixture(t)
	if _, err := NewService(repo, cs, &stubSubmitter{}, testMaterializerOptions()).Submit(context.Background(), p, req); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.TaskControlBinding{}); err != nil {
		t.Fatal(err)
	}
	var task model.Task
	if err := db.First(&task, "user_id = ?", p.OwnerID).Error; err != nil {
		t.Fatal(err)
	}
	var binding model.CanvasTaskBinding
	if err := db.First(&binding, "task_id = ?", task.ID).Error; err != nil {
		t.Fatal(err)
	}
	lease := taskcontract.ExecutionLease{
		TaskID:       taskcontract.TaskID(task.ID),
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: binding.OwnerID},
		WorkerID:     "worker-1",
		Target:       identity.ResourceRef{Kind: "canvas", ID: binding.CanvasID},
		GrantID:      "grant-1",
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
		Epoch:        1,
		ExpiresAt:    time.Now().UTC().Add(time.Hour),
	}
	return NewService(repo, cs, &stubSubmitter{}, testMaterializerOptions()), db, repo, lease
}

func leaseControlBinding(lease taskcontract.ExecutionLease) *model.TaskControlBinding {
	return &model.TaskControlBinding{
		TaskID: string(lease.TaskID), OwnerKind: "user", OwnerID: lease.Owner.ID,
		TargetKind: "canvas", TargetID: lease.Target.ID, ConsumerKind: "canvas",
		GrantID: lease.GrantID, Epoch: lease.Epoch, GrantExpiresAt: lease.ExpiresAt,
		CapabilitiesJSON: `["read","write"]`, ResolutionVersion: 1,
	}
}

func TestMaterializeLeasedRejectsMissingControlBinding(t *testing.T) {
	svc, _, repo, lease := seedLeaseMaterialization(t)
	if _, err := repo.TaskControlBindingForTask(string(lease.TaskID)); err == nil {
		t.Fatal("fixture unexpectedly has a control binding")
	}
	if err := svc.MaterializeLeased(context.Background(), lease); !errors.Is(err, materializer.ErrLeaseAuthority) {
		t.Fatalf("error = %v, want materializer.ErrLeaseAuthority", err)
	}
}

func TestMaterializeLeasedRejectsMismatchedControlBinding(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*model.TaskControlBinding)
	}{
		{name: "owner", mutate: func(b *model.TaskControlBinding) { b.OwnerID = "other" }},
		{name: "target", mutate: func(b *model.TaskControlBinding) { b.TargetID = "canvas-2" }},
		{name: "epoch", mutate: func(b *model.TaskControlBinding) { b.Epoch = 9 }},
		{name: "grant", mutate: func(b *model.TaskControlBinding) { b.GrantID = "other" }},
		{name: "expiry", mutate: func(b *model.TaskControlBinding) {
			b.GrantExpiresAt = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		}},
		{name: "capabilities", mutate: func(b *model.TaskControlBinding) {
			b.CapabilitiesJSON = `["read"]`
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, db, _, lease := seedLeaseMaterialization(t)
			binding := leaseControlBinding(lease)
			tc.mutate(binding)
			if err := db.Create(binding).Error; err != nil {
				t.Fatal(err)
			}
			if err := svc.MaterializeLeased(context.Background(), lease); !errors.Is(err, materializer.ErrLeaseAuthority) {
				t.Fatalf("error = %v, want materializer.ErrLeaseAuthority", err)
			}
		})
	}
}

func TestMaterializeLeasedRejectsCanvasBindingMismatch(t *testing.T) {
	svc, db, _, lease := seedLeaseMaterialization(t)
	if err := db.Create(leaseControlBinding(lease)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.CanvasTaskBinding{}).Where("task_id = ?", string(lease.TaskID)).Update("owner_id", "other").Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.MaterializeLeased(context.Background(), lease); !errors.Is(err, materializer.ErrLeaseAuthority) {
		t.Fatalf("error = %v, want materializer.ErrLeaseAuthority", err)
	}
}

func TestMaterializeLeasedRequiresReadAndWriteCapabilities(t *testing.T) {
	svc, _, _, lease := seedLeaseMaterialization(t)
	lease.Capabilities = identity.NewCapabilitySet(identity.CapabilityRead)
	if err := svc.MaterializeLeased(context.Background(), lease); !errors.Is(err, materializer.ErrLeaseAuthority) {
		t.Fatalf("error = %v, want materializer.ErrLeaseAuthority", err)
	}
}

func TestMaterializeLeasedRejectsMalformedCapabilityJSON(t *testing.T) {
	svc, db, _, lease := seedLeaseMaterialization(t)
	binding := leaseControlBinding(lease)
	binding.CapabilitiesJSON = `not-json`
	if err := db.Create(binding).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.MaterializeLeased(context.Background(), lease); !errors.Is(err, materializer.ErrLeaseAuthority) {
		t.Fatalf("error = %v, want materializer.ErrLeaseAuthority", err)
	}
}

func TestMaterializeLeasedRejectsCrossOwnerTask(t *testing.T) {
	svc, db, _, lease := seedLeaseMaterialization(t)
	if err := db.Create(leaseControlBinding(lease)).Error; err != nil {
		t.Fatal(err)
	}
	lease.Owner.ID = "other"
	if err := svc.MaterializeLeased(context.Background(), lease); !errors.Is(err, materializer.ErrLeaseAuthority) {
		t.Fatalf("error = %v, want materializer.ErrLeaseAuthority", err)
	}
}
