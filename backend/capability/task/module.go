package task

import (
	"context"
	"fmt"
	"time"

	"bashart/backend/capability/task/admin"
	"bashart/backend/capability/task/api"
	"bashart/backend/capability/task/cancel"
	"bashart/backend/capability/task/delivery"
	"bashart/backend/capability/task/execution"
	"bashart/backend/capability/task/intake"
	"bashart/backend/capability/task/logs"
	"bashart/backend/capability/task/policy"
	"bashart/backend/capability/task/providerquery"
	"bashart/backend/capability/task/recovery"
	"bashart/backend/capability/task/renew"
	"bashart/backend/capability/task/rescue"
	"bashart/backend/capability/task/retry"
	"bashart/backend/capability/task/view"
)

// Module is the task aggregate. It holds only immutable subpackage facades and
// the narrow store port needed by worker-fact queries.
type Module struct {
	store     api.Store
	intake    *intake.T
	execution *execution.T
	cancel    *cancel.T
	renew     *renew.T
	delivery  *delivery.T
	view      *view.T
	retry     *retry.T
	logs      *logs.T
	provider  *providerquery.T
	admin     *admin.T
	policy    *policy.T
	recovery  *recovery.T
	rescue    *rescue.T
}

// New is the only constructor of capability/task.
func New(deps api.Deps) (*Module, error) {
	if deps.Store == nil || deps.Authorizer == nil || deps.CancelAuthorizer == nil || deps.Preparer == nil ||
		deps.Billing == nil || deps.Wake == nil || deps.Sinks == nil {
		return nil, fmt.Errorf("%w: task Store, Authorizer, CancelAuthorizer, Preparer, Billing, Wake and Sinks are required", api.ErrInvalid)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: task Now and NewID are required", api.ErrInvalid)
	}
	policySvc, err := policy.New(policy.Deps{Store: deps.Policy})
	if err != nil {
		return nil, err
	}
	intakeSvc, err := intake.New(intake.Deps{
		Store: deps.Store, Authorizer: deps.Authorizer, Preparer: deps.Preparer,
		Billing: deps.Billing, Wake: deps.Wake, Limits: policySvc, Now: deps.Now, NewID: deps.NewID,
	})
	if err != nil {
		return nil, err
	}
	executionSvc, err := execution.New(execution.Deps{Store: deps.Store, Billing: deps.Billing, Now: deps.Now})
	if err != nil {
		return nil, err
	}
	cancelSvc, err := cancel.New(cancel.Deps{Store: deps.Store, Authorizer: deps.CancelAuthorizer, Now: deps.Now})
	if err != nil {
		return nil, err
	}
	renewSvc, err := renew.New(renew.Deps{Store: deps.Store, Now: deps.Now})
	if err != nil {
		return nil, err
	}
	deliverySvc, err := delivery.New(delivery.Deps{Store: deps.Store, Router: deps.Sinks, Now: deps.Now})
	if err != nil {
		return nil, err
	}
	viewSvc, err := view.New(view.Deps{Store: deps.Store, Billing: deps.Billing})
	if err != nil {
		return nil, err
	}
	retrySvc, err := retry.New(retry.Deps{
		Store: deps.Store, Billing: deps.Billing, Snapshots: viewSvc, Authorizer: deps.CancelAuthorizer,
	})
	if err != nil {
		return nil, err
	}
	logsSvc, err := logs.New(logs.Deps{Store: deps.Store})
	if err != nil {
		return nil, err
	}
	providerSvc, err := providerquery.New(providerquery.Deps{Store: deps.Store})
	if err != nil {
		return nil, err
	}
	adminSvc, err := admin.New(admin.Deps{Reader: deps.Store})
	if err != nil {
		return nil, err
	}
	recoverySvc, err := recovery.New(recovery.Deps{
		Store: deps.Store, Decision: deps.Recovery, Salvage: deps.Salvage, Audit: deps.Audit,
		UpstreamQuery: deps.UpstreamQuery, Order: deps.Billing,
		Now: deps.Now, NewID: deps.NewID,
	})
	if err != nil {
		return nil, err
	}
	rescueSvc, err := rescue.New(rescue.Deps{
		Store: deps.Store, Billing: deps.Billing, Salvage: deps.Salvage,
		Authorizer: deps.CancelAuthorizer, Audit: deps.Audit, Now: deps.Now,
	})
	if err != nil {
		return nil, err
	}
	return &Module{store: deps.Store, intake: intakeSvc, execution: executionSvc, cancel: cancelSvc,
		renew: renewSvc, delivery: deliverySvc, view: viewSvc, retry: retrySvc,
		logs: logsSvc, provider: providerSvc, admin: adminSvc, policy: policySvc,
		recovery: recoverySvc, rescue: rescueSvc}, nil
}

