package tasklease

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"bashart/backend/capability/agent/api"
	taskapi "bashart/backend/capability/task/api"
)

type claimCall struct {
	consumerKind, capability, taskType, workerID string
	lease                                        time.Duration
}

type fakeTasks struct {
	claimCalls []claimCall
	claims     []taskapi.Claim

	renewCalls []taskapi.Lease
	renewTTL   time.Duration
	renewFn    func(taskapi.Lease, time.Duration) (taskapi.Lease, error)

	fenceCalls []string
	fenceFn    func(taskID, workerID string) (taskapi.Lease, error)

	completed []taskapi.Lease
	failed    []string
}

func (f *fakeTasks) CompleteClaimed(_ context.Context, lease taskapi.Lease, completion taskapi.Completion) error {
	f.completed = append(f.completed, lease)
	f.failed = append(f.failed, completion.Status)
	return nil
}

func (f *fakeTasks) FailClaimed(_ context.Context, lease taskapi.Lease, status, reason string) error {
	f.completed = append(f.completed, lease)
	f.failed = append(f.failed, status+":"+reason+":"+lease.TaskID+"/"+lease.WorkerID)
	return nil
}

func (f *fakeTasks) ClaimScoped(_ context.Context, consumerKind, capability, taskType, workerID string, lease time.Duration) (taskapi.Claim, error) {
	f.claimCalls = append(f.claimCalls, claimCall{consumerKind, capability, taskType, workerID, lease})
	if len(f.claims) == 0 {
		return taskapi.Claim{}, taskapi.ErrNoTask
	}
	c := f.claims[0]
	f.claims = f.claims[1:]
	return c, nil
}

func (f *fakeTasks) RenewClaimed(_ context.Context, lease taskapi.Lease, extend time.Duration) (taskapi.Lease, error) {
	f.renewCalls = append(f.renewCalls, lease)
	f.renewTTL = extend
	if f.renewFn != nil {
		return f.renewFn(lease, extend)
	}
	return taskapi.Lease{}, errors.New("no renew configured")
}

func (f *fakeTasks) FenceClaimed(_ context.Context, taskID, workerID string) (taskapi.Lease, error) {
	f.fenceCalls = append(f.fenceCalls, taskID+"/"+workerID)
	if f.fenceFn != nil {
		return f.fenceFn(taskID, workerID)
	}
	return taskapi.Lease{}, errors.New("no fence configured")
}

func testClaim(taskID, capability, taskType, businessRef string, epoch int64, now time.Time) taskapi.Claim {
	return taskapi.Claim{
		Lease: taskapi.Lease{
			TaskID: taskID, WorkerID: "worker-1", UserID: "alice", Epoch: epoch,
			ExpiresAt: now.Add(5 * time.Minute), GrantExpiresAt: now.Add(10 * time.Minute),
			AuthorizedMicrocredits: 5000,
		},
		Task: taskapi.ExecutionTask{
			TaskID: taskID, ConsumerKind: "agent", Capability: capability, TaskType: taskType,
			BusinessRef: businessRef, UserID: "alice", TargetKind: "node", TargetID: "node_7", Status: "running", TaskEpoch: epoch,
		},
	}
}

func allowAll(context.Context, string, string, string) error { return nil }

