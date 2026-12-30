// Package requestmeta 是一次入站请求的关联元数据单点真源：request id、trace id、
// 二者的 HTTP 头名、context 绑定以及清洗/生成规则。
//
// 准入判据（AGENTS.md §3.1 通用层准入）：这是业务中立的传输协议，由 HTTP 入口
// 中间件与各审计写线共同消费；被单点守护的不变量是「一个头名、一个 context key、
// 一套合法字符与限长规则」。第二处头解析、第二处 context key、第二套 id 清洗规则
// 都会在改名/调长时漂移。删并对象：本包之外不得再出现第二份请求/trace id 头读取或
// id 生成规则。
//
// 本包无业务语义、无 IO、无状态：只持有 context 值、常量与纯函数，不 import 任何
// 业务域或 net/http。
package requestmeta

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
)

// 唯一的入站关联头名。agent 内部网关另有自己的头（agentgateway api.RequestIDHeader），
// 与本协议互不替代。
const (
	// RequestIDHeader 是单次请求 id 的请求/响应头名。
	RequestIDHeader = "X-Request-Id"
	// TraceIDHeader 是跨调用链 trace id 的请求/响应头名。
	TraceIDHeader = "X-Trace-Id"
)

// maxIDLength 与审计日志的关联列长度上限对齐（128 字符）。
const maxIDLength = 128

type ctxKey struct{}

// meta 是绑定进 context 的不可变值。
type meta struct {
	requestID string
	traceID   string
}

// Bind 返回携带给定 request/trace id 的 context。空值原样保存；缺绑定时 From 返回
// 空串。本包是仓库唯一被允许把请求观察元数据绑进 context 的中立载体（G4 守卫豁免
// 仅限本包）：绑定的是请求观察值，不是服务依赖。
func Bind(ctx context.Context, requestID, traceID string) context.Context {
	return context.WithValue(ctx, ctxKey{}, meta{requestID: requestID, traceID: traceID})
}

// From 返回绑定在 ctx 上的 request id 与 trace id；中间件未绑定时二者均为 ""。
func From(ctx context.Context) (requestID, traceID string) {
	m, _ := ctx.Value(ctxKey{}).(meta)
	return m.requestID, m.traceID
}

// Clean 清洗一个入站关联 id：去首尾空白；合法字符仅限 ASCII 字母、数字、'-'、'_'；
// 越界长度或含非法字符一律返回 ""，由调用方改生成新 id，不把客户端垃圾回写进日志。
func Clean(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > maxIDLength {
		return ""
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return ""
		}
	}
	return s
}

// Mint 从随机源生成一个 32 位十六进制关联 id。reader 为 nil 时使用 crypto/rand。
func Mint(reader io.Reader) (string, error) {
	if reader == nil {
		reader = rand.Reader
	}
	var b [16]byte
	if _, err := io.ReadFull(reader, b[:]); err != nil {
		return "", fmt.Errorf("requestmeta: read randomness: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}
