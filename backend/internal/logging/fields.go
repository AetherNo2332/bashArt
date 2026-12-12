package logging

// 结构化日志字段名的唯一来源。调用方只引用常量，不再散写字符串。
const (
	FieldRequestID          = "request_id"
	FieldTraceID            = "trace_id"
	FieldTaskID             = "task_id"
	FieldRunID              = "run_id"
	FieldProviderRequestID  = "provider_request_id"
	FieldChannelID          = "channel_id"
	FieldUserID             = "user_id"
	FieldAction             = "action"
	FieldTargetType         = "target_type"
	FieldTargetID           = "target_id"
	FieldErrorType          = "error_type"
	FieldErrorCode          = "error_code"
	FieldRetryable          = "retryable"
	FieldDurationMS         = "duration_ms"
	FieldStatus             = "status"
	FieldMethod             = "method"
	FieldPath               = "path"
	FieldModel              = "model"
	FieldProvider           = "provider"
	FieldEvent              = "event"
	FieldStage              = "stage"
	FieldOutcome            = "outcome"
	FieldCorrelationMissing = "correlation_missing"
)
