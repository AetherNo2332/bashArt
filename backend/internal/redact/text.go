package redact

import (
	"net/url"
	"regexp"
	"strings"
)

var (
	// 上游错误文本中的 URL、IP 和网络操作地址不能回显给用户或写入日志。
	httpURLPattern   = regexp.MustCompile(`(?i)https?://[^\s<>"'，。；）]+`)
	networkOpPattern = regexp.MustCompile(`(?i)\b(?:dial|read|write|proxyconnect)\s+tcp\s+\S+`)
	ipv4Pattern      = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?::\d+)?\b`)
	// DSN 覆盖 postgres/postgresql/redis；mysql 留给调用方显式扩展。
	dsnPattern = regexp.MustCompile(`(?i)\b(?:postgres|postgresql|redis|rediss)://[^\s"'<>]+`)
	// 头部行必须整行消费，否则 `Cookie: a=1; b=2` 只会替换到第一个分号。
	// 分隔符属于匹配的一部分，替换时统一改写为 `=`，避免下游把脱敏值当成头名。
	headerLinePattern = regexp.MustCompile(`(?im)\b(authorization|proxy-authorization|set-cookie|cookie)\b[ \t]*[:=][ \t]*[^\r\n]*`)
	// key=value 形式的敏感片段，例如 token=abc、api_key: xyz。
	inlineSecretPattern = regexp.MustCompile(`(?i)\b(authorization|cookie|set-cookie|proxy-authorization|x-api-key|x-goog-api-key|api[_-]?key|apikey|secret|secret[_-]?key|token|access[_-]?token|refresh[_-]?token|password|signature)\b\s*[:=]\s*("[^"]*"|'[^']*'|[^\s,;&]+)`)
)

// Text 隐藏文本中的 URL、IP、DSN 和 key=value 形式的密钥。
func Text(raw string) string {
	return textWithPlaceholders(raw, Placeholder, Placeholder)
}

// UserText 与 Text 使用同一套识别规则，但把 URL 与主机地址映射为用户可见别名。
// 只能用于响应体；日志、审计和诊断包必须使用 Text。
func UserText(raw string) string {
	return textWithPlaceholders(raw, UserLinkPlaceholder, UserHostPlaceholder)
}

func textWithPlaceholders(raw, linkPlaceholder, hostPlaceholder string) string {
	if strings.TrimSpace(raw) == "" {
		return raw
	}
	raw = headerLinePattern.ReplaceAllString(raw, "$1="+Placeholder)
	raw = dsnPattern.ReplaceAllStringFunc(raw, func(match string) string {
		return hostPlaceholder
	})
	raw = httpURLPattern.ReplaceAllStringFunc(raw, func(match string) string {
		return linkPlaceholder
	})
	raw = networkOpPattern.ReplaceAllStringFunc(raw, func(match string) string {
		fields := strings.Fields(match)
		if len(fields) >= 2 {
			return fields[0] + " " + fields[1] + " " + hostPlaceholder + ":"
		}
		return hostPlaceholder
	})
	raw = ipv4Pattern.ReplaceAllString(raw, hostPlaceholder)
	raw = inlineSecretPattern.ReplaceAllString(raw, "$1="+Placeholder)
	return raw
}

// URL 只保留 scheme/host/path，抹掉 userinfo、敏感 query 值和明显 token 段。
func URL(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		return raw
	}
	if parsed.User != nil {
		parsed.User = url.User(Placeholder)
	}
	parsed.RawQuery = Query(parsed.Query()).Encode()
	parsed.Fragment = ""
	return parsed.String()
}

// DSN 抹掉连接串里的 userinfo；保留 scheme、host、database 以便定位环境。
func DSN(raw string) string {
	trimmed := strings.TrimSpace(raw)
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return Placeholder
	}
	if parsed.User != nil {
		parsed.User = url.User(Placeholder)
	}
	parsed.RawQuery = Query(parsed.Query()).Encode()
	return parsed.String()
}

// Query 对敏感参数替换值，保留参数名以便排障。
func Query(values url.Values) url.Values {
	if values == nil {
		return nil
	}
	out := make(url.Values, len(values))
	for key, list := range values {
		if IsSensitiveKey(key) {
			out[key] = []string{Placeholder}
			continue
		}
		out[key] = append([]string(nil), list...)
	}
	return out
}
