package task

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
)

type claimTestControl struct {
	lease     *ExecutionLease
	leaseErr  error
	execution ExecutionTask
	execErr   error
	claims    int
	fences    int
}

func (c *claimTestControl) ClaimNext(_ context.Context, _ string) (*ExecutionLease, error) {
	c.claims++
	if c.leaseErr != nil {
		return nil, c.leaseErr
	}
	return c.lease, nil
}

func (c *claimTestControl) TaskForExecution(_ context.Context, _ ExecutionLease) (ExecutionTask, error) {
	c.fences++
	return c.execution, c.execErr
}

type claimTestGrants struct {
	token string
	err   error
	calls int
}

func (g *claimTestGrants) WorkerGrantToken(_ context.Context) (string, error) {
	g.calls++
	return g.token, g.err
}

type claimTestLegacy struct {
	task  *model.Task
	err   error
	calls int
}

func (l *claimTestLegacy) ClaimNextTask(_ context.Context, _ string, _ time.Duration) (*model.Task, error) {
	l.calls++
	return l.task, l.err
}

type claimTestStore struct {
	tasks map[string]*model.Task
}

func (s claimTestStore) Task(id string) (*model.Task, error) {
	return s.tasks[id], nil
}

func claimTestLeaseFixture(workerID string) ExecutionLease {
	return ExecutionLease{
		TaskID: TaskID("task-1"), Owner: identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-1"}, WorkerID: workerID,
		Target: TargetRef{Kind: "canvas", ID: "canvas-1"}, GrantID: "grant-1",
		Capabilities: identity.CapabilitySet{identity.CapabilityRead, identity.CapabilityWrite},
		Epoch:        1, ExpiresAt: time.Now().Add(time.Minute),
	}
}

func TestNewWorkerClaimValidatesMode(t *testing.T) {
	control := &claimTestControl{}
	grants := &claimTestGrants{token: "token"}
	legacy := &claimTestLegacy{}
	store := claimTestStore{}
	cases := []struct {
		name    string
		options WorkerClaimOptions
		want    error
	}{
		{name: "unknown mode", options: WorkerClaimOptions{}, want: ErrWorkerClaimMode},
		{name: "legacy without claimer", options: WorkerClaimOptions{Mode: WorkerClaimModeLegacy}, want: ErrWorkerClaimUnavailable},
		{name: "control without control plane", options: WorkerClaimOptions{Mode: WorkerClaimModeControl, Grants: grants, Tasks: store}, want: ErrWorkerClaimUnavailable},
		{name: "control without grants", options: WorkerClaimOptions{Mode: WorkerClaimModeControl, Control: control, Tasks: store}, want: ErrWorkerClaimUnavailable},
		{name: "control without task store", options: WorkerClaimOptions{Mode: WorkerClaimModeControl, Control: control, Grants: grants}, want: ErrWorkerClaimUnavailable},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := NewWorkerClaim(testCase.options); !errors.Is(err, testCase.want) {
				t.Fatalf("error = %v, want %v", err, testCase.want)
			}
		})
	}
	if _, err := NewWorkerClaim(WorkerClaimOptions{Mode: WorkerClaimModeLegacy, Legacy: legacy}); err != nil {
		t.Fatalf("legacy construction = %v", err)
	}
}

