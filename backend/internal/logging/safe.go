package logging

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"yingce/backend/internal/apierr"
	"yingce/backend/internal/correlation"
	"yingce/backend/internal/redact"
)

// WithRequestContext 保证 ctx 中带可读取的 correlation；缺失时补一对服务端 ID。
// 只在入口/边界调用，业务代码应直接读取，不重复生成。
func WithRequestContext(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if !correlation.IDsFrom(ctx).Missing() {
		return ctx
	}
	return correlation.WithRequest(ctx, correlation.IDs{
		RequestID: correlation.NewRequestID(),
		TraceID:   correlation.NewTraceID(),
	})
}

// RequestAttrs 返回 request_id/trace_id；缺失时返回 correlation_missing=true。
func RequestAttrs(ctx context.Context) []slog.Attr {
	ids := correlation.IDsFrom(ctx)
	if ids.Missing() {
		return []slog.Attr{slog.Bool(FieldCorrelationMissing, true)}
	}
	attrs := make([]slog.Attr, 0, 3)
	if ids.RequestID != "" {
		attrs = append(attrs, slog.String(FieldRequestID, ids.RequestID))
	}
	if ids.TraceID != "" {
		attrs = append(attrs, slog.String(FieldTraceID, ids.TraceID))
	}
	if len(attrs) == 0 {
		attrs = append(attrs, slog.Bool(FieldCorrelationMissing, true))
	}
	return attrs
}

// SafeError 返回可安全落日志的消息与属性。
// 优先消费 S1 的安全投影；未分类错误只做脱敏，不解析 err.Error() 猜类型。
func SafeError(err error) (string, []slog.Attr) {
	if err == nil {
		return "", nil
	}
	projection := apierr.Project(err)
	message := strings.TrimSpace(projection.Message)
	if message == "" {
		message = redact.Text(err.Error())
	}
	attrs := []slog.Attr{
		slog.String(FieldErrorType, fmt.Sprintf("%T", err)),
	}
	if projection.Reason != "" {
		attrs = append(attrs, slog.String(FieldErrorCode, projection.Reason))
	}
	attrs = append(attrs, slog.Bool(FieldRetryable, projection.Retryable))
	return message, attrs
}

// SafeExcerpt 先脱敏再按 rune 截断，避免先截断后泄露。
func SafeExcerpt(value string, limit int) string {
	value = redact.Text(value)
	if limit <= 0 {
		return value
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

// Error 统一 error 级日志：自动附加 correlation 与安全错误属性。
func Error(ctx context.Context, msg string, err error, attrs ...slog.Attr) {
	if ctx == nil {
		ctx = context.Background()
	}
	all := append([]slog.Attr{}, RequestAttrs(ctx)...)
	if err != nil {
		message, errorAttrs := SafeError(err)
		all = append(all, errorAttrs...)
		if message != "" {
			all = append(all, slog.String("error", message))
		}
	}
	all = append(all, attrs...)
	slog.LogAttrs(ctx, slog.LevelError, msg, all...)
}
