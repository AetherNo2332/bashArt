package redact

import (
	"bytes"
	"encoding/json"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
)

// Body 按 content-type 脱敏请求/响应正文；未知类型走 Text 兜底。
func Body(contentType string, raw []byte) []byte {
	if len(raw) == 0 {
		return raw
	}
	mediaType, params, _ := mime.ParseMediaType(contentType)
	if mediaType == "" {
		mediaType, _, _ = mime.ParseMediaType(http.DetectContentType(raw))
	}
	if mediaType == "multipart/form-data" && params["boundary"] != "" {
		if out, ok := redactMultipart(raw, params["boundary"]); ok {
			return out
		}
	}
	if json.Valid(raw) {
		var payload any
		if err := json.Unmarshal(raw, &payload); err == nil {
			out, err := json.Marshal(redactJSON(payload))
			if err == nil {
				return out
			}
		}
	}
	if mediaType == "application/x-www-form-urlencoded" {
		if values, err := url.ParseQuery(string(raw)); err == nil {
			return []byte(Query(values).Encode())
		}
	}
	return []byte(Text(string(raw)))
}

// BodyString 是 Body 的字符串便捷入口，供日志/审计直接落库。
func BodyString(contentType string, raw []byte) string {
	return string(Body(contentType, raw))
}

// redactJSON 递归替换敏感键；字符串值额外走 URL/内嵌媒体规则。
func redactJSON(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, child := range typed {
			if IsSensitiveKey(key) {
				out[key] = Placeholder
				continue
			}
			out[key] = redactJSON(child)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, child := range typed {
			out[index] = redactJSON(child)
		}
		return out
	case string:
		if strings.HasPrefix(typed, "data:") {
			return Placeholder
		}
		return Text(typed)
	default:
		return value
	}
}

// redactMultipart 只保留字段名与文件元数据，正文一律替换。
func redactMultipart(raw []byte, boundary string) ([]byte, bool) {
	reader := multipart.NewReader(bytes.NewReader(raw), boundary)
	fields := make(map[string]any)
	for index := 0; index < 100; index++ {
		part, err := reader.NextPart()
		if err != nil {
			break
		}
		name := part.FormName()
		if name == "" {
			name = "field"
		}
		if part.FileName() != "" {
			fields[name] = map[string]any{"fileName": part.FileName(), "contentType": part.Header.Get("Content-Type"), "redacted": true}
		} else if IsSensitiveKey(name) {
			fields[name] = Placeholder
		} else {
			var buffer bytes.Buffer
			_, _ = buffer.ReadFrom(part)
			fields[name] = Text(buffer.String())
		}
		_ = part.Close()
	}
	if len(fields) == 0 {
		return nil, false
	}
	out, err := json.Marshal(fields)
	if err != nil {
		return nil, false
	}
	return out, true
}