// TypeForCapability is the single task-type naming rule.
func TypeForCapability(capability string) string { return intake.TypeForCapability(capability) }

// SubmitForPrincipal is the single consumer submission gate (TSK-01).
func (m *Module) SubmitForPrincipal(ctx context.Context, principal api.Principal, submission api.Submission) (api.Handle, error) {
	return m.intake.Submit(ctx, principal, submission)
}

// SubmitControlLease is the explicit generic non-billing control lease path.
// The injected preparer must declare the plan unbilled; no billing order is
// created, reserved, settled or refunded.
func (m *Module) SubmitControlLease(ctx context.Context, principal api.Principal, submission api.Submission) (api.Handle, error) {
	return m.intake.SubmitControlLease(ctx, principal, submission)
}

// QuoteTask prices a prospective submission without writing a task or an order.
func (m *Module) QuoteTask(ctx context.Context, principal api.Principal, target api.Target, intent api.Intent) (api.TaskQuote, error) {
	return m.intake.Quote(ctx, principal, target, intent)
}

// Snapshot returns the unified execution + billing + resources + actions view.
func (m *Module) Snapshot(ctx context.Context, principal api.Principal, taskID string) (api.TaskSnapshot, error) {
	return m.view.Snapshot(ctx, principal, taskID)
}

// ListTasks returns one owner-scoped page of the caller's tasks filtered by the
// existing task model (status, target/canvas scope, consumer, type,
// capability, logical model, routed model). A foreign task or another owner's
// row is never visible.
func (m *Module) ListTasks(ctx context.Context, principal api.Principal, query api.TaskListQuery) (api.TaskListPage, error) {
	return m.view.ListTasks(ctx, principal, query)
}

// TaskLogs returns one owner-scoped page of the caller's task run log. A
// foreign or missing task answers ErrNotFound; the read never discloses
// existence and never writes task, lease or billing state.
func (m *Module) TaskLogs(ctx context.Context, principal api.Principal, taskID string, query api.TaskLogQuery) (api.TaskLogPage, error) {
	return m.logs.TaskLogs(ctx, principal, taskID, query)
}

// ProviderQuery returns the read-only provider fact view built from the
// durable task snapshot (provider_request_id, provider_cancel_status, ...).
// It sends no upstream request and mutates nothing; a foreign or missing task
// answers ErrNotFound.
func (m *Module) ProviderQuery(ctx context.Context, principal api.Principal, taskID string) (api.ProviderQuery, error) {
	return m.provider.Query(ctx, principal, taskID)
}

// InFlight lists the caller's non-terminal tasks for one target. Nil error
// with an empty slice is clear, a non-empty slice is occupied and any error
// is unknown (callers must fail closed and never treat it as clear).
func (m *Module) InFlight(ctx context.Context, principal api.Principal, target api.Target) ([]api.TaskSnapshot, error) {
	return m.view.InFlight(ctx, principal, target)
}

// CancelTask is the single authorized cancellation entry. The consuming
// domain's owner fact and identity permission are re-checked on every call;
// the task store applies the compare-and-set state rule.
func (m *Module) CancelTask(ctx context.Context, principal api.Principal, taskID, reason string) (api.Handle, error) {
	return m.cancel.Cancel(ctx, principal, taskID, reason)
}

// RetryTask runs the authorized retry gate for one of the caller's own tasks:
// owner-only snapshot read, live target write re-check and the existing retry
// ceiling against the charge authorized at submission. It never requeues a
// task or moves money; a retry transition is not part of the current task
// state machine.
func (m *Module) RetryTask(ctx context.Context, principal api.Principal, taskID string) (api.RetryAuthorization, error) {
	return m.retry.Retry(ctx, principal, taskID)
}

// RescueMedia re-persists an already-produced task whose result persistence
// failed. It is owner self-service: no billing decision and no regeneration; a
// refunded order or any task whose provider call did not succeed refuses to the
// administrator recovery axis.
func (m *Module) RescueMedia(ctx context.Context, principal api.Principal, taskID string) (api.TaskRescueResult, error) {
	return m.rescue.Rescue(ctx, principal, taskID)
}

