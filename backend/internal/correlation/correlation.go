// Package correlation 在 context.Context 中携带一次业务操作的 request_id 与 trace_id。
//
// ID 只由入口层生成或从可信请求头归一化；业务层只读取，不重新生成。
// 这样日志、审计和任务记录能引用同一个请求，而不用实体 ID 冒充 trace。
package correlation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"
)

// MaxIDLength 与 AdminAuditEvent/Task 的关联列宽度保持一致，避免截断。
const MaxIDLength = 96

var idPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,96}$`)

// IDs 是一次操作的关联标识。两者都可以为空，调用方必须显式处理缺失。
type IDs struct {
	RequestID string
	TraceID   string
}

type contextKey struct{}

// NewRequestID 生成服务端 request ID；随机源失败时返回带后缀的降级值，保证非空。
func NewRequestID() string {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "req-unavailable"
	}
	return "req-" + hex.EncodeToString(raw[:])
}

// NewTraceID 生成服务端 trace ID；客户端未提供合法 trace 时使用。
func NewTraceID() string {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "trace-unavailable"
	}
	return "trace-" + hex.EncodeToString(raw[:])
}

// NormalizeTraceID 只接受有限字符集与长度；非法输入返回空串，由调用方决定是否生成新值。
func NormalizeTraceID(raw string) string {
	raw = strings.TrimSpace(raw)
	if !idPattern.MatchString(raw) {
		return ""
	}
	return raw
}

// NormalizeIDs 归一化外部传入的 ID；request ID 不被客户端覆盖，因此不在此归一化。
func NormalizeIDs(ids IDs) IDs {
	return IDs{RequestID: strings.TrimSpace(ids.RequestID), TraceID: NormalizeTraceID(ids.TraceID)}
}

// WithRequest 把 ID 写入 context；空 IDs 不覆盖已有值。
func WithRequest(ctx context.Context, ids IDs) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	current := IDsFrom(ctx)
	if ids.RequestID == "" {
		ids.RequestID = current.RequestID
	}
	if ids.TraceID == "" {
		ids.TraceID = current.TraceID
	}
	return context.WithValue(ctx, contextKey{}, ids)
}

// IDsFrom 读取 context 中的 ID；没有时返回零值，绝不生成新 ID。
func IDsFrom(ctx context.Context) IDs {
	if ctx == nil {
		return IDs{}
	}
	if ids, ok := ctx.Value(contextKey{}).(IDs); ok {
		return ids
	}
	return IDs{}
}

// Missing 表示两个 ID 都没有绑定，用于日志的 correlation_missing 标记。
func (ids IDs) Missing() bool {
	return ids.RequestID == "" && ids.TraceID == ""
}
