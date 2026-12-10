package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

func TestStep17CanvasMissingAuthorityFailsClosed(t *testing.T) {
	var host *step17CanvasHost
	if _, err := canvasapp.NewAgentDocumentApplication(host); !errors.Is(err, canvasapp.ErrUnavailable) {
		t.Fatalf("typed nil port accepted: %v", err)
	}
	if _, err := host.ReadDocument(context.Background(), "owner", "canvas"); !errors.Is(err, canvasapp.ErrUnavailable) {
		t.Fatalf("missing read host: %v", err)
	}
	if _, err := host.SaveDocument(context.Background(), canvasapp.AgentDocumentWrite{}); !errors.Is(err, canvasapp.ErrUnavailable) {
		t.Fatalf("missing write host: %v", err)
	}
	if _, err := host.commandValidation(context.Background(), nil, identity.Principal{}); !errors.Is(err, canvasapp.ErrUnavailable) {
		t.Fatalf("missing models accepted: %v", err)
	}
}

// Root policy is warmed first. An uncommitted tx policy must control quota.
func TestStep17CanvasQuotaReadsTransactionPolicy(t *testing.T) {
	repo, svc, _ := newStep16SupportTestService(t)
	if _, err := svc.Platform().RuntimePolicy(); err != nil {
		t.Fatal(err)
	}
	host, err := newStep17CanvasHost(repo, svc.ResourceStorageLocker(), svc.ModelRuntimeForStore)
	if err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("rollback quota policy fixture")
	err = repo.Transaction(func(tx *repository.Repository) error {
		policy := platform.DefaultRuntimePolicy()
		policy.Resource.CanvasCount = 1
		raw, err := json.Marshal(policy)
		if err != nil {
			return err
		}
		if err := tx.Save(&model.SystemSetting{Key: "runtime_policy", ValueJSON: string(raw)}); err != nil {
			return err
		}
		if err := host.structuredWriteQuota(tx, "quota-owner", "canvas", 2, 0); err == nil {
			t.Fatal("tx canvas quota used the warmed root policy")
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if err := host.structuredWriteQuota(repo, "quota-owner", "canvas", 2, 0); err != nil {
		t.Fatalf("rolled back policy leaked into root: %v", err)
	}
}

// Disabled inside a transaction must deny even if the root user was active.
func TestStep17CanvasAuthorizationUsesTransactionAccount(t *testing.T) {
	repo, _, _ := newStep16SupportTestService(t)
	user := &model.User{ID: "canvas-tx-owner", Username: "canvas-tx-owner", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := repo.Create(user); err != nil {
		t.Fatal(err)
	}
	row := &model.CanvasProject{ID: "canvas-tx-auth", UserID: user.ID, Title: "canvas"}
	if err := repo.UpsertCanvasDocument(row, map[string]any{"nodes": []any{}, "connections": []any{}}); err != nil {
		t.Fatal(err)
	}
	if _, err := step17CanvasPrincipal(context.Background(), repo, user.ID, row.ID, identity.CapabilityWrite); err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("rollback account fixture")
	err := repo.Transaction(func(tx *repository.Repository) error {
		user.Status = "disabled"
		if err := tx.Save(user); err != nil {
			return err
		}
		if _, err := step17CanvasPrincipal(context.Background(), tx, user.ID, row.ID, identity.CapabilityWrite); err == nil {
			t.Fatal("transaction-local account disable was ignored")
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}

func TestStep17CanvasBootstrapDefersModelsAndPreservesTransaction(t *testing.T) {
	repo, svc, _ := newStep16SupportTestService(t)
	original := svc.ModelRuntimeForStore
	svc.ModelRuntimeForStore = nil
	bindings, err := newStep17CanvasBindings(repo, svc)
	if err != nil {
		t.Fatalf("quota bootstrap required a model runtime: %v", err)
	}
	host, ok := bindings.DocumentPort.(*step17CanvasHost)
	if !ok || host == nil {
		t.Fatal("bootstrap did not install the canvas transaction host")
	}
	if _, err := step15StrictCanvasCommands(repo, svc); err != nil {
		t.Fatalf("strict command assembly eagerly required model runtime: %v", err)
	}
	if err := repo.CheckStructuredCanvasQuota("early-quota-owner", false, 0); err != nil {
		t.Fatalf("early quota callback reached models: %v", err)
	}
	if _, err := host.commandValidation(context.Background(), repo, identity.Principal{}); !errors.Is(err, logicalmodel.ErrRuntimeUnavailable) {
		t.Fatalf("missing model factory did not fail closed: %v", err)
	}
	marker := errors.New("transaction model factory marker")
	defer func() { svc.ModelRuntimeForStore = original }()
	svc.ModelRuntimeForStore = func(store *repository.Repository) (*logicalmodel.Runtime, error) {
		if store == nil || !store.InTransaction() {
			t.Fatal("model validation read a root repository")
		}
		return nil, marker
	}
	err = repo.Transaction(func(tx *repository.Repository) error {
		_, err := host.commandValidation(context.Background(), tx, identity.Principal{})
		return err
	})
	if !errors.Is(err, marker) {
		t.Fatalf("bootstrap captured an early model runtime: %v", err)
	}
}
