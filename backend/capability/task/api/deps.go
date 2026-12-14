package api

import (
	"context"
	"time"
)

// Authorizer is the TargetAuthorizer + control Grant seam. Assembly adapts the
// identity capability into it; the task capability never reimplements owner
// checks or grant signing.
type Authorizer interface {
	Authorize(ctx context.Context, principal Principal, taskID string, target Target, consumerKind, workbenchKind, capability string) (Grant, error)
}

// Preparer is the one preflight seam: generation specification validation,
// logical-model route resolution and billing quotation happen behind it.
type Preparer interface {
	Prepare(ctx context.Context, request PrepareRequest) (Prepared, error)
}

// Orders is the narrow billing order port needed by worker settlement and retries.
type Orders interface {
	Order(ctx context.Context, orderID string) (Order, error)
	MarkRunning(ctx context.Context, orderID, providerReqID string) error
	Settle(ctx context.Context, orderID string, amountMicrocredits int64) error
}

// Wake is the post-commit notification seam. A wake failure never changes the
// durable outcome; the worker still polls the durable task table.
type Wake interface {
	Wake(ctx context.Context, taskID string) error
}

// Store is the persistence port the task module freezes into its composition.
// Store implementations own the single submission transaction and all fenced
// conditional writes.
type Store interface {
	CheckIdempotency(ctx context.Context, keyHash, fingerprint string) (Handle, bool, error)
	Submit(ctx context.Context, draft Draft) (Handle, bool, error)
	ReadTask(ctx context.Context, taskID string) (TaskSnapshot, error)
	ClaimNext(ctx context.Context, workerID string, now time.Time, lease time.Duration) (Claim, bool, error)
	LoadExecution(ctx context.Context, taskID string) (ExecutionTask, error)
	MarkAccepted(ctx context.Context, taskID, workerID, providerRequestID string, epoch int64, now time.Time) error
	FinishTask(ctx context.Context, taskID, workerID string, epoch int64, completion Completion, now time.Time) error
	ReleaseLease(ctx context.Context, taskID, workerID string, now time.Time) error
	LoadRetry(ctx context.Context, userID, taskID string) (maxCharge int64, maxChargeSet, mediaRecovery bool, billingOrderID string, found bool, err error)
	TaskFactForOrder(ctx context.Context, orderID string) (status string, mediaRestored, found bool, err error)
}

// Deps is the complete dependency statement of capability/task. The clock and
// id generator are the only function fields; the rest are narrow ports.
type Deps struct {
	Store      Store
	Authorizer Authorizer
	Preparer   Preparer
	Billing    Orders
	Wake       Wake
	Now        func() time.Time
	NewID      func() (string, error)
}
