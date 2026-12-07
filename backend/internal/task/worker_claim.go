package task

// Worker claim source: the production worker loop may claim either from the
// legacy polling queue or through the control plane. The switch is explicit
// (per composition root) and fail-closed:
//   - control mode requires a signed task-worker grant on every claim; a
//     missing, blank, or failing grant provider never falls back to the legacy
//     queue.
//   - only a verified "no task available" answer from the control plane may
//     fall through to the legacy queue so an existing mixed backlog drains.
//   - any other control-plane error stops the claim instead of silently
//     reading the legacy table without authority.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

// WorkerClaimMode selects where a worker claim comes from.
type WorkerClaimMode string

const (
	// WorkerClaimModeLegacy drains the legacy polling queue only.
	WorkerClaimModeLegacy WorkerClaimMode = "legacy"
	// WorkerClaimModeControl claims through the control plane and only uses the
	// legacy queue as a mixed-backlog fallback after a verified empty control
	// claim.
	WorkerClaimModeControl WorkerClaimMode = "control"
)

var (
	ErrWorkerClaimMode        = errors.New("task: unknown worker claim mode")
	ErrWorkerClaimUnavailable = errors.New("task: worker claim source is unavailable")
	ErrWorkerClaimMismatch    = errors.New("task: claimed task does not match the execution lease")
	ErrWorkerClaimContext     = errors.New("task: claim context is required")
)

// LegacyTaskClaimer claims one task row from the legacy polling queue. The
// context is forwarded so a pending claim is cancelled with the dispatch loop.
type LegacyTaskClaimer interface {
	ClaimNextTask(ctx context.Context, owner string, leaseDuration time.Duration) (*model.Task, error)
}

// WorkerTaskStore reads the full task row for a lease that was already claimed
// by the control plane. It is a read port only; it never creates or widens
// execution authority.
type WorkerTaskStore interface {
	Task(id string) (*model.Task, error)
}

// WorkerGrantProvider supplies the current signed task-worker grant token.
// Implementations must refresh before expiry and fail closed when the signing
// material is missing.
type WorkerGrantProvider interface {
	WorkerGrantToken(ctx context.Context) (string, error)
}

// ClaimedWorkerTask is the claim result handed to the worker loop. Controlled
// reports that Lease already carries control-plane authority, so the worker
// must not re-derive a lease from the legacy binding path.
type ClaimedWorkerTask struct {
	Task       *model.Task
	Lease      ExecutionLease
	Controlled bool
}

// WorkerClaimOptions wires the claim switch. Mode is mandatory. Control mode
// requires Control, Grants, and Tasks; Legacy is optional and only used as the
// mixed-backlog fallback.
type WorkerClaimOptions struct {
	Mode    WorkerClaimMode
	Control ExecutionControl
	Grants  WorkerGrantProvider
	Tasks   WorkerTaskStore
	Legacy  LegacyTaskClaimer
}

// WorkerClaimSource is the worker-facing claim entry point. Consumers assert
// this interface on the worker runtime; a runtime without it keeps the legacy
// in-process claim path.
type WorkerClaimSource interface {
	ClaimWorkerTask(ctx context.Context, legacyOwner string, legacyLeaseDuration time.Duration) (ClaimedWorkerTask, error)
}

// WorkerClaim is the explicit claim switch.
type WorkerClaim struct {
	mode    WorkerClaimMode
	control ExecutionControl
	grants  WorkerGrantProvider
	tasks   WorkerTaskStore
	legacy  LegacyTaskClaimer
}