func TestClaimMapsExactScopeAndLeaseGrant(t *testing.T) {
	now := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)
	fake := &fakeTasks{claims: []taskapi.Claim{
		testClaim("task_run_1", "agent.run", "agent_run", "run_01", 7, now),
		testClaim("task_step_1", "agent.model_step", "agent_model_step", "run_01", 3, now),
	}}
	adapter, err := New(Deps{Tasks: fake, Authorize: allowAll})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	grant, found, err := adapter.Claim(context.Background(), CapabilityRun, "worker-1", 2*time.Minute)
	if err != nil || !found {
		t.Fatalf("Claim run: %v found=%v", err, found)
	}
	if grant.RunID != "run_01" || grant.LeaseID != "task_run_1" || grant.Fence != 7 || grant.WorkerID != "worker-1" ||
		grant.UserID != "alice" || grant.AuthorizedMicrocredits != 5000 || !grant.ExpiresAt.Equal(now.Add(5*time.Minute)) ||
		!grant.GrantExpiresAt.Equal(now.Add(10*time.Minute)) {
		t.Fatalf("mapped run grant = %+v", grant)
	}
	_, found, err = adapter.Claim(context.Background(), CapabilityModelStep, "worker-1", time.Minute)
	if err != nil || !found {
		t.Fatalf("Claim step: %v found=%v", err, found)
	}
	if len(fake.claimCalls) != 2 {
		t.Fatalf("claim calls = %d", len(fake.claimCalls))
	}
	r, s := fake.claimCalls[0], fake.claimCalls[1]
	if r.consumerKind != "agent" || r.capability != "agent.run" || r.taskType != "agent_run" || r.workerID != "worker-1" || r.lease != 2*time.Minute {
		t.Fatalf("run claim args = %+v", r)
	}
	if s.capability != "agent.model_step" || s.taskType != "agent_model_step" || s.lease != time.Minute {
		t.Fatalf("step claim args = %+v", s)
	}

	// Empty queue maps task.ErrNoTask to (zero, false, nil) - not an error.
	grant2, found, err := adapter.Claim(context.Background(), CapabilityRun, "worker-1", time.Minute)
	if err != nil || found || grant2 != (api.LeaseGrant{}) {
		t.Fatalf("no-task claim: %+v found=%v %v", grant2, found, err)
	}

	// An unknown capability is refused before calling Task (task type is derived).
	before := len(fake.claimCalls)
	_, _, err = adapter.Claim(context.Background(), "agent.unknown", "worker-1", time.Minute)
	if !errors.Is(err, ErrInvalid) || len(fake.claimCalls) != before {
		t.Fatalf("unknown capability must be refused before Task: %v calls=%d", err, len(fake.claimCalls))
	}
	if _, _, err := adapter.Claim(context.Background(), CapabilityRun, "", time.Minute); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty worker must be refused: %v", err)
	}
	if _, _, err := adapter.Claim(context.Background(), CapabilityRun, "worker-1", 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("zero lease ttl must be refused: %v", err)
	}
}

func TestClaimDefensivelyRejectsWrongFamily(t *testing.T) {
	now := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)
	bad := testClaim("task_other", "agent.model_step", "agent_model_step", "run_01", 1, now)
	adapter, _ := New(Deps{Tasks: &fakeTasks{claims: []taskapi.Claim{bad}}, Authorize: allowAll})
	if _, _, err := adapter.Claim(context.Background(), CapabilityRun, "worker-1", time.Minute); !errors.Is(err, taskapi.ErrLeaseInvalid) {
		t.Fatalf("wrong family returned by port must be refused: %v", err)
	}
	bad2 := testClaim("task_other2", "agent.run", "agent_run", "run_01", 1, now)
	bad2.Task.ConsumerKind = "workbench"
	adapter2, _ := New(Deps{Tasks: &fakeTasks{claims: []taskapi.Claim{bad2}}, Authorize: allowAll})
	if _, _, err := adapter2.Claim(context.Background(), CapabilityRun, "worker-1", time.Minute); !errors.Is(err, taskapi.ErrLeaseInvalid) {
		t.Fatalf("wrong consumerKind returned by port must be refused: %v", err)
	}
}

func TestRenewCarriesCancelAndStaleEpochCannotAdvance(t *testing.T) {
	ctx := context.Background()
	fake := &fakeTasks{}
	var activeEpoch int64 = 1
	fake.renewFn = func(lease taskapi.Lease, extend time.Duration) (taskapi.Lease, error) {
		if lease.Epoch != activeEpoch || lease.WorkerID != "worker-1" {
			return taskapi.Lease{}, taskapi.ErrLeaseLost
		}
		return taskapi.Lease{
			TaskID: lease.TaskID, WorkerID: lease.WorkerID, UserID: "alice", Epoch: lease.Epoch,
			ExpiresAt: lease.ExpiresAt.Add(extend), GrantExpiresAt: lease.ExpiresAt.Add(extend),
			AuthorizedMicrocredits: 5000, CancelRequested: activeEpoch == 2,
		}, nil
	}
	adapter, _ := New(Deps{Tasks: fake, Authorize: allowAll})
	grant := api.LeaseGrant{RunID: "run_01", LeaseID: "task_run_1", Fence: 1, WorkerID: "worker-1",
		ExpiresAt: time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)}

	renewed, err := adapter.Renew(ctx, grant, 3*time.Minute)
	if err != nil {
		t.Fatalf("Renew: %v", err)
	}
	if renewed.Fence != 1 || renewed.LeaseID != "task_run_1" || renewed.RunID != "run_01" || renewed.CancelRequested {
		t.Fatalf("renewed grant = %+v", renewed)
	}
	if len(fake.renewCalls) != 1 || fake.renewCalls[0].TaskID != "task_run_1" || fake.renewCalls[0].WorkerID != "worker-1" || fake.renewCalls[0].Epoch != 1 {
		t.Fatalf("renew forwarded lease = %+v", fake.renewCalls)
	}
	if fake.renewTTL != 3*time.Minute {
		t.Fatalf("renew extend = %v", fake.renewTTL)
	}

	// Another worker takes over (epoch 2): the old grant's renewal is refused.
	activeEpoch = 2
	if _, err := adapter.Renew(ctx, grant, time.Minute); !errors.Is(err, taskapi.ErrLeaseLost) {
		t.Fatalf("stale epoch renew: want ErrLeaseLost, got %v", err)
	}
	// The new holder's renewed lease reports the server-side cancel request.
	newGrant := grant
	newGrant.Fence = 2
	cancelled, err := adapter.Renew(ctx, newGrant, time.Minute)
	if err != nil || !cancelled.CancelRequested {
		t.Fatalf("cancel propagates via renew: %+v %v", cancelled, err)
	}
	if _, err := adapter.Renew(ctx, api.LeaseGrant{LeaseID: "task_run_1"}, time.Minute); !errors.Is(err, ErrInvalid) {
		t.Fatalf("incomplete grant must be refused: %v", err)
	}
}

