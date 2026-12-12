package provider

import (
	"encoding/base64"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"yingce/backend/internal/generation"
)

// ApplyAuth 按渠道 API 格式写入鉴权头；调用方负责先填好 BaseURL/APIKey。
func ApplyAuth(req *http.Request, config generation.Config) {
	if config.APIFormat == "claude" {
		req.Header.Set("x-api-key", config.APIKey)
		req.Header.Set("anthropic-version", "2023-06-01")
		return
	}
	if config.APIFormat == "gemini" {
		req.Header.Set("x-goog-api-key", config.APIKey)
		return
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
}

// SameProviderOrigin 判断媒体地址是否与供应商同源，同源时才附带渠道鉴权头。
func SameProviderOrigin(baseURL string, rawURL string) bool {
	base, baseErr := url.Parse(strings.TrimSpace(baseURL))
	target, targetErr := url.Parse(strings.TrimSpace(rawURL))
	if baseErr != nil || targetErr != nil || base.Scheme == "" || base.Host == "" || target.Scheme == "" || target.Host == "" {
		return false
	}
	return strings.EqualFold(base.Scheme, target.Scheme) && strings.EqualFold(base.Host, target.Host)
}

// RequestKind 按方法与路径归类供应商调用；未知 POST 默认视为创建。
func RequestKind(method string, path string) string {
	if method == http.MethodGet {
		if strings.HasSuffix(strings.TrimRight(path, "/"), "/content") || strings.Contains(path, "/download") {
			return "download"
		}
		return "poll"
	}
	if strings.Contains(path, "repair") {
		return "repair"
	}
	return "create"
}

// RequestIsBillable 只把会触发供应商计费的 POST 请求计入调用账单。
func RequestIsBillable(method, requestKind string) bool {
	if method != http.MethodPost {
		return false
	}
	switch requestKind {
	case "cancel", "cache-create", "cache-delete", "upload":
		return false
	default:
		return true
	}
}

// ParseRetryAfter 解析上游 HTTP 响应的 Retry-After 头。
func ParseRetryAfter(value string, now time.Time) time.Duration {
	return generation.ParseRetryAfter(value, now)
}

// ProviderMediaFilename 生成 multipart 上传的安全文件名，不保留原始路径与扩展注入。
func ProviderMediaFilename(id string, mimeType string) string {
	base := strings.TrimSpace(id)
	if base == "" {
		base = "reference"
	}
	var builder strings.Builder
	for _, char := range base {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '-' || char == '_' {
			builder.WriteRune(char)
			if builder.Len() >= 64 {
				break
			}
		}
	}
	base = builder.String()
	if base == "" {
		base = "reference"
	}
	extensions, _ := mime.ExtensionsByType(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	extension := ".bin"
	if len(extensions) > 0 {
		extension = extensions[0]
	}
	return "reference-" + base + extension
}

// DecodeDataURLMedia 解码后端队列要求的 data URL 参考素材。
func DecodeDataURLMedia(value string, mediaType string) ([]byte, string, error) {
	if !strings.HasPrefix(value, "data:") {
		return nil, "", errors.New("后端任务队列需要 data URL 形式的本地参考素材")
	}
	header, encoded, ok := strings.Cut(value, ",")
	if !ok {
		return nil, "", errors.New("data URL 格式错误")
	}
	mimeType := strings.TrimPrefix(strings.Split(strings.TrimPrefix(header, "data:"), ";")[0], " ")
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(mimeType) == "" {
		mimeType = mediaType
	}
	return raw, NormalizedMediaMimeType(mimeType, raw), nil
}
