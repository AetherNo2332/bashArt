package task

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
)

// WorkerDelivery is the narrow worker-facing control-plane surface used after
// a task is claimed. It fences execution by lease and routes terminal results
// to the consumer sink registered for the binding.
type WorkerDelivery interface {
	TaskForExecution(ctx context.Context, lease ExecutionLease) (ExecutionTask, error)
	Route(ctx context.Context, lease ExecutionLease, envelope ResultEnvelope) error
}

// WorkerBindingRepository is the narrow persistence surface the worker needs
// to fence a claim and deliver its terminal result.
type WorkerBindingRepository interface {
	Task(id string) (*model.Task, error)
	TaskControlBindingForTask(taskID string) (*model.TaskControlBinding, error)
	IsMissing(err error) bool
}

// LeaseFromTask derives an execution lease from the durable task and its
// control binding. A missing or incomplete binding fails closed; callers must
// not fabricate authority from a task row alone.
func LeaseFromTask(task *model.Task, binding *model.TaskControlBinding, now time.Time) (ExecutionLease, error) {
	if task == nil || binding == nil || strings.TrimSpace(task.ID) == "" || binding.TaskID != task.ID {
		return ExecutionLease{}, ErrLeaseBinding
	}
	if strings.TrimSpace(binding.OwnerKind) == "" || strings.TrimSpace(binding.OwnerID) == "" ||
		strings.TrimSpace(binding.TargetKind) == "" || strings.TrimSpace(binding.TargetID) == "" ||
		strings.TrimSpace(binding.GrantID) == "" || binding.Epoch <= 0 || binding.GrantExpiresAt.IsZero() {
		return ExecutionLease{}, ErrLeaseBinding
	}
	if strings.TrimSpace(binding.CapabilitiesJSON) == "" {
		return ExecutionLease{}, ErrLeaseCapabilities
	}
	var capabilities identity.CapabilitySet
	if err := json.Unmarshal([]byte(binding.CapabilitiesJSON), &capabilities); err != nil || !capabilities.Valid() {
		return ExecutionLease{}, ErrLeaseCapabilities
	}
	expiresAt := binding.GrantExpiresAt
	if task.LeaseExpiresAt != nil && !task.LeaseExpiresAt.IsZero() && task.LeaseExpiresAt.Before(expiresAt) {
		expiresAt = *task.LeaseExpiresAt
	}
	lease := ExecutionLease{
		TaskID:       TaskID(task.ID),
		Owner:        identity.OwnerScope{Kind: identity.OwnerKind(binding.OwnerKind), ID: binding.OwnerID},
		WorkerID:     task.LeaseOwner,
		Target:       TargetRef{Kind: identity.ResourceKind(binding.TargetKind), ID: binding.TargetID},
		GrantID:      binding.GrantID,
		Capabilities: capabilities,
		Epoch:        binding.Epoch,
		ExpiresAt:    expiresAt,
	}
	if err := lease.Validate(now); err != nil {
		return ExecutionLease{}, err
	}
	return lease, nil
}

// DeliveryLeaseFromTask derives the lease used to deliver a committed terminal
// result. The worker lease may already be cleared by the terminal write, so
// delivery authority is bounded by the control grant instead of the execution
// lease expiry; the sink still revalidates the binding and grant expiry.
func DeliveryLeaseFromTask(task *model.Task, binding *model.TaskControlBinding, workerID string, now time.Time) (ExecutionLease, error) {
	if task == nil || binding == nil || strings.TrimSpace(workerID) == "" {
		return ExecutionLease{}, ErrLeaseBinding
	}
	copy := *task
	copy.LeaseOwner = workerID
	copy.LeaseExpiresAt = nil
	return LeaseFromTask(&copy, binding, now)
}

// FenceTask derives the lease and verifies that the task row still matches it
// before execution. A nil runtime or a mismatched row fails closed.
func FenceTask(ctx context.Context, runtime WorkerDelivery, task *model.Task, binding *model.TaskControlBinding, now time.Time) (ExecutionLease, error) {
	if runtime == nil {
		return ExecutionLease{}, ErrWorkerRuntimeUnavailable
	}
	lease, err := LeaseFromTask(task, binding, now)
	if err != nil {
		return ExecutionLease{}, err
	}
	if _, err := runtime.TaskForExecution(ctx, lease); err != nil {
		return ExecutionLease{}, err
	}
	return lease, nil
}

