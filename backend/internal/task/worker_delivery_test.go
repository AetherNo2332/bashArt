package task

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
)

type workerDeliveryRuntimeStub struct {
	fenced   int
	routed   int
	lease    ExecutionLease
	envelope ResultEnvelope
	fenceErr error
	routeErr error
}

func (s *workerDeliveryRuntimeStub) TaskForExecution(_ context.Context, lease ExecutionLease) (ExecutionTask, error) {
	s.fenced++
	s.lease = lease
	if s.fenceErr != nil {
		return ExecutionTask{}, s.fenceErr
	}
	return ExecutionTask{ID: lease.TaskID}, nil
}

func (s *workerDeliveryRuntimeStub) Route(_ context.Context, lease ExecutionLease, envelope ResultEnvelope) error {
	s.routed++
	s.lease = lease
	s.envelope = envelope
	return s.routeErr
}

type workerDeliveryRepoStub struct {
	task    *model.Task
	binding *model.TaskControlBinding
	err     error
	missing bool
}

func (r *workerDeliveryRepoStub) Task(string) (*model.Task, error) { return r.task, r.err }

func (r *workerDeliveryRepoStub) TaskControlBindingForTask(string) (*model.TaskControlBinding, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.binding, nil
}

func (r *workerDeliveryRepoStub) IsMissing(error) bool { return r.missing }

func workerDeliveryFixture(now time.Time) (*model.Task, *model.TaskControlBinding) {
	task := &model.Task{
		ID: "task-1", UserID: "user-a", OwnerKind: "user", TargetKind: "canvas", TargetID: "canvas-a",
		ConsumerKind: "canvas", Status: model.TaskStatusSucceeded, LeaseOwner: "worker-1",
		LeaseExpiresAt: ptrTime(now.Add(time.Minute)),
	}
	binding := &model.TaskControlBinding{
		TaskID: "task-1", OwnerKind: "user", OwnerID: "user-a", TargetKind: "canvas", TargetID: "canvas-a",
		ConsumerKind: "canvas", GrantID: "grant-1", CapabilitiesJSON: `["read","write"]`,
		Epoch: 7, GrantExpiresAt: now.Add(time.Hour), ResolutionVersion: 3,
	}
	return task, binding
}

func ptrTime(value time.Time) *time.Time { return &value }

func TestLeaseFromTaskBindsAuthority(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	task, binding := workerDeliveryFixture(now)
	lease, err := LeaseFromTask(task, binding, now)
	if err != nil {
		t.Fatal(err)
	}
	if lease.TaskID != "task-1" || lease.Owner.ID != "user-a" || lease.Target.ID != "canvas-a" ||
		lease.GrantID != "grant-1" || lease.Epoch != 7 || lease.WorkerID != "worker-1" {
		t.Fatalf("lease = %+v", lease)
	}
	if !lease.Capabilities.Has(identity.CapabilityRead) || !lease.Capabilities.Has(identity.CapabilityWrite) {
		t.Fatalf("capabilities = %v", lease.Capabilities)
	}
	if !lease.ExpiresAt.Equal(*task.LeaseExpiresAt) {
		t.Fatalf("expiresAt = %v, want the shorter task lease", lease.ExpiresAt)
	}
}