func TestWorkerClaimControlClaimsLeaseThenTask(t *testing.T) {
	lease := claimTestLeaseFixture("worker-1")
	control := &claimTestControl{lease: &lease, execution: ExecutionTask{ID: lease.TaskID, Consumer: "canvas"}}
	grants := &claimTestGrants{token: "signed"}
	legacy := &claimTestLegacy{}
	store := claimTestStore{tasks: map[string]*model.Task{"task-1": {ID: "task-1", LeaseOwner: "worker-1", Status: model.TaskStatusRunning}}}
	claim, err := NewWorkerClaim(WorkerClaimOptions{Mode: WorkerClaimModeControl, Control: control, Grants: grants, Tasks: store, Legacy: legacy})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := claim.ClaimWorkerTask(context.Background(), "legacy-owner", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if !claimed.Controlled || claimed.Task == nil || claimed.Task.ID != "task-1" {
		t.Fatalf("claimed = %#v", claimed)
	}
	if claimed.Lease.TaskID != lease.TaskID || claimed.Lease.WorkerID != "worker-1" {
		t.Fatalf("lease = %#v", claimed.Lease)
	}
	if legacy.calls != 0 {
		t.Fatalf("legacy claims = %d, want none", legacy.calls)
	}
	if control.fences != 1 || grants.calls != 1 {
		t.Fatalf("fences=%d grantCalls=%d", control.fences, grants.calls)
	}
}

func TestWorkerClaimControlDrainsMixedQueueThroughLegacyFallback(t *testing.T) {
	control := &claimTestControl{leaseErr: ErrNoTaskAvailable}
	grants := &claimTestGrants{token: "signed"}
	legacy := &claimTestLegacy{task: &model.Task{ID: "legacy-1", LeaseOwner: "legacy-owner"}}
	claim, err := NewWorkerClaim(WorkerClaimOptions{Mode: WorkerClaimModeControl, Control: control, Grants: grants, Tasks: claimTestStore{}, Legacy: legacy})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := claim.ClaimWorkerTask(context.Background(), "legacy-owner", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claimed.Controlled || claimed.Task == nil || claimed.Task.ID != "legacy-1" {
		t.Fatalf("claimed = %#v", claimed)
	}
	if legacy.calls != 1 {
		t.Fatalf("legacy claims = %d, want 1", legacy.calls)
	}
	if control.fences != 0 {
		t.Fatalf("empty control claim must not fence")
	}
}

func TestWorkerClaimControlNeverFallsBackWithoutGrant(t *testing.T) {
	lease := claimTestLeaseFixture("worker-1")
	cases := []struct {
		name   string
		grants *claimTestGrants
	}{
		{name: "blank token", grants: &claimTestGrants{token: "  "}},
		{name: "provider error", grants: &claimTestGrants{err: errors.New("key rotation failed")}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			control := &claimTestControl{lease: &lease}
			legacy := &claimTestLegacy{task: &model.Task{ID: "legacy-1"}}
			claim, err := NewWorkerClaim(WorkerClaimOptions{Mode: WorkerClaimModeControl, Control: control, Grants: testCase.grants, Tasks: claimTestStore{}, Legacy: legacy})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := claim.ClaimWorkerTask(context.Background(), "legacy-owner", time.Minute); !errors.Is(err, ErrWorkerGrantRequired) {
				t.Fatalf("error = %v, want ErrWorkerGrantRequired", err)
			}
			if legacy.calls != 0 || control.claims != 0 {
				t.Fatalf("legacy=%d control=%d, want both untouched", legacy.calls, control.claims)
			}
		})
	}
}

func TestWorkerClaimControlStopsOnControlError(t *testing.T) {
	controlErr := errors.New("control plane unavailable")
	control := &claimTestControl{leaseErr: controlErr}
	legacy := &claimTestLegacy{task: &model.Task{ID: "legacy-1"}}
	claim, err := NewWorkerClaim(WorkerClaimOptions{Mode: WorkerClaimModeControl, Control: control, Grants: &claimTestGrants{token: "signed"}, Tasks: claimTestStore{}, Legacy: legacy})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := claim.ClaimWorkerTask(context.Background(), "legacy-owner", time.Minute); !errors.Is(err, controlErr) {
		t.Fatalf("error = %v, want %v", err, controlErr)
	}
	if legacy.calls != 0 {
		t.Fatalf("legacy claims = %d, want none", legacy.calls)
	}
}

func TestWorkerClaimControlRejectsMismatchedClaims(t *testing.T) {
	lease := claimTestLeaseFixture("worker-1")
	cases := []struct {
		name      string
		execution ExecutionTask
		task      *model.Task
	}{
		{name: "execution task id mismatch", execution: ExecutionTask{ID: "other", Consumer: "canvas"}, task: &model.Task{ID: "task-1", LeaseOwner: "worker-1"}},
		{name: "execution consumer missing", execution: ExecutionTask{ID: "task-1"}, task: &model.Task{ID: "task-1", LeaseOwner: "worker-1"}},
		{name: "task row missing", execution: ExecutionTask{ID: "task-1", Consumer: "canvas"}},
		{name: "lease owner mismatch", execution: ExecutionTask{ID: "task-1", Consumer: "canvas"}, task: &model.Task{ID: "task-1", LeaseOwner: "worker-2"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			control := &claimTestControl{lease: &lease, execution: testCase.execution}
			store := claimTestStore{}
			if testCase.task != nil {
				store.tasks = map[string]*model.Task{"task-1": testCase.task}
			}
			claim, err := NewWorkerClaim(WorkerClaimOptions{Mode: WorkerClaimModeControl, Control: control, Grants: &claimTestGrants{token: "signed"}, Tasks: store})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := claim.ClaimWorkerTask(context.Background(), "legacy-owner", time.Minute); !errors.Is(err, ErrWorkerClaimMismatch) {
				t.Fatalf("error = %v, want ErrWorkerClaimMismatch", err)
			}
		})
	}
}

func TestWorkerClaimLegacyModeNeverConsultsControl(t *testing.T) {
	legacy := &claimTestLegacy{task: &model.Task{ID: "legacy-1"}}
	claim, err := NewWorkerClaim(WorkerClaimOptions{Mode: WorkerClaimModeLegacy, Legacy: legacy})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := claim.ClaimWorkerTask(context.Background(), "legacy-owner", time.Minute)
	if err != nil || claimed.Task == nil || claimed.Task.ID != "legacy-1" || claimed.Controlled {
		t.Fatalf("claimed = %#v, err = %v", claimed, err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := claim.ClaimWorkerTask(cancelled, "legacy-owner", time.Minute); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled error = %v", err)
	}
	if _, err := claim.ClaimWorkerTask(nil, "legacy-owner", time.Minute); !errors.Is(err, ErrWorkerClaimContext) {
		t.Fatalf("nil context error = %v", err)
	}
	var nilClaim *WorkerClaim
	if _, err := nilClaim.ClaimWorkerTask(context.Background(), "owner", time.Minute); !errors.Is(err, ErrWorkerClaimUnavailable) {
		t.Fatalf("nil claim error = %v", err)
	}
}

func TestWorkerClaimControlRequiresTaskForExecution(t *testing.T) {
	lease := claimTestLeaseFixture("worker-1")
	control := &claimTestControl{lease: &lease, execErr: ErrLeaseNotHeld}
	claim, err := NewWorkerClaim(WorkerClaimOptions{Mode: WorkerClaimModeControl, Control: control, Grants: &claimTestGrants{token: "signed"}, Tasks: claimTestStore{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := claim.ClaimWorkerTask(context.Background(), "legacy-owner", time.Minute); !errors.Is(err, ErrLeaseNotHeld) {
		t.Fatalf("error = %v, want ErrLeaseNotHeld", err)
	}
}
