// Package tasklease is the real consumer adapter from capability/task's frozen
// scoped worker lease API to capability/agent's LeaseGrant vocabulary. It never
// opens a task table and never implements a lease itself: claim, renew and
// fence all go through the Task api. The two task families are mutually
// exclusive: agent.run (Run control lease) and agent.model_step (per-model-step
// billing task); a worker claims one exact scope at a time.
package tasklease

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/agent/api"
	taskapi "bashart/backend/capability/task/api"
)

// ConsumerKind is the single Task consumerKind of the Agent runtime.
const ConsumerKind = "agent"

// ErrInvalid is the classified adapter input/dependency failure.
var ErrInvalid = errors.New("agent/tasklease: invalid request")

// Tasks is the narrow consumer port: it is structurally satisfied by
// *capability/task.Module and contains no task-table access.
type Tasks interface {
	ClaimScoped(ctx context.Context, consumerKind, capability, taskType, workerID string, lease time.Duration) (taskapi.Claim, error)
	RenewClaimed(ctx context.Context, lease taskapi.Lease, extend time.Duration) (taskapi.Lease, error)
	FenceClaimed(ctx context.Context, taskID, workerID string) (taskapi.Lease, error)
	CompleteClaimed(ctx context.Context, lease taskapi.Lease, completion taskapi.Completion) error
	FailClaimed(ctx context.Context, lease taskapi.Lease, status, reason string) error
}

// The two mutually exclusive Agent task capabilities. The Task task-type is
// derived deterministically ("." -> "_"); Run and model-step leases can never
// be claimed or renewed as each other.
const (
	CapabilityRun       = "agent.run"
	CapabilityModelStep = "agent.model_step"
)

// Deps is the complete dependency statement.
type Deps struct {
	Tasks Tasks
	// Authorize is the trusted subject/target gate supplied by assembly from
	// identity's public contracts: it must mint the current principal for
	// userID (active account) and run TargetAuthorizer.Authorize for the
	// durable target binding. It is called before every claimed/renewed/fenced
	// lease is handed to the worker; a nil gate refuses construction.
	Authorize func(ctx context.Context, userID, targetKind, targetID string) error
}

// T is the immutable adapter.
type T struct {
	tasks     Tasks
	authorize func(ctx context.Context, userID, targetKind, targetID string) error
}

// New validates the Task port.
func New(deps Deps) (*T, error) {
	if deps.Tasks == nil {
		return nil, fmt.Errorf("%w: Tasks is required", ErrInvalid)
	}
	if deps.Authorize == nil {
		return nil, fmt.Errorf("%w: Authorize is required", ErrInvalid)
	}
	return &T{tasks: deps.Tasks, authorize: deps.Authorize}, nil
}

func (t *T) verified(ctx context.Context, userID, targetKind, targetID string) error {
	if err := t.authorize(ctx, userID, targetKind, targetID); err != nil {
		return fmt.Errorf("%w: subject or target authorization: %v", taskapi.ErrDenied, err)
	}
	return nil
}

func taskTypeFor(capability string) string {
	switch capability {
	case CapabilityRun:
		return "agent_run"
	case CapabilityModelStep:
		return "agent_model_step"
	}
	return ""
}

func grantFromLease(lease taskapi.Lease, runID string) api.LeaseGrant {
	return api.LeaseGrant{
		RunID:                  runID,
		LeaseID:                lease.TaskID,
		Fence:                  lease.Epoch,
		WorkerID:               lease.WorkerID,
		UserID:                 lease.UserID,
		ExpiresAt:              lease.ExpiresAt,
		GrantExpiresAt:         lease.GrantExpiresAt,
		AuthorizedMicrocredits: lease.AuthorizedMicrocredits,
		CancelRequested:        lease.CancelRequested,
		ProviderCancelStatus:   lease.ProviderCancelStatus,
	}
}

// Claim claims one task inside exactly the requested agent family. It maps
// Lease.TaskID -> LeaseID, Lease.Epoch -> Fence and the task BusinessRef -> RunID.
// task.ErrNoTask is the normal "nothing claimable" answer (found=false, nil).
func (t *T) Claim(ctx context.Context, capability, workerID string, leaseTTL time.Duration) (api.LeaseGrant, bool, error) {
	if t == nil || strings.TrimSpace(workerID) == "" || leaseTTL <= 0 {
		return api.LeaseGrant{}, false, fmt.Errorf("%w: worker id and a positive lease are required", ErrInvalid)
	}
	taskType := taskTypeFor(capability)
	if taskType == "" {
		return api.LeaseGrant{}, false, fmt.Errorf("%w: unknown agent task capability %q", ErrInvalid, capability)
	}
	claim, err := t.tasks.ClaimScoped(ctx, ConsumerKind, capability, taskType, workerID, leaseTTL)
	if err != nil {
		if errors.Is(err, taskapi.ErrNoTask) {
			return api.LeaseGrant{}, false, nil
		}
		return api.LeaseGrant{}, false, err
	}
	// Defensive: ClaimScoped already filters in SQL, but a wrong family must
	// never be accepted as this scope's lease (no cross-family execution).
	if claim.Task.ConsumerKind != ConsumerKind || claim.Task.Capability != capability || claim.Task.TaskType != taskType {
		return api.LeaseGrant{}, false, fmt.Errorf("%w: task %s is not in scope %s/%s", taskapi.ErrLeaseInvalid, claim.Task.TaskID, capability, taskType)
	}
	grant := grantFromLease(claim.Lease, claim.Task.BusinessRef)
	if grant.WorkerID == "" {
		grant.WorkerID = workerID
	}
	if err := t.verified(ctx, claim.Lease.UserID, claim.Task.TargetKind, claim.Task.TargetID); err != nil {
		return api.LeaseGrant{}, false, err
	}
	return grant, true, nil
}

