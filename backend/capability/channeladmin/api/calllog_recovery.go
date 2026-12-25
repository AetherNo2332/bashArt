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
//
// The decision vocabulary (restore_charge / waive) and the batch-size cap are
// owned by capability/task/api. G2 keeps a capability api/ contract out of other
// capability api/ packages, so this package does not re-declare them; the
// module seam references the taskapi constants directly.

// Per-item receipt error codes. These are stable vocabulary strings carried in
// CallLogMediaRecoveryReceipt.Error; the HTTP batch answer stays 200 whether
// items succeed or fail, and the code names the local failure class.
//
// Vocabulary is frontend-aligned: the admin UI maps these fixed codes to its
// localized receipt states. Mapping from the task side (taskapi.RecoveryErrorCode*
// sentinels and receipt codes) lives in the module, not in the adapter:
//
//   - recovery_conflict: a task-side state conflict or idempotency conflict.
//   - invalid_request: the request is locally invalid, or the task side rejects
//     it as an invalid request (including a refunded task missing its explicit
//     billing decision).
//   - call_log_not_found / call_log_no_task: a local resolution failure (the
//     log id resolves to no log, or the log carries no task_id to recover).
//   - task_recovery_failed: any other task-side failure, including unavailable,
//     upstream not_found, not_found or an empty/unrecognized code.
const (
	// ReceiptErrorInvalidRequest names an item whose decision, amount or reason
	// is locally invalid before any port call, or which the task side rejects as
	// an invalid request.
	ReceiptErrorInvalidRequest = "invalid_request"
	// ReceiptErrorCallLogNotFound names an item whose log id resolves to no log.
	ReceiptErrorCallLogNotFound = "call_log_not_found"
	// ReceiptErrorCallLogNoTask names a log that carries no task_id to recover.
	ReceiptErrorCallLogNoTask = "call_log_no_task"
	// ReceiptErrorRecoveryConflict names an item rejected by a task-side state
	// conflict or idempotency conflict.
	ReceiptErrorRecoveryConflict = "recovery_conflict"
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
	// AuditActionRecoverURL records one single recover-by-URL action.
	AuditActionRecoverURL = "channel.call_log.recover_url"
	// AuditActionQueryUpstreamTask records one upstream-task query action.
	AuditActionQueryUpstreamTask = "channel.call_log.query_task"
	// AuditActionQueryUpstreamTaskBatch records one batch upstream-task query action.
	AuditActionQueryUpstreamTaskBatch = "channel.call_log.query_task_batch"
)

// Audit outcomes for the upstream-task query axis. Every AdminQueryUpstreamTask
// attempt records one entry carrying one of these outcomes in metadata; the
// success outcome mirrors foundation/audit.ResultSuccess.
const (
	// AuditOutcomeSuccess marks a successful upstream-task query.
	AuditOutcomeSuccess = "success"
	// AuditOutcomeInvalidRequest marks a local validation failure: missing log
	// id, or a log with no stored task_id (even if a provider_request_id was given).
	AuditOutcomeInvalidRequest = "invalid_request"
	// AuditOutcomeUnavailable marks the query seam being unwired (fail closed).
	AuditOutcomeUnavailable = "unavailable"
	// AuditOutcomeNotFound marks the referenced call log not being found.
	AuditOutcomeNotFound = "not_found"
	// AuditOutcomeStoreError marks a store read failure other than not-found.
	AuditOutcomeStoreError = "store_error"
	// AuditOutcomeUpstreamError marks the query port returning an error.
	AuditOutcomeUpstreamError = "upstream_error"
)

// CallLogMediaRecoveryRequest is one administrator media-recovery action bound
// to one call log. The actor resolves from the admin gate and never travels in
// the body. TaskID is resolved by the module from the stored log and is not a
// wire input. Decision must be one of the task-owned recovery decisions
// (restore_charge, AmountMicrocredits positive; or waive, AmountMicrocredits
// zero); Reason is mandatory.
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

// CallLogRecoverByURLRequest is one administrator recover-by-URL action bound to
// one call log. The actor resolves from the admin gate and never travels in the
// body; TaskID is resolved by the module from the stored log and is not a wire
// input. SourceURL is the upstream media URL handed to the task salvage seam;
// ProviderRequestID is optional collaborator context carried to the port and
// audit. Decision must be restore_charge (AmountMicrocredits positive) or waive
// (AmountMicrocredits zero); Reason is mandatory.
type CallLogRecoverByURLRequest struct {
	TaskID             string `json:"-"`
	ProviderRequestID  string `json:"provider_request_id,omitempty"`
	SourceURL          string `json:"url"`
	Decision           string `json:"decision"`
	AmountMicrocredits int64  `json:"amount_microcredits,omitempty"`
	Reason             string `json:"reason"`
	IdempotencyKey     string `json:"idempotency_key,omitempty"`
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

// CallLogMediaRecoveryBatchRequest carries up to the task-owned batch-size cap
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

// CallLogQueryUpstreamResource is one produced media fact the task recovery axis
// resolved back onto object storage. Only identity/kind/role/name ride along;
// no URL, credential or raw upstream body is projected.
type CallLogQueryUpstreamResource struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Role string `json:"role,omitempty"`
	Name string `json:"name,omitempty"`
}

