package assembly

import (
	"net/http"

	"bashart/backend/foundation/requestmeta"
)

// RequestMetaHandler 是唯一的 HTTP 入口关联中间件：读取并清洗入站 request/trace id，
// 缺失或非法时经 newID 生成新 id，把选定的两个 id 绑定进请求 context，并回写响应头。
//
// 除这一层外，装配与业务域不再各自解析 X-Request-Id / X-Trace-Id；写线统一用
// requestmeta.From(ctx) 读取。newID 为 nil 或失败时退化为 requestmeta.Mint，保证
// 入口永远带回一个非空关联 id。
func RequestMetaHandler(next http.Handler, newID func() (string, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := requestmeta.Clean(r.Header.Get(requestmeta.RequestIDHeader))
		if requestID == "" {
			requestID = mintRequestID(newID)
		}
		traceID := requestmeta.Clean(r.Header.Get(requestmeta.TraceIDHeader))
		if traceID == "" {
			traceID = requestID
		}
		w.Header().Set(requestmeta.RequestIDHeader, requestID)
		w.Header().Set(requestmeta.TraceIDHeader, traceID)
		next.ServeHTTP(w, r.WithContext(requestmeta.Bind(r.Context(), requestID, traceID)))
	})
}

// mintRequestID 优先用装配注入的 id 生成器（生产为 UUIDv7）；生成器缺失或出错时
// 退回 requestmeta 自带的随机 hex，绝不让入口拿到空关联 id。
func mintRequestID(newID func() (string, error)) string {
	if newID != nil {
		if id, err := newID(); err == nil {
			if cleaned := requestmeta.Clean(id); cleaned != "" {
				return cleaned
			}
		}
	}
	id, _ := requestmeta.Mint(nil)
	return id
}