func TestFenceRejectsEpochDriftAndErrors(t *testing.T) {
	ctx := context.Background()
	grant := api.LeaseGrant{RunID: "run_01", LeaseID: "task_run_1", Fence: 4, WorkerID: "worker-1"}
	fake := &fakeTasks{fenceFn: func(taskID, workerID string) (taskapi.Lease, error) {
		return taskapi.Lease{TaskID: taskID, WorkerID: workerID, UserID: "alice", Epoch: 4,
			ExpiresAt: time.Date(2026, 12, 17, 3, 5, 0, 0, time.UTC), AuthorizedMicrocredits: 5000}, nil
	}}
	adapter, _ := New(Deps{Tasks: fake, Authorize: allowAll})
	fenced, err := adapter.Fence(ctx, grant)
	if err != nil || fenced.Fence != 4 || fenced.LeaseID != "task_run_1" || fenced.RunID != "run_01" {
		t.Fatalf("Fence: %+v %v", fenced, err)
	}
	if len(fake.fenceCalls) != 1 || fake.fenceCalls[0] != "task_run_1/worker-1" {
		t.Fatalf("fence calls = %v", fake.fenceCalls)
	}
	// If Task re-fenced to a different epoch, the adapter must not accept it.
	fake.fenceFn = func(taskID, workerID string) (taskapi.Lease, error) {
		return taskapi.Lease{TaskID: taskID, WorkerID: workerID, Epoch: 5}, nil
	}
	if _, err := adapter.Fence(ctx, grant); !errors.Is(err, taskapi.ErrLeaseInvalid) {
		t.Fatalf("epoch drift must be refused: %v", err)
	}
	fake.fenceFn = func(taskID, workerID string) (taskapi.Lease, error) { return taskapi.Lease{}, taskapi.ErrLeaseLost }
	if _, err := adapter.Fence(ctx, grant); !errors.Is(err, taskapi.ErrLeaseLost) {
		t.Fatalf("fence error must propagate: %v", err)
	}
	if _, err := adapter.Fence(ctx, api.LeaseGrant{LeaseID: "task_run_1"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("incomplete fence grant must be refused: %v", err)
	}
}

func TestNewRequiresTaskPort(t *testing.T) {
	if _, err := New(Deps{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("New without Tasks: %v", err)
	}
	if _, err := New(Deps{Tasks: &fakeTasks{}, Authorize: allowAll}); err != nil {
		t.Fatalf("New with Tasks: %v", err)
	}
}

func TestAuthorizeGateCheckedOnClaimRenewAndFence(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 5, 0, 0, 0, time.UTC)
	var calls [][3]string
	deny := false
	gate := func(_ context.Context, userID, kind, id string) error {
		calls = append(calls, [3]string{userID, kind, id})
		if deny {
			return errors.New("account disabled or target authorization revoked")
		}
		return nil
	}
	fake := &fakeTasks{claims: []taskapi.Claim{
		testClaim("task_gate_1", "agent.run", "agent_run", "run_01", 2, now),
		testClaim("task_gate_2", "agent.run", "agent_run", "run_01", 2, now),
	}}
	adapter, err := New(Deps{Tasks: fake, Authorize: gate})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	grant, found, err := adapter.Claim(ctx, CapabilityRun, "worker-1", time.Minute)
	if err != nil || !found {
		t.Fatalf("allowed claim: %+v %v", found, err)
	}
	if len(calls) != 1 || calls[0] != [3]string{"alice", "node", "node_7"} {
		t.Fatalf("claim authorization used the wrong trusted subject/target: %v", calls)
	}
	// Renew still succeeds at the Task layer but the subject gate must reject
	// it when the account is disabled or the target authorization is revoked.
	fake.renewFn = func(lease taskapi.Lease, extend time.Duration) (taskapi.Lease, error) {
		return taskapi.Lease{TaskID: lease.TaskID, WorkerID: lease.WorkerID, UserID: "alice",
			TargetKind: "node", TargetID: "node_7", Epoch: lease.Epoch, ExpiresAt: now.Add(time.Hour)}, nil
	}
	deny = true
	if _, err := adapter.Renew(ctx, grant, time.Minute); !errors.Is(err, taskapi.ErrDenied) {
		t.Fatalf("renew must stop when subject is no longer authorized: %v", err)
	}
	fake.fenceFn = func(taskID, workerID string) (taskapi.Lease, error) {
		return taskapi.Lease{TaskID: taskID, WorkerID: workerID, UserID: "alice", TargetKind: "node",
			TargetID: "node_7", Epoch: grant.Fence}, nil
	}
	if _, err := adapter.Fence(ctx, grant); !errors.Is(err, taskapi.ErrDenied) {
		t.Fatalf("fence must stop when subject is no longer authorized: %v", err)
	}
	if _, found, err := adapter.Claim(ctx, CapabilityRun, "worker-1", time.Minute); !errors.Is(err, taskapi.ErrDenied) || found {
		t.Fatalf("claim must not hand over a lease when subject is not authorized: found=%v err=%v", found, err)
	}
	if len(calls) < 4 {
		t.Fatalf("authorization gate was not called on each operation: %v", calls)
	}
	if _, err := New(Deps{Tasks: fake}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("New without Authorize: %v", err)
	}
}

func TestFinishMapsTerminalRunStatusToTaskLeaseRelease(t *testing.T) {
	fake := &fakeTasks{}
	adapter, err := New(Deps{Tasks: fake, Authorize: allowAll})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	grant := api.LeaseGrant{RunID: "run_01", LeaseID: "task_01", WorkerID: "worker-1", Fence: 4}
	if err := adapter.Finish(context.Background(), grant, "succeeded", ""); err != nil {
		t.Fatalf("Finish succeeded: %v", err)
	}
	if err := adapter.Finish(context.Background(), grant, "failed", "boom"); err != nil {
		t.Fatalf("Finish failed: %v", err)
	}
	if err := adapter.Finish(context.Background(), grant, "canceled", "user cancel"); err != nil {
		t.Fatalf("Finish canceled: %v", err)
	}
	if len(fake.completed) != 3 || fake.completed[0].TaskID != "task_01" || fake.completed[0].WorkerID != "worker-1" || fake.completed[0].Epoch != 4 {
		t.Fatalf("released leases = %+v", fake.completed)
	}
	if fake.failed[0] != "succeeded" || fake.failed[1] != "failed:boom:task_01/worker-1" || fake.failed[2] != "canceled:user cancel:task_01/worker-1" {
		t.Fatalf("finish states = %v", fake.failed)
	}
	if err := adapter.Finish(context.Background(), grant, "weird", ""); err == nil {
		t.Fatal("unsupported finish status was accepted")
	}
	if err := adapter.Finish(context.Background(), api.LeaseGrant{}, "succeeded", ""); err == nil {
		t.Fatal("empty grant was accepted")
	}
}

func TestIsAlreadyReleasedClassifiesConvergedAndFailedReleases(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"lease lost", fmt.Errorf("wrap: %w", taskapi.ErrLeaseLost), true},
		{"lease invalid", fmt.Errorf("wrap: %w", taskapi.ErrLeaseInvalid), true},
		{"conflict", fmt.Errorf("wrap: %w", taskapi.ErrConflict), true},
		{"denied", fmt.Errorf("wrap: %w", taskapi.ErrDenied), false},
		{"not found", fmt.Errorf("wrap: %w", taskapi.ErrNotFound), false},
		{"invalid", fmt.Errorf("wrap: %w", taskapi.ErrInvalid), false},
		{"transport", errors.New("connection reset"), false},
		{"nil", nil, false},
	} {
		if got := IsAlreadyReleased(tc.err); got != tc.want {
			t.Fatalf("%s: IsAlreadyReleased = %v, want %v", tc.name, got, tc.want)
		}
	}
}