func TestLeaseFromTaskFailsClosedOnIncompleteBinding(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	task, binding := workerDeliveryFixture(now)
	cases := []struct {
		name   string
		mutate func(*model.Task, *model.TaskControlBinding)
		want   error
	}{
		{name: "missing task", mutate: func(*model.Task, *model.TaskControlBinding) {}, want: ErrLeaseBinding},
		{name: "blank grant", mutate: func(_ *model.Task, b *model.TaskControlBinding) { b.GrantID = "" }, want: ErrLeaseBinding},
		{name: "blank owner", mutate: func(_ *model.Task, b *model.TaskControlBinding) { b.OwnerID = " " }, want: ErrLeaseBinding},
		{name: "zero epoch", mutate: func(_ *model.Task, b *model.TaskControlBinding) { b.Epoch = 0 }, want: ErrLeaseBinding},
		{name: "blank capabilities", mutate: func(_ *model.Task, b *model.TaskControlBinding) { b.CapabilitiesJSON = "" }, want: ErrLeaseCapabilities},
		{name: "malformed capabilities", mutate: func(_ *model.Task, b *model.TaskControlBinding) { b.CapabilitiesJSON = "{" }, want: ErrLeaseCapabilities},
		{name: "expired grant", mutate: func(_ *model.Task, b *model.TaskControlBinding) { b.GrantExpiresAt = now }, want: ErrLeaseExpiry},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			taskCopy, bindingCopy := *task, *binding
			tc.mutate(&taskCopy, &bindingCopy)
			if tc.name == "missing task" {
				taskCopy.ID = ""
			}
			_, err := LeaseFromTask(&taskCopy, &bindingCopy, now)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestFenceClaimedSkipsUnboundAndFailsBrokenBinding(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	task, binding := workerDeliveryFixture(now)
	runtime := &workerDeliveryRuntimeStub{}

	unbound := &workerDeliveryRepoStub{missing: true}
	_, fenced, err := FenceClaimed(context.Background(), runtime, unbound, task, now)
	if err != nil || fenced {
		t.Fatalf("unbound = fenced %v err %v", fenced, err)
	}

	broken := &workerDeliveryRepoStub{err: errors.New("db down")}
	if _, _, err := FenceClaimed(context.Background(), runtime, broken, task, now); err == nil {
		t.Fatal("broken binding read was ignored")
	}

	repo := &workerDeliveryRepoStub{task: task, binding: binding}
	lease, fenced, err := FenceClaimed(context.Background(), runtime, repo, task, now)
	if err != nil || !fenced || runtime.fenced != 1 || lease.TaskID != "task-1" {
		t.Fatalf("bound = lease %+v fenced %v err %v", lease, fenced, err)
	}
}

func TestFinishClaimedRoutesCanvasTerminalOnce(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	task, binding := workerDeliveryFixture(now)
	runtime := &workerDeliveryRuntimeStub{}
	repo := &workerDeliveryRepoStub{task: task, binding: binding}
	lease, err := LeaseFromTask(task, binding, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := FinishClaimed(runtime, repo, task, lease, true, ConsumerKind("canvas"), nil, nil, now); err != nil {
		t.Fatal(err)
	}
	if runtime.routed != 1 {
		t.Fatalf("route calls = %d", runtime.routed)
	}
	if runtime.envelope.TaskID != "task-1" || runtime.envelope.Consumer != ConsumerKind("canvas") ||
		runtime.envelope.ResolutionVersion != 3 || runtime.envelope.Result.Target.ID != "canvas-a" {
		t.Fatalf("envelope = %+v", runtime.envelope)
	}
}

func TestFinishClaimedSkipsNonCanvasAndNonTerminal(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	task, binding := workerDeliveryFixture(now)
	runtime := &workerDeliveryRuntimeStub{}
	repo := &workerDeliveryRepoStub{task: task, binding: binding}
	lease, err := LeaseFromTask(task, binding, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := FinishClaimed(runtime, repo, task, lease, true, ConsumerKind("canvas"), nil, nil, now); err != nil {
		t.Fatal(err)
	}
	binding.ConsumerKind = "ecommerce"
	if err := FinishClaimed(runtime, repo, task, lease, true, ConsumerKind("canvas"), nil, nil, now); err != nil {
		t.Fatal(err)
	}
	if runtime.routed != 1 {
		t.Fatalf("non-canvas consumer was routed: %d", runtime.routed)
	}
	task.Status = model.TaskStatusRunning
	if err := FinishClaimed(runtime, repo, task, lease, true, ConsumerKind("canvas"), nil, nil, now); err != nil {
		t.Fatal(err)
	}
	if runtime.routed != 1 {
		t.Fatalf("non-terminal task was routed: %d", runtime.routed)
	}
}

func TestFinishClaimedJoinsDeliveryFailure(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	task, binding := workerDeliveryFixture(now)
	terminalErr := errors.New("terminal failure")
	runtime := &workerDeliveryRuntimeStub{routeErr: errors.New("sink down")}
	repo := &workerDeliveryRepoStub{task: task, binding: binding}
	lease, err := LeaseFromTask(task, binding, now)
	if err != nil {
		t.Fatal(err)
	}
	var logged bool
	err = FinishClaimed(runtime, repo, task, lease, true, ConsumerKind("canvas"), terminalErr, func(_, _, _, _, _ string) error {
		logged = true
		return nil
	}, now)
	if !errors.Is(err, terminalErr) || err == terminalErr {
		t.Fatalf("err = %v, want joined terminal error", err)
	}
	if !logged {
		t.Fatal("delivery failure was not logged")
	}
}
