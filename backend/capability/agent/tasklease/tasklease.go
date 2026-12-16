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
}

// Scope is one exact (capability, taskType) pair. Only the two values below are
// accepted; Run and model-step leases can never be claimed or renewed as each
// other.
type Scope struct {
	Capability string
	TaskType   string
}

var (
	RunScope       = Scope{Capability: "agent.run", TaskType: "agent_run"}
	ModelStepScope = Scope{Capability: "agent.model_step", TaskType: "agent_model_step"}
)

// Deps is the complete dependency statement.
type Deps struct {
	Tasks Tasks
}

// T is the immutable adapter.
type T struct {
	tasks Tasks
}

// New validates the Task port.
func New(deps Deps) (*T, error) {
	if deps.Tasks == nil {
		return nil, fmt.Errorf("%w: Tasks is required", ErrInvalid)
	}
	return &T{tasks: deps.Tasks}, nil
}

func validScope(scope Scope) bool {
	return scope == RunScope || scope == ModelStepScope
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
func (t *T) Claim(ctx context.Context, scope Scope, workerID string, leaseTTL time.Duration) (api.LeaseGrant, bool, error) {
	if t == nil || strings.TrimSpace(workerID) == "" || leaseTTL <= 0 {
		return api.LeaseGrant{}, false, fmt.Errorf("%w: worker id and a positive lease are required", ErrInvalid)
	}
	if !validScope(scope) {
		return api.LeaseGrant{}, false, fmt.Errorf("%w: unknown agent task scope %q/%q", ErrInvalid, scope.Capability, scope.TaskType)
	}
	claim, err := t.tasks.ClaimScoped(ctx, ConsumerKind, scope.Capability, scope.TaskType, workerID, leaseTTL)
	if err != nil {
		if errors.Is(err, taskapi.ErrNoTask) {
			return api.LeaseGrant{}, false, nil
		}
		return api.LeaseGrant{}, false, err
	}
	// Defensive: ClaimScoped already filters in SQL, but a wrong family must
	// never be accepted as this scope's lease (no cross-family execution).
	if claim.Task.ConsumerKind != ConsumerKind || claim.Task.Capability != scope.Capability || claim.Task.TaskType != scope.TaskType {
		return api.LeaseGrant{}, false, fmt.Errorf("%w: task %s is not in scope %s/%s", taskapi.ErrLeaseInvalid, claim.Task.TaskID, scope.Capability, scope.TaskType)
	}
	grant := grantFromLease(claim.Lease, claim.Task.BusinessRef)
	if grant.WorkerID == "" {
		grant.WorkerID = workerID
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
	return grantFromLease(lease, grant.RunID), nil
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
	return grantFromLease(lease, grant.RunID), nil
}