// TypeForCapability is the method form used through api.ControlPlane.
func (m *Module) TypeForCapability(capability string) string { return TypeForCapability(capability) }

// ApplyRetryCap fails closed when a retry lacks a recorded authorized cap or a
// valid billing order. It never returns nil merely because a record is absent.
func (m *Module) ApplyRetryCap(ctx context.Context, userID, taskID, orderID string, requestedMicrocredits int64) (int64, error) {
	return m.retry.ApplyRetryCap(ctx, userID, taskID, orderID, requestedMicrocredits)
}

// ClaimScoped claims one task inside the trusted execution scope given by the
// assembly. There is no unscoped claim entry.
func (m *Module) ClaimScoped(ctx context.Context, consumerKind, capability, taskType, workerID string, lease time.Duration) (api.Claim, error) {
	return m.execution.ClaimScoped(ctx, consumerKind, capability, taskType, workerID, lease)
}

// RenewClaimed extends the current lease atomically for the original holder
// and epoch. The returned lease carries CancelRequested for the worker to act
// on; an expired or superseded lease is refused with ErrLeaseLost.
func (m *Module) RenewClaimed(ctx context.Context, lease api.Lease, extend time.Duration) (api.Lease, error) {
	return m.renew.Renew(ctx, lease, extend)
}

// DeliverPending dispatches due terminal-result deliveries through the
// consumer sink table registered by assembly. Unknown consumers fail closed
// and stay inspectable with attempts, last error and delivery state.
func (m *Module) DeliverPending(ctx context.Context, workerID string, limit int) (int, error) {
	return m.delivery.DeliverPending(ctx, workerID, limit)
}

// FenceClaimed validates the binding, epoch, grant and lease. Failure releases
// the lease and returns an error; there is no fenced=false continuation.
func (m *Module) FenceClaimed(ctx context.Context, taskID, workerID string) (api.Lease, error) {
	return m.execution.FenceClaimed(ctx, taskID, workerID)
}

// MarkAccepted records provider acceptance and moves billing to running.
func (m *Module) MarkAccepted(ctx context.Context, lease api.Lease, providerRequestID string) error {
	return m.execution.Apply(ctx, execution.Command{
		Kind: "accepted", TaskID: lease.TaskID, WorkerID: lease.WorkerID, ProviderRequestID: providerRequestID,
	})
}

// CompleteClaimed sends the measured usage to billing and stores the terminal
// succeeded result after re-fencing the lease. It never invents a settled
// amount: billing prices Usage and settles the difference itself.
func (m *Module) CompleteClaimed(ctx context.Context, lease api.Lease, completion api.Completion) error {
	return m.execution.Apply(ctx, execution.Command{
		Kind: "complete", TaskID: lease.TaskID, WorkerID: lease.WorkerID, Completion: completion,
	})
}

// FailClaimed stores a failed/canceled terminal task without settling money.
// The billing order remains in-flight for the 40 minute auto-refund scan.
func (m *Module) FailClaimed(ctx context.Context, lease api.Lease, status, reason string) error {
	if status == "" {
		status = "failed"
	}
	return m.FailClaimedWithEvidence(ctx, lease, api.Completion{Status: status, Error: reason})
}

// FailClaimedWithEvidence stores a failed/canceled terminal task carrying the
// worker's incident facts (provider succeeded, result persistence failed).
// Billing's refund rule consumes those facts through TaskFactForOrder; Task
// itself never refunds.
func (m *Module) FailClaimedWithEvidence(ctx context.Context, lease api.Lease, completion api.Completion) error {
	return m.execution.Apply(ctx, execution.Command{
		Kind: "fail", TaskID: lease.TaskID, WorkerID: lease.WorkerID,
		Completion: completion,
	})
}

// AdminUserTasks is the administrator read axis over one user's tasks. It
// reads only task-owned rows; user existence and roles stay in identity. The
// actor gate lives at the surface, never in this capability.
func (m *Module) AdminUserTasks(ctx context.Context, userID string, query api.AdminTaskQuery) (api.TaskListPage, error) {
	return m.admin.Tasks(ctx, userID, query)
}

// TaskCounts is the platform-wide overview task count axis (H-CHANNEL-18 read
// axis). It reads only task-owned rows; other capabilities' facts stay in their
// own ports. The actor gate lives at the surface, never in this capability.
func (m *Module) TaskCounts(ctx context.Context) (api.AdminTaskCounts, error) {
	return m.admin.Counts(ctx)
}