// CallLogQueryUpstreamRequest is one administrator query-upstream action bound
// to one call log. TaskID is resolved by the module from the stored log and
// never comes from the body; ProviderRequestID is audit/echo context only and
// is not handed to the task axis (the task side resolves it from its own
// store). Decision / AmountMicrocredits / Reason / IdempotencyKey are carried
// only when the task's billing order was refunded; the task axis refuses a
// decision on a non-refunded order. The actor never travels in the body.
type CallLogQueryUpstreamRequest struct {
	LogID              string `json:"-"`
	TaskID             string `json:"-"`
	ProviderRequestID  string `json:"provider_request_id,omitempty"`
	Decision           string `json:"decision,omitempty"`
	AmountMicrocredits int64  `json:"amount_microcredits,omitempty"`
	Reason             string `json:"reason,omitempty"`
	IdempotencyKey     string `json:"idempotency_key,omitempty"`
}

// CallLogQueryUpstreamResult is the classified outcome of one query-upstream
// action. Status mirrors the durable task status; ProviderStatus mirrors the
// normalized upstream job status (pending/processing/succeeded/failed/cancelled/
// not_found; not_found is the explicit conclusion that the upstream record no
// longer exists, not a dependency failure); Recovered is true when this call
// sealed the task succeeded; Replayed is true when an idempotency record or an
// already succeeded task answered without a second query or salvage. It never
// carries raw upstream request/response bodies or credentials; unknown facts
// stay empty rather than being fabricated.
type CallLogQueryUpstreamResult struct {
	TaskID            string                        `json:"task_id,omitempty"`
	OrderID           string                        `json:"order_id,omitempty"`
	ProviderRequestID string                        `json:"provider_request_id,omitempty"`
	Status            string                        `json:"status,omitempty"`
	ProviderStatus    string                        `json:"provider_status,omitempty"`
	Recovered         bool                          `json:"recovered"`
	Replayed          bool                          `json:"replayed,omitempty"`
	Resource          *CallLogQueryUpstreamResource `json:"resource,omitempty"`
}

// CallLogQueryTaskBatchItem is one per-item query-upstream entry. The TaskID
// field is module-resolved and never a wire input.
type CallLogQueryTaskBatchItem struct {
	LogID              string `json:"log_id"`
	ProviderRequestID  string `json:"provider_request_id,omitempty"`
	Decision           string `json:"decision,omitempty"`
	AmountMicrocredits int64  `json:"amount_microcredits,omitempty"`
	Reason             string `json:"reason,omitempty"`
	IdempotencyKey     string `json:"idempotency_key,omitempty"`
}

// CallLogQueryTaskBatchRequest carries up to MaxMediaRecoveryBatchSize
// query-upstream actions; the batch answers partial success with one receipt
// per item.
type CallLogQueryTaskBatchRequest struct {
	Items []CallLogQueryTaskBatchItem `json:"items"`
}

// CallLogQueryTaskBatchReceipt is one per-item receipt in the batch answer.
// Exactly one of Result and Error is populated; Error holds a ReceiptError*
// classified code when that item failed. The batch itself still returns 200
// with partial success.
type CallLogQueryTaskBatchReceipt struct {
	LogID  string                      `json:"log_id"`
	TaskID string                      `json:"task_id,omitempty"`
	Result *CallLogQueryUpstreamResult `json:"result,omitempty"`
	Error  string                      `json:"error,omitempty"`
}

// CallLogQueryTaskBatchResult is the partial-success batch answer. Items is
// never nil (an empty batch is an invalid request, not an empty answer).
type CallLogQueryTaskBatchResult struct {
	Items []CallLogQueryTaskBatchReceipt `json:"items"`
}

// CallLogMediaRecoveryAdmin forwards the administrator media-recovery write to
// the task-owned recovery axis. It is injected by assembly; a nil port fails
// closed (ErrOutboundUnavailable, HTTP 503) instead of opening a direct
// task/billing call. Per-item failures: the adapter preserves the taskapi
// error identity (errors.Is still resolves to the task sentinel) and copies the
// task receipt code verbatim into the receipt; the channeladmin module maps
// that sentinel/code onto the ReceiptError* vocabulary above.
type CallLogMediaRecoveryAdmin interface {
	RecoverMedia(ctx context.Context, actor string, req CallLogMediaRecoveryRequest) (CallLogMediaRecoveryResult, error)
	RecoverMediaBatch(ctx context.Context, actor string, req CallLogMediaRecoveryBatchRequest) (CallLogMediaRecoveryBatchResult, error)
	RecoverMediaByURL(ctx context.Context, actor string, req CallLogRecoverByURLRequest) (CallLogMediaRecoveryResult, error)
	AdminQueryUpstreamTask(ctx context.Context, actor string, req CallLogQueryUpstreamRequest) (CallLogQueryUpstreamResult, error)
}

// CallLogRecoveryAdmin is the narrow write seam served by the admin call-log
// surface. It is satisfied by the Module; assembly injects the concrete module
// through NewCallLogHandler.
type CallLogRecoveryAdmin interface {
	RecoverMedia(ctx context.Context, actor, logID string, req CallLogMediaRecoveryRequest) (CallLogMediaRecoveryResult, error)
	RecoverMediaBatch(ctx context.Context, actor string, req CallLogMediaRecoveryBatchRequest) (CallLogMediaRecoveryBatchResult, error)
	RecoverMediaByURL(ctx context.Context, actor, logID string, req CallLogRecoverByURLRequest) (CallLogMediaRecoveryResult, error)
	AdminQueryUpstreamTask(ctx context.Context, actor, logID string, req CallLogQueryUpstreamRequest) (CallLogQueryUpstreamResult, error)
	QueryUpstreamTaskBatch(ctx context.Context, actor string, req CallLogQueryTaskBatchRequest) (CallLogQueryTaskBatchResult, error)
}
