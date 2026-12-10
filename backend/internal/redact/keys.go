package redact

import "strings"

// Placeholder 是所有内部脱敏路径的唯一占位符：日志、审计、诊断包和任务诊断。
const Placeholder = "[REDACTED]"

// 用户可见响应体沿用既有中文文案；它们只是展示别名，不能写回日志或审计。
const (
	UserLinkPlaceholder = "[链接已隐藏]"
	UserHostPlaceholder = "[地址已隐藏]"
)

// sensitiveKeyFragments 是归一化后的子串匹配：key 先去 _ 和 - 再小写比较。
var sensitiveKeyFragments = []string{
	"authorization",
	"proxyauthorization",
	"cookie",
	"apikey",
	"secret",
	"password",
	"accesstoken",
	"refreshtoken",
	"idtoken",
	"signature",
	"credential",
	"privatekey",
}

// sensitiveExactKeys 覆盖短键，避免子串匹配误伤普通字段。
var sensitiveExactKeys = map[string]bool{
	"token":                  true,
	"key":                    true,
	"accesskey":              true,
	"secretkey":              true,
	"session":                true,
	"sessionid":              true,
	"xapikey":                true,
	"xgoogapikey":            true,
	"xcanvasupstreamheaders": true,
}

// normalizeKey 统一大小写并去掉分隔符，供子串/精确匹配共用。
func normalizeKey(key string) string {
	key = strings.ToLower(strings.TrimSpace(key))
	key = strings.ReplaceAll(key, "_", "")
	key = strings.ReplaceAll(key, "-", "")
	return key
}

// IsSensitiveKey 判断字段名是否承载密钥、令牌或凭据。
func IsSensitiveKey(key string) bool {
	normalized := normalizeKey(key)
	if normalized == "" {
		return false
	}
	if sensitiveExactKeys[normalized] {
		return true
	}
	for _, fragment := range sensitiveKeyFragments {
		if strings.Contains(normalized, fragment) {
			return true
		}
	}
	return false
}
