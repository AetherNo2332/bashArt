package assembly_test

import (
	"context"
	"strings"
	"testing"
	"time"

	taskapi "bashart/backend/capability/task/api"
)

// TestPlatform_RegisterTaskSinkIsVisibleToTaskDelivery proves the single
// delivery registry: Workbench, Critique and Drama are registered by
// BuildPlatform on the same *delivery.Router instance the Task module holds,
// duplicate or blank registrations fail explicitly, and a consumer registered
// after construction (the explicit post-construction seam) receives the terminal
// completion on the very next delivery pass without copying the table.
func TestPlatform_RegisterTaskSinkIsVisibleToTaskDelivery(t *testing.T) {
	g := newPlatformTestGraph(t)

	sink := &recordingSink{}
	if err := g.graph.RegisterTaskSink("workbench", sink); err == nil {
		t.Fatal("duplicate workbench sink registration was accepted")
	}
	if err := g.graph.RegisterTaskSink("  ", sink); err == nil {
		t.Fatal("blank consumer registration was accepted")
	}
	if err := g.graph.RegisterTaskSink("agent", nil); err == nil {
		t.Fatal("nil sink registration was accepted")
	}
	if err := g.graph.RegisterTaskSink("agent", sink); err != nil {
		t.Fatalf("register agent sink after construction: %v", err)
	}
	if err := g.graph.RegisterTaskSink("agent", sink); err == nil ||
		!strings.Contains(err.Error(), "already registered") {
		t.Fatalf("second agent registration err = %v", err)
	}

	identityPrincipal, err := g.graph.Slice1.Identity.TaskPrincipal(g.ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("task principal: %v", err)
	}
	principal := e2eTaskPrincipal(t, &identityPrincipal)
	handle, err := g.graph.Task.SubmitControlLease(g.ctx, principal, taskapi.Submission{
		Target: taskapi.Target{Kind: "agent", ID: g.user.UserID}, ConsumerKind: "agent",
		BusinessRef: "run-post-registration", IdempotencyKey: "agent.run:post-registration",
		Intent: taskapi.Intent{Capability: "agent.run", Operation: "run"},
	})
	if err != nil {
		t.Fatalf("submit control lease: %v", err)
	}
	claim, err := g.graph.Task.ClaimScoped(g.ctx, "agent", "agent.run", "agent_run", "worker-post-registration", time.Minute)
	if err != nil {
		t.Fatalf("claim control lease: %v", err)
	}
	if claim.Task.TaskID != handle.TaskID {
		t.Fatalf("claimed task %s, want %s", claim.Task.TaskID, handle.TaskID)
	}
	if err := g.graph.Task.CompleteClaimed(g.ctx, claim.Lease, taskapi.Completion{Status: "succeeded"}); err != nil {
		t.Fatalf("complete control lease: %v", err)
	}
	delivered, err := g.graph.Task.DeliverPending(g.ctx, "dispatcher-post-registration", 10)
	if err != nil || delivered != 1 || sink.calls != 1 || sink.lastTaskID != handle.TaskID ||
		sink.lastCompletion.Status != "succeeded" {
		t.Fatalf("post-construction delivery delivered=%d err=%v sink=%+v", delivered, err, sink)
	}
	// A replayed delivery pass finds nothing due and never calls the sink twice.
	delivered, err = g.graph.Task.DeliverPending(g.ctx, "dispatcher-post-registration", 10)
	if err != nil || delivered != 0 || sink.calls != 1 {
		t.Fatalf("replay delivered=%d err=%v sink.calls=%d", delivered, err, sink.calls)
	}
	snapshot, err := g.graph.Task.Snapshot(context.Background(), principal, handle.TaskID)
	if err != nil || snapshot.Execution.DeliveryState != "delivered" {
		t.Fatalf("delivery state = %q err=%v", snapshot.Execution.DeliveryState, err)
	}
}
