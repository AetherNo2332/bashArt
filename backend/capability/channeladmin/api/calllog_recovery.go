// axis: channeladmin.call-log-recovery | root: CallLogMediaRecoveryAdmin

package api

import "context"

// ---- Media recovery (administrator manual rescue / re-run) -----------------
//
// The recovery write axis is owned by the task capability; channeladmin only
// forwards an administrator's decision, reads the call log to resolve the task
// and records the admin action. The injected port maps these channeladmin-owned
// DTOs onto the task MediaRecoveryAdmin contract; this package never imports a
// task implementation or table.

// Recovery decision vocabulary. Values mirror the task-owned closed set in
// capability/task/api/contract.go (taskapi.MediaRecoveryDecisionRestoreCharge /
// MediaRecoveryDecisionWaive). The task capability owns the decision invariant;
// channeladmin api/ cannot import another capability's api/ under G2, so the
// two values are mirrored here with the same source.
const (
	// MediaRecoveryDecisionRestoreCharge re-charges the refunded amount before
	// the task is requeued; AmountMicrocredits must be positive.
	MediaRecoveryDecisionRestoreCharge = "restore_charge"
	// MediaRecoveryDecisionWaive forgoes the refunded amount and requeues the
	// task without a new charge; AmountMicrocredits must be zero.
	MediaRecoveryDecisionWaive = "waive"
)

// MaxMediaRecoveryBatchSize caps one batch recovery request. It mirrors
// taskapi.MaxMediaRecoveryBatchSize (the task side owns the batch invariant);
// duplicated here for the same G2 reason as the decision vocabulary above.
const MaxMediaRecoveryBatchSize = 50

// Per-item receipt error codes. These are stable vocabulary strings carried in
// CallLogMediaRecoveryReceipt.Error; the HTTP batch answer stays 200 whether
// items succeed or fail, and the code names the local failure class.
const (
	// ReceiptErrorInvalidRequest names an item whose decision, amount or reason
	// is locally invalid before any port call.
	ReceiptErrorInvalidRequest = "invalid_request"
	// ReceiptErrorCallLogNotFound names an item whose log id resolves to no log.
	ReceiptErrorCallLogNotFound = "call_log_not_found"
	// ReceiptErrorCallLogNoTask names a log that carries no task_id to recover.
	ReceiptErrorCallLogNoTask = "call_log_no_task"
	// ReceiptErrorTaskRecoveryFailed names a failure returned through the task
	// recovery port (or a store read failure) for that item.
	ReceiptErrorTaskRecoveryFailed = "task_recovery_failed"
)

// Audit vocabulary owned by this capability (ruling X3). The recovery/query
// write sites reference these constants instead of bare string literals.
const (
	// AuditTargetTypeCallLog is the audit target type for call-log admin actions.
	AuditTargetTypeCallLog = "call_log"
	// AuditActionRecoverMedia records one single media-recovery action.
	AuditActionRecoverMedia = "channel.call_log.recover_media"
	// AuditActionRecoverMediaBatch records one batch media-recovery action.
	AuditActionRecoverMediaBatch = "channel.call_log.recover_media_batch"
	// AuditActionQueryUpstreamTask records one upstream-task query action.
	AuditActionQueryUpstreamTask = "channel.call_log.query_task"
)

// CallLogMediaRecoveryRequest is one administrator media-recovery action bound
// to one call log. The actor resolves from the admin gate and never travels in
// the body. TaskID is resolved by the module from the stored log and is not a
// wire input. Decision must be restore_charge (AmountMicrocredits positive) or
// waive (AmountMicrocredits zero); Reason is mandatory.
type CallLogMediaRecoveryRequest struct {
	TaskID             string `json:"-"`
	Decision           string `json:"decision"`
	AmountMicrocredits int64  `json:"amount_microcredits,omitempty"`
	Reason             string `json:"reason"`
	IdempotencyKey     string `json:"idempotency_key,omitempty"`
}

// CallLogMediaRecoveryResult is the classified outcome of one recovery action,
// projected onto the admin call-log surface. Replayed mirrors the task side's
// idempotent replay answer; an idempotent replay is still a recorded action.
type CallLogMediaRecoveryResult struct {
	LogID    string `json:"log_id"`
	TaskID   string `json:"task_id,omitempty"`
	OrderID  string `json:"order_id,omitempty"`
	Status   string `json:"status"`
	Replayed bool   `json:"replayed"`
}