// Renew extends the claimed lease by Task's fenced renewal. CancelRequested is
// copied from the returned Task lease; the caller must stop (and never
// refund/re-dispatch on its own) when it is true. A stale epoch or expired
// lease surfaces Task's error (errors.Is task.ErrLeaseLost).
func (t *T) Renew(ctx context.Context, grant api.LeaseGrant, extend time.Duration) (api.LeaseGrant, error) {
	if t == nil || strings.TrimSpace(grant.LeaseID) == "" || strings.TrimSpace(grant.WorkerID) == "" || grant.Fence <= 0 || extend <= 0 {
		return api.LeaseGrant{}, fmt.Errorf("%w: lease id, worker, fence and a positive extension are required", ErrInvalid)
	}
	lease, err := t.tasks.RenewClaimed(ctx, taskapi.Lease{
		TaskID: grant.LeaseID, WorkerID: grant.WorkerID, Epoch: grant.Fence,
	}, extend)
	if err != nil {
		return api.LeaseGrant{}, err
	}
	if err := t.verified(ctx, lease.UserID, lease.TargetKind, lease.TargetID); err != nil {
		return api.LeaseGrant{}, err
	}
	return grantFromLease(lease, grant.RunID), nil
}

// Finish releases the control Task lease once a run reaches a terminal state.
// It only completes/fails an already claimed lease through the Task api, with
// the same epoch fence the worker presented; a superseded lease is rejected by
// Task (task.ErrLeaseLost). Terminal run statuses map directly: succeeded ->
// CompleteClaimed, failed/canceled -> FailClaimed (control tasks are unbilled,
// so no money is settled or refunded here).
func (t *T) Finish(ctx context.Context, grant api.LeaseGrant, status, reason string) error {
	if t == nil || strings.TrimSpace(grant.LeaseID) == "" || strings.TrimSpace(grant.WorkerID) == "" || grant.Fence <= 0 {
		return fmt.Errorf("%w: lease id, worker and fence are required", ErrInvalid)
	}
	lease := taskapi.Lease{TaskID: grant.LeaseID, WorkerID: grant.WorkerID, Epoch: grant.Fence}
	switch status {
	case "succeeded":
		return t.tasks.CompleteClaimed(ctx, lease, taskapi.Completion{Status: "succeeded"})
	case "failed", "canceled":
		if strings.TrimSpace(reason) == "" {
			reason = status
		}
		return t.tasks.FailClaimed(ctx, lease, status, reason)
	}
	return fmt.Errorf("%w: unsupported finish status %q", ErrInvalid, status)
}

// IsAlreadyReleased reports whether a Finish error means the control Task is
// no longer held by the presented lease: it is already terminal, the lease was
// superseded by another epoch, or the binding no longer matches. Callers may
// treat that release as converged. Every other Finish error is a failed
// release and must stay retryable until the Task converges.
func IsAlreadyReleased(err error) bool {
	return errors.Is(err, taskapi.ErrLeaseLost) || errors.Is(err, taskapi.ErrLeaseInvalid) || errors.Is(err, taskapi.ErrConflict)
}

// Fence re-validates the execution subject/binding after claim. Only the same
// worker holding the same epoch can pass; a superseded lease is rejected.
func (t *T) Fence(ctx context.Context, grant api.LeaseGrant) (api.LeaseGrant, error) {
	if t == nil || strings.TrimSpace(grant.LeaseID) == "" || strings.TrimSpace(grant.WorkerID) == "" || grant.Fence <= 0 {
		return api.LeaseGrant{}, fmt.Errorf("%w: lease id, worker and fence are required", ErrInvalid)
	}
	lease, err := t.tasks.FenceClaimed(ctx, grant.LeaseID, grant.WorkerID)
	if err != nil {
		return api.LeaseGrant{}, err
	}
	if lease.Epoch != grant.Fence {
		return api.LeaseGrant{}, fmt.Errorf("%w: fenced epoch %d does not match presented epoch %d", taskapi.ErrLeaseInvalid, lease.Epoch, grant.Fence)
	}
	if err := t.verified(ctx, lease.UserID, lease.TargetKind, lease.TargetID); err != nil {
		return api.LeaseGrant{}, err
	}
	return grantFromLease(lease, grant.RunID), nil
}
