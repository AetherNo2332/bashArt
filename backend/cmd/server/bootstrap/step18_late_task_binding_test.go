package bootstrap

import (
	"context"
	"testing"
)

func TestEcommerceCancellationResolvesInstalledTaskRuntime(t *testing.T) {
	repo, original, dataDir := newStep16SupportTestService(t)
	// Capture the ecommerce dependencies in the same pre-task phase as Prepare.
	deps := ecommerceAgentDependencies(original, nil)
	svc := New(repo, dataDir)
	t.Cleanup(func() { _ = svc.Close() })
	if err := Prepare(svc, svc.HostRepository(), dataDir); err != nil {
		t.Fatal(err)
	}
	original.TaskApplication = svc.TaskApplication
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	deps.RegisterActiveTask("late-ecommerce", cancel)
	// Cancellation through the installed task owner must see the same registry.
	svc.TaskApplication.CancelActiveTask("late-ecommerce")
	if ctx.Err() != context.Canceled {
		t.Fatal("ecommerce registered in a different or stale task runtime")
	}
	deps.UnregisterActiveTask("late-ecommerce")
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	deps.RegisterActiveTask("late-ecommerce", cancel)
	deps.UnregisterActiveTask("late-ecommerce")
	deps.CancelActiveTask("late-ecommerce")
	if ctx.Err() != nil {
		t.Fatal("unregister did not remove the active task")
	}
}
