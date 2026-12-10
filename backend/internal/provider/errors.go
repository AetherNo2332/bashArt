package provider

import (
	"errors"
	"fmt"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	taskmod "yingce/backend/internal/task"
)

// 供应商调用的错误类型与用户可读文案。原始上游错误只进诊断与调用日志；
// 返回给用户的文案按类别归一，不泄露密钥、内部地址或冗长响应体。
type (
	UpstreamError       = generation.UpstreamError
	PayloadError        = generation.PayloadError
	HTTPError           = generation.HTTPError
	ResponseDecodeError = generation.ResponseDecodeError
	CircuitOpenError    = generation.CircuitOpenError
	StatePendingError   = generation.StatePendingError
)

const (
	// ContentModerationErrorCode 是内容审核失败对外的稳定错误码。
	ContentModerationErrorCode = taskmod.ContentModerationErrorCode
	// ContentModerationRetryMessage 说明内容审核失败后不能直接重试原任务。
	ContentModerationRetryMessage = "内容审核未通过，请修改提示词后重新生成；原任务不能直接重试"
	// VolcengineSpeechResourceDeniedMessage 是火山语音合成资源未授权的固定提示。
	VolcengineSpeechResourceDeniedMessage = generation.VolcengineSpeechResourceDeniedMessage
)

// FailureDetails 从供应商 payload 中提取稳定的错误码与文案。
func FailureDetails(payload map[string]any) (string, string) {
	return generation.FailureDetails(payload)
}

// ResponseBusinessFailure 识别 HTTP 200 响应体内的业务失败。
func ResponseBusinessFailure(responseBody []byte) (string, string, bool) {
	return generation.ResponseBusinessFailure(responseBody)
}

// PayloadBusinessFailure 识别已解码 payload 里的业务失败。
func PayloadBusinessFailure(payload map[string]any) (string, string, bool) {
	return generation.PayloadBusinessFailure(payload)
}

// NormalizedErrorCode 把供应商的多种错误码形态归一为稳定字符串。
func NormalizedErrorCode(value any) string {
	return generation.NormalizedErrorCode(value)
}

// IsContentModerationFailure 判断错误文案是否属于内容审核失败。
func IsContentModerationFailure(value string) bool {
	return taskmod.IsContentModerationFailure(value)
}

// ErrorDetail 只提取安全的上游错误消息字段。
func ErrorDetail(raw string) string {
	return generation.ErrorDetail(raw)
}

// ErrorWithDetail 根据上游原始错误归类并拼接脱敏明细。
func ErrorWithDetail(fallback, raw string) string {
	return generation.ErrorWithDetail(fallback, raw)
}

// AppendErrorDetail 将安全的上游明细附加到基础文案之后。
func AppendErrorDetail(fallback, raw string) string {
	return generation.AppendErrorDetail(fallback, raw)
}

// UserFacingErrorMessage 返回可展示给用户的错误文案。
func UserFacingErrorMessage(err error) string {
	return generation.UserFacingErrorMessage(err)
}

// PayloadErrorCategory 把上游失败正文归类为稳定的用户可读原因。
func PayloadErrorCategory(raw string) (string, bool) {
	return generation.PayloadErrorCategory(raw)
}

// PayloadErrorMessage 返回带归类和脱敏明细的统一载荷失败文案。
func PayloadErrorMessage(raw string) string {
	return generation.PayloadErrorMessage(raw)
}

// SpeechResourceDeniedUserMessage 识别火山语音合成未授权资源的固定提示。
func SpeechResourceDeniedUserMessage(raw string) string {
	return generation.SpeechResourceDeniedUserMessage(raw)
}

// ConnectionError 把上游提前断连转换为明确的核对提示。
func ConnectionError(err error) error {
	return generation.ConnectionError(err)
}

// SafeLogError 生成可写入进程日志的脱敏错误文本；HTTP 错误只保留状态码。
func SafeLogError(err error) string {
	if err == nil {
		return ""
	}
	var httpErr HTTPError
	if errors.As(err, &httpErr) {
		return fmt.Sprintf("上游 HTTP %d", httpErr.StatusCode)
	}
	return kernel.TruncateRunes(err.Error(), 500)
}