// QueuedTasks returns one page of the current non-terminal task snapshot,
// global scope, for the overview. It is a real-time snapshot, not a cumulative
// trend series. The actor gate lives at the surface.
func (m *Module) QueuedTasks(ctx context.Context, query api.AdminQueueQuery) (api.TaskListPage, error) {
	return m.admin.QueuedTasks(ctx, query)
}

// TaskFactForOrder returns the durable task evidence billing's refund scanner
// asks for. A missing order has found=false and is not refund evidence.
func (m *Module) TaskFactForOrder(ctx context.Context, orderID string) (status string, mediaRestored, providerSucceeded, resultPersistenceFailed, found bool, err error) {
	return m.store.TaskFactForOrder(ctx, orderID)
}

// AdminRecoverMedia runs one administrator recovery action on a terminal task:
// explicit billing decision, media salvage, requeue and audit. The actor comes
// from the admin gate; the request body never names an actor.
func (m *Module) AdminRecoverMedia(ctx context.Context, actor string, req api.MediaRecoveryRequest) (api.MediaRecoveryResult, error) {
	return m.recovery.AdminRecoverMedia(ctx, actor, req)
}

// RecoverMediaBatch runs one batch of recovery actions with partial success.
func (m *Module) RecoverMediaBatch(ctx context.Context, actor string, req api.MediaRecoveryBatchRequest) (api.MediaRecoveryBatchResult, error) {
	return m.recovery.RecoverMediaBatch(ctx, actor, req)
}

// AdminRecoverMediaByURL runs one recover-by-URL action: the pasted upstream
// media URL is ingested through the assets salvage seam, the refunded order is
// closed by the explicit billing decision, and the task seals succeeded with
// the registered resource. The actor comes from the admin gate.
func (m *Module) AdminRecoverMediaByURL(ctx context.Context, actor string, req api.MediaRecoverByURLRequest) (api.MediaRecoverURLResult, error) {
	return m.recovery.AdminRecoverMediaByURL(ctx, actor, req)
}

// AdminQueryUpstreamTask runs one administrator query-upstream action on a
// failed video task: the frozen identity is looked up on the injected provider
// seam; an upstream success is salvaged back into object storage and sealed
// succeeded, other upstream states are reported as explicit non-recovered
// results. The actor comes from the admin gate.
func (m *Module) AdminQueryUpstreamTask(ctx context.Context, actor string, req api.MediaQueryUpstreamRequest) (api.MediaQueryUpstreamResult, error) {
	return m.recovery.AdminQueryUpstreamTask(ctx, actor, req)
}

var _ api.ControlPlane = (*Module)(nil)
var _ api.AdminUserTaskReader = (*Module)(nil)
var _ api.TaskAdminOverviewReader = (*Module)(nil)
var _ api.TaskPolicyAdmin = (*Module)(nil)
var _ api.MediaRecoveryAdmin = (*Module)(nil)

// GetTaskPolicy reads the task runtime policy document and its revision. A
// nil policy store or a load failure answers the built-in default policy at
// revision 0.
func (m *Module) GetTaskPolicy(ctx context.Context) (api.TaskPolicy, int64, error) {
	return m.policy.Policy(ctx)
}

// SaveTaskPolicy validates, normalizes and persists one task policy document
// under CAS, returning the new revision.
func (m *Module) SaveTaskPolicy(ctx context.Context, actorID string, policy api.TaskPolicy, expectedRevision int64) (int64, error) {
	return m.policy.SavePolicy(ctx, actorID, policy, expectedRevision)
}

// ResetTaskPolicy restores the built-in task policy under CAS.
func (m *Module) ResetTaskPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return m.policy.ResetPolicy(ctx, actorID, expectedRevision)
}

// WorkerConcurrency resolves the effective worker claim-loop concurrency
// from the task policy.
func (m *Module) WorkerConcurrency(ctx context.Context) (int, error) {
	return m.policy.WorkerConcurrency(ctx)
}

// ActiveTaskLimit resolves the per-account queued plus running task ceiling.
func (m *Module) ActiveTaskLimit(ctx context.Context) (int, error) {
	return m.policy.ActiveTaskLimit(ctx)
}

// ExecutionTimeout resolves one task execution wall clock by task type.
func (m *Module) ExecutionTimeout(ctx context.Context, taskType string) (time.Duration, error) {
	return m.policy.ExecutionTimeout(ctx, taskType)
}