// CallLogMediaRecoveryBatchItem is one batch recovery entry addressed by log id.
// The TaskID field is resolved by the module from the stored log; it is not a
// wire input.
type CallLogMediaRecoveryBatchItem struct {
	LogID              string `json:"log_id"`
	TaskID             string `json:"-"`
	Decision           string `json:"decision"`
	AmountMicrocredits int64  `json:"amount_microcredits,omitempty"`
	Reason             string `json:"reason"`
	IdempotencyKey     string `json:"idempotency_key,omitempty"`
}

// CallLogMediaRecoveryBatchRequest carries up to MaxMediaRecoveryBatchSize
// recovery actions; the batch answers partial success with one receipt per item.
type CallLogMediaRecoveryBatchRequest struct {
	Items []CallLogMediaRecoveryBatchItem `json:"items"`
}

// CallLogMediaRecoveryReceipt is one per-item receipt in the batch answer.
// Exactly one of Result and Error is populated; Error holds a ReceiptError*
// stable code. The batch itself still returns 200 with partial success.
type CallLogMediaRecoveryReceipt struct {
	LogID  string                      `json:"log_id"`
	TaskID string                      `json:"task_id,omitempty"`
	Result *CallLogMediaRecoveryResult `json:"result,omitempty"`
	Error  string                      `json:"error,omitempty"`
}

// CallLogMediaRecoveryBatchResult is the partial-success batch answer. Items is
// never nil: an empty batch is an invalid request, not an empty answer.
type CallLogMediaRecoveryBatchResult struct {
	Items []CallLogMediaRecoveryReceipt `json:"items"`
}

// UpstreamTaskQueryRequest is the narrow read seam for re-checking the upstream
// task tied to one call log. ProviderRequestID overrides the stored log value
// when supplied; ChannelID, Model and Capability are logged facts copied from
// the log for the adapter. The other fields are module-resolved and never wire
// inputs.
type UpstreamTaskQueryRequest struct {
	LogID             string `json:"-"`
	TaskID            string `json:"-"`
	ProviderRequestID string `json:"provider_request_id,omitempty"`
	ChannelID         string `json:"-"`
	Model             string `json:"-"`
	Capability        string `json:"-"`
}

// UpstreamTaskQueryResult is the bounded, redacted upstream task snapshot the
// admin query surfaces. It never carries raw upstream request/response bodies or
// credentials; unknown facts stay empty rather than being fabricated.
type UpstreamTaskQueryResult struct {
	TaskID            string `json:"task_id,omitempty"`
	ProviderRequestID string `json:"provider_request_id,omitempty"`
	Status            string `json:"status,omitempty"`
	Stage             string `json:"stage,omitempty"`
	ProviderStatus    string `json:"provider_status,omitempty"`
	PollCount         int    `json:"poll_count,omitempty"`
	Summary           string `json:"summary,omitempty"`
}

// CallLogMediaRecoveryAdmin forwards the administrator media-recovery write to
// the task-owned recovery axis. It is injected by assembly; a nil port fails
// closed (ErrOutboundUnavailable, HTTP 503) instead of opening a direct
// task/billing call.
type CallLogMediaRecoveryAdmin interface {
	RecoverMedia(ctx context.Context, actor string, req CallLogMediaRecoveryRequest) (CallLogMediaRecoveryResult, error)
	RecoverMediaBatch(ctx context.Context, actor string, req CallLogMediaRecoveryBatchRequest) (CallLogMediaRecoveryBatchResult, error)
}

// UpstreamTaskQuerier re-checks the upstream task tied to one call log. It is a
// not-yet-wired seam: the generation/provider upstream query chain is outside
// this round, so assembly leaves it nil and the admin query fails closed with
// ErrOutboundUnavailable. Port errors propagate unchanged; the seam never
// fabricates a default status.
type UpstreamTaskQuerier interface {
	QueryUpstreamTask(ctx context.Context, req UpstreamTaskQueryRequest) (UpstreamTaskQueryResult, error)
}

// CallLogRecoveryAdmin is the narrow write seam served by the admin call-log
// surface. It is satisfied by the Module; assembly injects the concrete module
// through NewCallLogHandler.
type CallLogRecoveryAdmin interface {
	RecoverMedia(ctx context.Context, actor, logID string, req CallLogMediaRecoveryRequest) (CallLogMediaRecoveryResult, error)
	RecoverMediaBatch(ctx context.Context, actor string, req CallLogMediaRecoveryBatchRequest) (CallLogMediaRecoveryBatchResult, error)
	QueryUpstreamTask(ctx context.Context, actor, logID string, req UpstreamTaskQueryRequest) (UpstreamTaskQueryResult, error)
}