// NewWorkerClaim validates the dependencies required by the selected mode. A
// control-mode claim without the control plane, grant provider, or task store
// is a construction error, not a silent legacy fallback.
func NewWorkerClaim(options WorkerClaimOptions) (*WorkerClaim, error) {
	switch options.Mode {
	case WorkerClaimModeLegacy:
		if options.Legacy == nil {
			return nil, ErrWorkerClaimUnavailable
		}
	case WorkerClaimModeControl:
		if options.Control == nil || options.Grants == nil || options.Tasks == nil {
			return nil, ErrWorkerClaimUnavailable
		}
	default:
		return nil, fmt.Errorf("%w: %q", ErrWorkerClaimMode, options.Mode)
	}
	return &WorkerClaim{
		mode:    options.Mode,
		control: options.Control,
		grants:  options.Grants,
		tasks:   options.Tasks,
		legacy:  options.Legacy,
	}, nil
}

// ClaimWorkerTask claims one task according to the configured mode. A nil claim
// with a nil error means the queue is empty.
func (c *WorkerClaim) ClaimWorkerTask(ctx context.Context, legacyOwner string, legacyLeaseDuration time.Duration) (ClaimedWorkerTask, error) {
	if c == nil {
		return ClaimedWorkerTask{}, ErrWorkerClaimUnavailable
	}
	if ctx == nil {
		return ClaimedWorkerTask{}, ErrWorkerClaimContext
	}
	if err := ctx.Err(); err != nil {
		return ClaimedWorkerTask{}, err
	}
	if c.mode == WorkerClaimModeLegacy {
		return c.claimLegacy(ctx, legacyOwner, legacyLeaseDuration)
	}
	return c.claimControl(ctx, legacyOwner, legacyLeaseDuration)
}

func (c *WorkerClaim) claimControl(ctx context.Context, legacyOwner string, legacyLeaseDuration time.Duration) (ClaimedWorkerTask, error) {
	token, err := c.grants.WorkerGrantToken(ctx)
	if err != nil {
		return ClaimedWorkerTask{}, fmt.Errorf("%w: %v", ErrWorkerGrantRequired, err)
	}
	if strings.TrimSpace(token) == "" {
		return ClaimedWorkerTask{}, ErrWorkerGrantRequired
	}
	lease, err := c.control.ClaimNext(ctx, token)
	if err != nil {
		if errors.Is(err, ErrNoTaskAvailable) {
			return c.claimLegacyFallback(ctx, legacyOwner, legacyLeaseDuration)
		}
		return ClaimedWorkerTask{}, err
	}
	if lease == nil {
		return ClaimedWorkerTask{}, ErrWorkerClaimMismatch
	}
	execution, err := c.control.TaskForExecution(ctx, *lease)
	if err != nil {
		return ClaimedWorkerTask{}, err
	}
	if execution.ID != lease.TaskID || strings.TrimSpace(string(execution.Consumer)) == "" {
		return ClaimedWorkerTask{}, ErrWorkerClaimMismatch
	}
	task, err := c.tasks.Task(string(lease.TaskID))
	if err != nil {
		return ClaimedWorkerTask{}, err
	}
	if task == nil || task.ID != string(lease.TaskID) || strings.TrimSpace(task.LeaseOwner) != strings.TrimSpace(lease.WorkerID) {
		return ClaimedWorkerTask{}, ErrWorkerClaimMismatch
	}
	return ClaimedWorkerTask{Task: task, Lease: *lease, Controlled: true}, nil
}

// claimLegacyFallback only runs after the control plane verified that no bound
// task is available. A missing legacy claimer keeps the empty answer.
func (c *WorkerClaim) claimLegacyFallback(ctx context.Context, legacyOwner string, legacyLeaseDuration time.Duration) (ClaimedWorkerTask, error) {
	if c.legacy == nil {
		return ClaimedWorkerTask{}, ErrNoTaskAvailable
	}
	return c.claimLegacy(ctx, legacyOwner, legacyLeaseDuration)
}

func (c *WorkerClaim) claimLegacy(ctx context.Context, legacyOwner string, legacyLeaseDuration time.Duration) (ClaimedWorkerTask, error) {
	task, err := c.legacy.ClaimNextTask(ctx, legacyOwner, legacyLeaseDuration)
	if err != nil || task == nil {
		return ClaimedWorkerTask{}, err
	}
	return ClaimedWorkerTask{Task: task}, nil
}