// DeliverTerminal routes one committed terminal task to its consumer sink.
// Delivery is only allowed after the terminal state is durable; callers must
// pass the row they re-read after the terminal write.
func DeliverTerminal(ctx context.Context, runtime WorkerDelivery, task *model.Task, lease ExecutionLease, binding *model.TaskControlBinding, now time.Time) error {
	if runtime == nil {
		return ErrWorkerRuntimeUnavailable
	}
	if task == nil || binding == nil {
		return ErrLeaseBinding
	}
	if !IsTerminalStatus(Status(task.Status)) {
		return ErrResultNotTerminal
	}
	if strings.TrimSpace(binding.ConsumerKind) == "" {
		return ErrConsumerRequired
	}
	envelope := ResultEnvelope{
		TaskID:            TaskID(task.ID),
		Consumer:          ConsumerKind(binding.ConsumerKind),
		Result:            ResultRef{Target: lease.Target, Version: binding.ResolutionVersion},
		ResolutionVersion: binding.ResolutionVersion,
		ProducedAt:        now,
	}
	return runtime.Route(ctx, lease, envelope)
}

// FenceClaimed upgrades a legacy claim to a control-plane lease when the task
// has a complete binding. A missing binding keeps the legacy path; any other
// binding error fails closed so a broken authority row is never ignored.
func FenceClaimed(ctx context.Context, runtime WorkerDelivery, repo WorkerBindingRepository, task *model.Task, now time.Time) (ExecutionLease, bool, error) {
	if runtime == nil || repo == nil || task == nil {
		return ExecutionLease{}, false, nil
	}
	binding, err := repo.TaskControlBindingForTask(task.ID)
	if err != nil {
		if repo.IsMissing(err) {
			return ExecutionLease{}, false, nil
		}
		return ExecutionLease{}, false, err
	}
	if binding == nil {
		return ExecutionLease{}, false, nil
	}
	lease, err := FenceTask(ctx, runtime, task, binding, now)
	if err != nil {
		return ExecutionLease{}, false, err
	}
	return lease, true, nil
}

// FinishClaimed delivers a committed terminal result for a fenced task. The
// terminal write is already durable, so delivery failures are joined with the
// terminal error instead of rolling the task back. The consumer that receives
// the result is decided only by the durable binding; this control plane never
// filters delivery by consumer kind.
func FinishClaimed(runtime WorkerDelivery, repo WorkerBindingRepository, task *model.Task, lease ExecutionLease, fenced bool, terminalErr error, logf func(userID, taskID, level, message, payload string) error, now time.Time) error {
	if !fenced || runtime == nil || repo == nil || task == nil {
		return terminalErr
	}
	latest, err := repo.Task(task.ID)
	if err != nil {
		return errors.Join(terminalErr, fmt.Errorf("task: terminal row read failed: %w", err))
	}
	if latest == nil {
		return errors.Join(terminalErr, fmt.Errorf("task: terminal row missing: %w", ErrLeaseBinding))
	}
	if !IsTerminalStatus(Status(latest.Status)) {
		return terminalErr
	}
	binding, err := repo.TaskControlBindingForTask(latest.ID)
	if err != nil {
		return errors.Join(terminalErr, fmt.Errorf("task: control binding read failed: %w", err))
	}
	if binding == nil {
		return errors.Join(terminalErr, fmt.Errorf("task: control binding missing: %w", ErrLeaseBinding))
	}
	deliveryLease, err := DeliveryLeaseFromTask(latest, binding, lease.WorkerID, now)
	if err != nil {
		return errors.Join(terminalErr, fmt.Errorf("task: delivery lease invalid: %w", err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := DeliverTerminal(ctx, runtime, latest, deliveryLease, binding, now); err != nil {
		if logf != nil {
			_ = logf(latest.UserID, latest.ID, "error", "任务结果投递失败", err.Error())
		}
		return errors.Join(terminalErr, fmt.Errorf("task: result delivery failed: %w", err))
	}
	return terminalErr
}
