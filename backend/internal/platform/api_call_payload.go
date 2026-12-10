package platform

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/redact"
)

const maxAPICallPayloadBytes = 128 << 10
const maxAPICallPayloadSourceBytes = 1 << 20

// SanitizeAPICallPayload 保留排障所需报文，同时阻止密钥和大段内嵌媒体进入日志库。
func SanitizeAPICallPayload(data []byte, contentType string) string {
	if len(data) == 0 {
		return ""
	}
	mediaType, params, _ := mime.ParseMediaType(contentType)
	if mediaType == "" {
		mediaType, _, _ = mime.ParseMediaType(http.DetectContentType(data))
	}
	if mediaType == "multipart/form-data" && params["boundary"] != "" {
		return truncateAPICallPayload(apiCallPayloadWithInlineMediaMarkers(data, contentType))
	}
	if len(data) > maxAPICallPayloadSourceBytes {
		return fmt.Sprintf("[报文过大，已省略，共 %d 字节]", len(data))
	}
	if json.Valid(data) {
		return truncateAPICallPayload(apiCallPayloadWithInlineMediaMarkers(data, contentType))
	}
	if strings.HasPrefix(mediaType, "image/") || strings.HasPrefix(mediaType, "video/") || strings.HasPrefix(mediaType, "audio/") || mediaType == "application/octet-stream" {
		return fmt.Sprintf("[%s 二进制报文，共 %d 字节]", kernel.DefaultString(mediaType, "未知类型"), len(data))
	}
	return truncateAPICallPayload(string(redact.Body(contentType, data)))
}

func RequestPayloadForLog(req *http.Request) string {
	if req == nil || req.GetBody == nil {
		return ""
	}
	body, err := req.GetBody()
	if err != nil {
		return ""
	}
	defer body.Close()
	mediaType, params, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if mediaType == "multipart/form-data" && params["boundary"] != "" {
		data, err := io.ReadAll(io.LimitReader(body, maxAPICallPayloadSourceBytes+1))
		if err != nil {
			return ""
		}
		if len(data) > maxAPICallPayloadSourceBytes {
			return fmt.Sprintf("[请求报文过大，已省略，超过 %d 字节]", maxAPICallPayloadSourceBytes)
		}
		return truncateAPICallPayload(apiCallPayloadWithInlineMediaMarkers(data, req.Header.Get("Content-Type")))
	}
	data, err := io.ReadAll(io.LimitReader(body, maxAPICallPayloadSourceBytes+1))
	if err != nil {
		return ""
	}
	if len(data) > maxAPICallPayloadSourceBytes {
		return fmt.Sprintf("[请求报文过大，已省略，超过 %d 字节]", maxAPICallPayloadSourceBytes)
	}
	return SanitizeAPICallPayload(data, req.Header.Get("Content-Type"))
}

// apiCallPayloadWithInlineMediaMarkers 在统一脱敏前保留内嵌媒体和编码载荷的摘要标记。
// 这些标记只描述大小与类型，不包含原始正文。
func apiCallPayloadWithInlineMediaMarkers(data []byte, contentType string) string {
	if !json.Valid(data) {
		return string(redact.Body(contentType, data))
	}
	var payload any
	if json.Unmarshal(data, &payload) != nil {
		return string(redact.Body(contentType, data))
	}
	marked := markInlineMediaPayload(payload, "")
	encoded, err := json.MarshalIndent(marked, "", "  ")
	if err != nil {
		return string(redact.Body(contentType, data))
	}
	return string(redact.Body(contentType, encoded))
}

func markInlineMediaPayload(value any, key string) any {
	normalizedKey := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "_", ""), "-", ""))
	switch typed := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(typed))
		for childKey, childValue := range typed {
			result[childKey] = markInlineMediaPayload(childValue, childKey)
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for index, childValue := range typed {
			result[index] = markInlineMediaPayload(childValue, key)
		}
		return result
	case string:
		if strings.HasPrefix(typed, "data:") {
			mediaType := strings.TrimPrefix(strings.SplitN(typed, ";", 2)[0], "data:")
			return fmt.Sprintf("[内嵌媒体 %s，共 %d 字符]", kernel.DefaultString(mediaType, "未知类型"), len(typed))
		}
		if strings.Contains(normalizedKey, "base64") || strings.Contains(normalizedKey, "b64") {
			return fmt.Sprintf("[内嵌编码数据，共 %d 字符]", len(typed))
		}
		return typed
	default:
		return value
	}
}

func truncateAPICallPayload(value string) string {
	if len(value) <= maxAPICallPayloadBytes {
		return value
	}
	cut := maxAPICallPayloadBytes
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	// 上游报文不保证是合法 UTF-8，直接入库会被 PostgreSQL 以 invalid byte sequence 拒收。
	truncated := value[:cut]
	if !utf8.ValidString(truncated) {
		truncated = strings.ToValidUTF8(truncated, string(utf8.RuneError))
	}
	return truncated + fmt.Sprintf("\n[报文已截断，原始长度 %d 字节]", len(value))
}
