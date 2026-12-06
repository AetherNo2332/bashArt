package handler

import (
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/correlation"
)

const (
	requestIDHeader = "X-Request-ID"
	traceIDHeader   = "X-Canvas-Trace-ID"
	requestIDKey    = "canvas.request_id"
	traceIDKey      = "canvas.trace_id"
)

// RequestCorrelationMiddleware 为每个请求生成服务端 requestId，并保留一次业务操作的 traceId。
// requestId 不能被客户端覆盖；traceId 只接受有限字符集，避免把任意请求头内容写入日志和诊断包。
func RequestCorrelationMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := correlation.NewRequestID()
		traceID := correlation.NormalizeTraceID(c.GetHeader(traceIDHeader))
		if traceID == "" {
			traceID = correlation.NewTraceID()
		}
		c.Set(requestIDKey, requestID)
		c.Set(traceIDKey, traceID)
		c.Header(requestIDHeader, requestID)
		c.Header(traceIDHeader, traceID)
		c.Request = c.Request.WithContext(correlation.WithRequest(c.Request.Context(), correlation.IDs{
			RequestID: requestID,
			TraceID:   traceID,
		}))
		c.Next()
	}
}

func RequestID(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}
	if ids := correlation.IDsFrom(c.Request.Context()); ids.RequestID != "" {
		return ids.RequestID
	}
	if value, ok := c.Get(requestIDKey); ok {
		if result, ok := value.(string); ok {
			return result
		}
	}
	return ""
}

func TraceID(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}
	if ids := correlation.IDsFrom(c.Request.Context()); ids.TraceID != "" {
		return ids.TraceID
	}
	if value, ok := c.Get(traceIDKey); ok {
		if result, ok := value.(string); ok {
			return result
		}
	}
	return ""
}
