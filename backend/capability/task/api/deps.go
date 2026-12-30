package api

import (
	"context"
	"time"

	billingapi "bashart/backend/capability/billing/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// authorizer is the TargetAuthorizer + control TaskControlGrant seam. Assembly adapts the
// identity capability into it; the task capability never reimplements owner
// checks or grant signing. It is reachable through Deps.Authorizer (the api
// export budget is full at 40 names).
type authorizer interface {
	Authorize(ctx context.Context, principal Principal, taskID string, target Target, consumerKind, workbenchKind, capability string) (TaskControlGrant, error)
}

// cancelAuthorizer verifies that the acting principal still owns the task
// target: the consuming domain supplies the owner fact through its resolver
// and identity decides the permission. Control actions (cancellation and the
// retry authorization gate) never trust an owner copied into a request: the
// durable task owner and this fresh check must both agree. capability is the
// identity permission the control asks for (read or write), never the semantic
// task capability.
type cancelAuthorizer interface {
	AuthorizeCancel(ctx context.Context, principal Principal, target Target, consumerKind, capability string) error
}

// preparer is the one preflight seam: generation specification validation,
// logical-model route resolution and billing quotation happen behind it. It is
// reachable through Deps.Preparer.
type preparer interface {
	Prepare(ctx context.Context, request PrepareRequest) (Prepared, error)
}

// Orders is the narrow billing order port needed by intake, worker settlement
// and retries. Reserve owns the transaction that also inserts the task rows:
// it writes the order and its hold, then calls then(tx) before commit. wrote is
// true only when this call created the order and ran then; a replay of the
// same (user, idempotency key) returns the stored order id with wrote=false and
// never calls then.
type Orders interface {
	Reserve(ctx context.Context, request OrderReserveRequest, then func(tx.Tx) error) (orderID string, wrote bool, err error)
	Order(ctx context.Context, orderID string) (billingapi.Order, error)
	MarkRunning(ctx context.Context, orderID, providerReqID string) error
	Settle(ctx context.Context, orderID string, usage Usage) error
}

// RecoveryDecision is the narrow billing seam the recovery axis consumes: the
// two administrator decisions on a refunded order. Each call is idempotent on
// referenceKey; billing remains the single ledger writer and owns the decision
// boundary. The task side passes the recorded amount only as a decision value,
// never recomputes a price. The amount is an int64 microcredit value, the same
// caliber as the other task monetary fields.
type RecoveryDecision interface {
	// RestoreCharge re-charges the refunded amount for an order before the task
	// is requeued.
	RestoreCharge(ctx context.Context, orderID, actor string, amountMicrocredits int64, reason, referenceKey string) error
	// Waive forgoes the refunded amount; the order is marked waived.
	Waive(ctx context.Context, orderID, actor, reason, referenceKey string) error
}

// MediaSalvage is the narrow assets seam the recovery axis consumes: re-seal
// the produced media for the task back into object storage and register the
// resulting resources. Storage location, size and format rules stay in assets.
type MediaSalvage interface {
	Salvage(ctx context.Context, req TaskSalvageRequest) (SalvageResult, error)
}

// UpstreamQuery is the narrow provider read seam the administrator
// query-upstream axis consumes: it looks up one upstream job by the frozen
// task identity. The task capability never opens an upstream HTTP connection
// itself. A nil port fails closed with ErrRecoveryUnavailable. The request /
// result DTOs live in contract.go.
type UpstreamQuery interface {
	QueryTask(ctx context.Context, req UpstreamQueryRequest) (UpstreamQueryResult, error)
}

// wake is the post-commit notification seam. A wake failure never changes the
// durable outcome; the worker still polls the durable task table. It is
// reachable through Deps.Wake.
type wake interface {
	Wake(ctx context.Context, taskID string) error
}

// sinkRouter is the terminal-result delivery seam. Assembly registers the
// consumer sinks; an unknown consumer fails closed. It is reachable through
// Deps.Sinks.
type sinkRouter interface {
	Deliver(ctx context.Context, consumer, taskID string, completion Completion) error
}

// AuditSink is the governance audit seam. AppendTx appends one entry inside the
// caller's open transaction; Append records one entry outside a transaction
// (the recover-by-URL failure path has no open caller tx). capability/audit.Module
// satisfies both.
type AuditSink interface {
	AppendTx(ctx context.Context, txn tx.Tx, entry auditmodel.Entry) error
	Append(ctx context.Context, entry auditmodel.Entry) error
}

// Store is the persistence port the task module freezes into its composition.
// Store implementations own all fenced conditional writes. InsertSubmitted
// executes inside the caller's billing transaction through txn and never opens,
// commits or rolls back a transaction itself.
type Store interface {
	CheckIdempotency(ctx context.Context, keyHash, fingerprint string) (Handle, bool, error)
	InsertSubmitted(ctx context.Context, txn tx.Tx, draft Draft) error
	InsertControlTask(ctx context.Context, draft Draft) error
	ReadTask(ctx context.Context, taskID string) (TaskSnapshot, error)
	ClaimNext(ctx context.Context, consumerKind, capability, taskType, workerID string, now time.Time, lease time.Duration) (Claim, bool, error)
	LoadExecution(ctx context.Context, taskID string) (ExecutionTask, error)
	RenewLease(ctx context.Context, taskID, workerID string, epoch int64, now time.Time, extend time.Duration) (Lease, error)
	MarkAccepted(ctx context.Context, taskID, workerID, providerRequestID string, epoch int64, now time.Time) error
	FinishTask(ctx context.Context, taskID, workerID string, epoch int64, completion Completion, now time.Time) error
	ReleaseLease(ctx context.Context, taskID, workerID string, now time.Time) error
	FinishCanceled(ctx context.Context, taskID string, epoch int64, fromStatus, actor, reason string, now time.Time) (bool, error)
	RequestCancel(ctx context.Context, taskID string, epoch int64, actor, reason string, providerAccepted bool, now time.Time) (bool, error)
	// ListInFlightByTarget returns every non-terminal (queued/running) task of
	// one owner for one target. There is no page: an empty slice is clear, a
	// non-empty slice is occupied, and any error is unknown (callers must not
	// treat an error as clear).
	ListInFlightByTarget(ctx context.Context, userID, targetKind, targetID string) ([]TaskSnapshot, error)
	// ActiveCount returns how many of one owner's tasks are non-terminal
	// (queued or running). It is the only occupancy read of the per-account
	// submission ceiling (active_task_limit). Unbilled control-lease tasks are
	// excluded: agent.run control work is limited by the agent scheduler, never
	// by the per-account generation ceiling. An error is unknown and the caller
	// must not treat it as zero.
	ActiveCount(ctx context.Context, userID string) (int, error)
	// ListTasks returns one page of one owner's tasks matching the normalized
	// query plus the total match count for that owner. The store scopes every
	// row by userID, never trusts an owner from the query and returns an empty,
	// non-nil Items slice on an empty page.
	ListTasks(ctx context.Context, userID string, query TaskListQuery) (TaskListPage, error)
	// AdminTaskCounts returns the platform-wide status buckets of generation
	// tasks for the admin overview. Unbilled control-lease tasks are excluded
	// the same way ActiveCount excludes them. The read joins no other
	// capability's table and writes nothing.
	AdminTaskCounts(ctx context.Context) (AdminTaskCounts, error)
	// ListQueuedTasks returns one page of the current non-terminal
	// (queued/running) tasks, global scope, oldest first, plus the total
	// non-terminal count. It excludes unbilled control leases the same way
	// ActiveCount does; there is no owner predicate here.
	ListQueuedTasks(ctx context.Context, query AdminQueueQuery) (TaskListPage, error)
	// ListTaskLogs returns one page of one task's durable run log, newest
	// first with the stable id tie-breaker, plus the total row count for that
	// task. Like ReadTask it is not owner-scoped: the capability's log facade
	// verifies the authenticated principal owns the task before calling it and
	// never exposes another owner's rows.
	ListTaskLogs(ctx context.Context, taskID string, query TaskLogQuery) (TaskLogPage, error)
	LoadRetry(ctx context.Context, userID, taskID string) (maxCharge int64, maxChargeSet, mediaRecovery bool, billingOrderID string, found bool, err error)
	GetRetryRequest(ctx context.Context, taskID, idempotencyKey string) (RequeueResult, bool, error)
	RequeueTx(ctx context.Context, txn tx.Tx, draft RequeueDraft) (RequeueResult, error)
	RequeueTask(ctx context.Context, draft RequeueDraft) (RequeueResult, error)
	ListAttempts(ctx context.Context, taskID string) ([]AttemptRecord, error)
	TaskFactForOrder(ctx context.Context, orderID string) (status string, mediaRestored, providerSucceeded, resultPersistenceFailed, found bool, err error)
	// LoadRescueFacts reads the owner-scoped rescue eligibility projection: the
	// terminal status, billing order id, target identity, the provider-succeeded
	// / result-persistence-failed evidence, the persisted manual-attempt
	// checkpoint and the registered produced resources. found is false when no
	// row belongs to this owner.
	LoadRescueFacts(ctx context.Context, userID, taskID string) (RescueFacts, bool, error)
	// SaveRescueCheckpoint persists the manual-attempt gate checkpoint on the
	// owner's own task row. The guarded update never touches another owner's row.
	SaveRescueCheckpoint(ctx context.Context, userID, taskID, checkpointJSON string, now time.Time) error
	// Durable terminal-result delivery: a terminal write enqueues the task in
	// the same transaction; dispatchers claim due rows with a lease, then mark
	// them delivered or record a retryable failure.
	ListDueDeliveries(ctx context.Context, now time.Time, limit int) ([]TaskSnapshot, error)
	ClaimDelivery(ctx context.Context, taskID, workerID string, now time.Time, lease time.Duration) (bool, error)
	MarkDelivered(ctx context.Context, taskID, workerID string, now time.Time) (bool, error)
	RecordDeliveryFailure(ctx context.Context, taskID, workerID, state, lastError string, next, now time.Time) (bool, error)
	// LoadRecoveryRequest returns one persisted recovery request by its key hash.
	LoadRecoveryRequest(ctx context.Context, keyHash string) (RecoveryRecord, bool, error)
	// InsertRecoveryPending persists a fresh recovery request as pending.
	// conflict is true when the unique key hash already existed; the caller
	// replays or reports a fingerprint conflict instead of duplicating it.
	InsertRecoveryPending(ctx context.Context, rec RecoveryRecord) (conflict bool, err error)
	// MarkRecoveryRecovered records the durable recovered outcome and its result.
	MarkRecoveryRecovered(ctx context.Context, keyHash, resultJSON string, now time.Time) error
	// MarkRecoveryFailed records the recovery failure so a later retry under the
	// same idempotency key does not repeat the billing decision.
	MarkRecoveryFailed(ctx context.Context, keyHash, errText string, now time.Time) error
	// RequeueForRecovery moves a terminal failed/canceled task back to queued
	// under a fresh epoch, resets lease and delivery state, and runs then(txn)
	// inside the same transaction (audit write). moved is false when the task
	// state was not recoverable.
	RequeueForRecovery(ctx context.Context, taskID, actor string, now time.Time, then func(tx.Tx) error) (bool, error)
	// CompleteRecovered seals a terminal failed/canceled task as succeeded with
	// the registered salvaged resource. The guarded UPDATE migrates only
	// failed/canceled rows; moved is false when a concurrent recovery or worker
	// claimed the task first. then runs inside the same transaction (audit
	// write).
	CompleteRecovered(ctx context.Context, taskID, actor string, resource TaskResource, now time.Time, then func(tx.Tx) error) (bool, error)
	// ClaimRecovery takes the administrator query-upstream recovery lease on a
	// failed task. The guarded UPDATE migrates only failed rows whose previous
	// recovery lease is free or expired; claimed is false when a concurrent
	// recovery holds the lease or the task moved out of failed. It reuses the
	// existing worker lease columns; the worker claim only touches queued/running
	// rows, so the two leases never collide.
	ClaimRecovery(ctx context.Context, taskID, owner string, now time.Time, lease time.Duration) (bool, error)
	// ReleaseRecoveryLease clears the recovery lease only while owner still
	// holds it; a stale or foreign owner leaves the lease untouched.
	ReleaseRecoveryLease(ctx context.Context, taskID, owner string) error
}

// PolicyStore is the persistence slice for the task runtime policy
// document (api.KeyTaskPolicy). The adapter is assembled by assembly over the
// policysettings typed settings key; this capability never imports that
// sibling implementation (R2). A nil store, or a load failure, falls back to
// the built-in default policy.
type PolicyStore interface {
	Load(ctx context.Context) (TaskPolicy, int64, error)
	Save(ctx context.Context, actorID string, policy TaskPolicy, expectedRevision int64) (int64, error)
	Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}

// Deps is the complete dependency statement of capability/task. The clock and
// id generator are the only function fields; the rest are narrow ports.
// retryPreparer is the single-transaction billing seam used by RequeueTask.
type retryPreparer interface {
	PrepareRetry(ctx context.Context, orderID, taskID, idempotencyKey string, then func(tx.Tx) error) error
}

type Deps struct {
	Store            Store
	Policy           PolicyStore
	Authorizer       authorizer
	CancelAuthorizer cancelAuthorizer
	Preparer         preparer
	Billing          Orders
	RetryPreparer    retryPreparer
	Wake             wake
	Sinks            sinkRouter
	Recovery         RecoveryDecision
	Salvage          MediaSalvage
	Audit            AuditSink
	UpstreamQuery    UpstreamQuery
	Now              func() time.Time
	NewID            func() (string, error)
}
