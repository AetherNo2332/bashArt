package assembly

// Stable model-step boundary error codes shared with the Node worker's
// protocol vocabulary. Only the code names are retained in Go; frame parsing
// and validation now live exclusively in the Node worker.
const (
	agentWorkerCodeUnavailable           = "unavailable"
	agentWorkerCodeTimeout               = "timeout"
	agentWorkerCodeUnauthenticated       = "unauthenticated"
	agentWorkerCodeForbidden             = "forbidden"
	agentWorkerCodeRunNotFound           = "run_not_found"
	agentWorkerCodeLeaseLost             = "lease_lost"
	agentWorkerCodeCanceled              = "canceled"
	agentWorkerCodeDuplicateStepMismatch = "duplicate_step_mismatch"
	agentWorkerCodeBudgetExhausted       = "budget_exhausted"
	agentWorkerCodeInternal              = "internal"
	agentWorkerCodeInvalidValue          = "invalid_value"
	agentWorkerCodeRateLimited           = "rate_limited"
	agentWorkerCodeStreamInterrupted     = "stream_interrupted"
	agentWorkerCodeInvalidFrame          = "invalid_frame"
	agentWorkerCodeUnknownField          = "unknown_field"
	agentWorkerCodeUnsupportedVersion    = "unsupported_version"
	agentWorkerCodeDuplicateID           = "duplicate_id"
	agentWorkerCodeApprovalPending       = "approval_pending"
	agentWorkerCodeScopeNotEnabled       = "scope_not_enabled"
	agentWorkerCodeDefinitionMismatch    = "definition_mismatch"
	agentWorkerCodePermissionDenied      = "permission_denied"
	agentWorkerCodeMissingField          = "missing_field"
	agentWorkerCodeInvalidType           = "invalid_type"
	agentWorkerCodeInvalidErrorClass     = "invalid_error_class"
)
