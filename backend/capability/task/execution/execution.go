// axis: task.execution | root: Command

// Package execution runs the fenced worker lifecycle. A claim is useless until
// FenceClaimed succeeds; both FenceClaimed and every later write validate the
// durable binding, the task epoch, the live lease and the control grant.
package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/task/api"
)

type store interface {
	ClaimNext(ctx context.Context, consumerKind, capability, taskType, workerID string, now time.Time, lease time.Duration) (api.Claim, bool, error)
	LoadExecution(ctx context.Context, taskID string) (api.ExecutionTask, error)
	MarkAccepted(ctx context.Context, taskID, workerID, providerRequestID string, epoch int64, now time.Time) error
	FinishTask(ctx context.Context, taskID, workerID string, epoch int64, completion api.Completion, now time.Time) error
	ReleaseLease(ctx context.Context, taskID, workerID string, now time.Time) error
}

type billing interface {
	MarkRunning(ctx context.Context, orderID, providerReqID string) error
	Settle(ctx context.Context, orderID string, usage api.Usage) error
	Order(ctx context.Context, orderID string) (api.Order, error)
}

// Deps is the execution facade's complete dependency statement.
type Deps struct {
	Store   store
	Billing billing
	Now     func() time.Time
}

// T is the execution facade.
type T struct {
	store   store
	billing billing
	now     func() time.Time
}

// Command is the single fenced mutation entry.
type Command struct {
	Kind              string // accepted | complete | fail
	TaskID            string
	WorkerID          string
	ProviderRequestID string
	Completion        api.Completion
}

// New validates the execution dependencies.
func New(deps Deps) (*T, error) {
	if deps.Store == nil || deps.Billing == nil || deps.Now == nil {
		return nil, fmt.Errorf("%w: execution Store, Billing and Now are required", api.ErrInvalid)
	}
	return &T{store: deps.Store, billing: deps.Billing, now: deps.Now}, nil
}

// ClaimScoped atomically claims one bound task inside the assembly-supplied
// execution scope. Unscoped claims do not exist: a worker class can only ever
// see its own consumer queue.
func (t *T) ClaimScoped(ctx context.Context, consumerKind, capability, taskType, workerID string, lease time.Duration) (api.Claim, error) {
	if strings.TrimSpace(consumerKind) == "" {
		return api.Claim{}, fmt.Errorf("%w: a claim scope consumer kind is required", api.ErrInvalid)
	}
	if strings.TrimSpace(workerID) == "" || lease <= 0 {
		return api.Claim{}, fmt.Errorf("%w: worker_id and a positive lease are required", api.ErrInvalid)
	}
	now := t.now().UTC()
	claim, ok, err := t.store.ClaimNext(ctx, consumerKind, capability, taskType, workerID, now, lease)
	if err != nil {
		return api.Claim{}, err
	}
	if !ok {
		return api.Claim{}, api.ErrNoTask
	}
	return claim, nil
}

// FenceClaimed is deliberately (Lease, error), never (Lease, bool, error). Any
// validation failure releases the lease and returns an error so a caller cannot
// continue with fenced=false.
func (t *T) FenceClaimed(ctx context.Context, taskID, workerID string) (api.Lease, error) {
	now := t.now().UTC()
	task, err := t.store.LoadExecution(ctx, taskID)
	if err != nil {
		releaseErr := t.store.ReleaseLease(ctx, taskID, workerID, now)
		if errors.Is(err, api.ErrNotFound) {
			err = fmt.Errorf("%w: task or binding is missing", api.ErrLeaseInvalid)
		}
		if releaseErr != nil {
			return api.Lease{}, errors.Join(err, fmt.Errorf("execution: release lease after fence failure: %w", releaseErr))
		}
		return api.Lease{}, err
	}
	if err := validate(task, workerID, now); err != nil {
		// Release even when this worker no longer owns the row: the conditional
		// store update only clears the matching lease, and never hides the error.
		if releaseErr := t.store.ReleaseLease(ctx, taskID, workerID, now); releaseErr != nil {
			return api.Lease{}, errors.Join(err, fmt.Errorf("execution: release lease after fence failure: %w", releaseErr))
		}
		return api.Lease{}, err
	}
	return leaseOf(task), nil
}

func validate(task api.ExecutionTask, workerID string, now time.Time) error {
	if task.OwnerKind != "user" || strings.TrimSpace(task.UserID) == "" {
		return fmt.Errorf("%w: owner binding is incomplete", api.ErrLeaseInvalid)
	}
	billingBinding := strings.TrimSpace(task.BillingOrderID) != "" || task.Unbilled
	if strings.TrimSpace(task.TargetKind) == "" || strings.TrimSpace(task.TargetID) == "" ||
		strings.TrimSpace(task.ConsumerKind) == "" || !billingBinding {
		return fmt.Errorf("%w: target, consumer or billing binding is incomplete", api.ErrLeaseInvalid)
	}
	if strings.TrimSpace(task.GrantID) == "" || strings.TrimSpace(task.GrantSubject) == "" ||
		task.GrantExpiresAt.IsZero() || !task.GrantExpiresAt.After(now) {
		return fmt.Errorf("%w: control grant is missing or expired", api.ErrLeaseInvalid)
	}
	var capabilities []string
	if err := json.Unmarshal([]byte(task.CapabilitiesJSON), &capabilities); err != nil || len(capabilities) == 0 {
		return fmt.Errorf("%w: control grant capabilities are empty or malformed", api.ErrLeaseInvalid)
	}
	if task.BindingEpoch <= 0 || task.BindingEpoch != task.TaskEpoch {
		return fmt.Errorf("%w: binding epoch does not match the task epoch", api.ErrLeaseLost)
	}
	if task.Status != "running" || strings.TrimSpace(task.LeaseOwner) == "" || task.LeaseOwner != workerID {
		return fmt.Errorf("%w: worker does not own this lease", api.ErrLeaseLost)
	}
	if task.LeaseExpiresAt.IsZero() || !task.LeaseExpiresAt.After(now) {
		return fmt.Errorf("%w: execution lease expired", api.ErrLeaseLost)
	}
	return nil
}

func leaseOf(task api.ExecutionTask) api.Lease {
	return api.Lease{
		TaskID: task.TaskID, WorkerID: task.LeaseOwner, UserID: task.UserID,
		BillingOrderID: task.BillingOrderID, ConsumerKind: task.ConsumerKind,
		TargetKind: task.TargetKind, TargetID: task.TargetID,
		Epoch: task.TaskEpoch, ExpiresAt: task.LeaseExpiresAt, GrantExpiresAt: task.GrantExpiresAt,
		AuthorizedMicrocredits: task.AuthorizedMicrocredits,
		CancelRequested:        !task.CancelRequestedAt.IsZero(),
		ProviderCancelStatus:   task.ProviderCancelStatus,
	}
}

// Apply performs one fenced mutation. It revalidates the lease before every
// state or money movement, so a stale worker cannot observe accepted=true and
// then write a terminal result after another worker reclaimed the task.
func (t *T) Apply(ctx context.Context, command Command) error {
	now := t.now().UTC()
	lease, err := t.FenceClaimed(ctx, command.TaskID, command.WorkerID)
	if err != nil {
		return err
	}
	switch strings.TrimSpace(command.Kind) {
	case "accepted":
		if strings.TrimSpace(command.ProviderRequestID) == "" {
			return fmt.Errorf("%w: provider request id is required", api.ErrInvalid)
		}
		if lease.BillingOrderID != "" {
			if err := t.billing.MarkRunning(ctx, lease.BillingOrderID, command.ProviderRequestID); err != nil {
				return err
			}
		}
		return t.store.MarkAccepted(ctx, command.TaskID, command.WorkerID, command.ProviderRequestID, lease.Epoch, now)

	case "complete":
		completion := command.Completion
		if completion.Status == "" {
			completion.Status = "succeeded"
		}
		if completion.Status != "succeeded" {
			return fmt.Errorf("%w: complete requires status succeeded", api.ErrInvalid)
		}
		usage := completion.Usage
		if usage.InputTokens < 0 || usage.OutputTokens < 0 || usage.CachedTokens < 0 ||
			usage.CacheWriteTokens < 0 || usage.ActualDurationMillis < 0 || usage.Quantity < 0 {
			return fmt.Errorf("%w: usage counters must be non-negative", api.ErrInvalid)
		}
		// An unbilled control lease has no billing order: its terminal write
		// never touches Billing (no reserve, settle or refund exists).
		if lease.BillingOrderID != "" {
			// Billing prices the measured usage against the reserved snapshot and
			// owns any difference refund. Task never sends or injects an amount.
			if err := t.billing.Settle(ctx, lease.BillingOrderID, usage); err != nil {
				// Recovery window: a previous attempt may have settled the order
				// and then lost the task write (process death, expired lease). The
				// order is the money authority: when it is already settled, never
				// settle again and never refund; converge the task to succeeded.
				if order, orderErr := t.billing.Order(ctx, lease.BillingOrderID); orderErr == nil && order.Status == "settled" {
					return t.store.FinishTask(ctx, command.TaskID, command.WorkerID, lease.Epoch, completion, now)
				}
				return err
			}
		}
		return t.store.FinishTask(ctx, command.TaskID, command.WorkerID, lease.Epoch, completion, now)

	case "fail":
		completion := command.Completion
		if completion.Status == "" {
			completion.Status = "failed"
		}
		if completion.Status != "failed" && completion.Status != "canceled" {
			return fmt.Errorf("%w: fail requires failed or canceled status", api.ErrInvalid)
		}
		return t.store.FinishTask(ctx, command.TaskID, command.WorkerID, lease.Epoch, completion, now)

	default:
		return fmt.Errorf("%w: unknown execution command %q", api.ErrInvalid, command.Kind)
	}
}
