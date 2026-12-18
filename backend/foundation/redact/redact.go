// Package redact keeps secrets, URLs and log fields out of logs and error
// strings. It is a pure package: no configuration, no state.
package redact

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Placeholder is what a redacted value becomes.
const Placeholder = "[REDACTED]"

// ErrMissingField is returned by FieldSet when a required key is absent.
var ErrMissingField = errors.New("redact: missing required log field")

// ErrUnknownField is returned by FieldSet for keys outside the fixed key set.
var ErrUnknownField = errors.New("redact: unknown log field")

// ErrBadDuration is returned when dur_ms is not a non-negative integer.
var ErrBadDuration = errors.New("redact: dur_ms must be a non-negative integer string")

// ErrBadResult is returned when result is outside the allowed vocabulary.
var ErrBadResult = errors.New("redact: result must be ok|error|denied|retry")

// Secret hides a credential value completely. Empty stays empty so logs can
// distinguish "absent" from "present".
func Secret(s string) string {
	if s == "" {
		return ""
	}
	return Placeholder
}

var (
	bearerPattern     = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]+`)
	authHeaderPattern = regexp.MustCompile(`(?i)\b(authorization|proxy-authorization)\s*([=:])\s*(?:(?:bearer|basic)\s+)?[A-Za-z0-9._~+/=-]+`)
	skPattern         = regexp.MustCompile(`(?i)\bsk-[A-Za-z0-9_-]{6,}\b`)
	kvPattern         = regexp.MustCompile(`(?i)\b(token|access_token|refresh_token|session_token|id_token|secret|client_secret|secret_key|api_secret|api[_-]?key|password|passwd|authorization|cookie)\s*([=:])\s*[^\s,;]+`)
	urlPattern        = regexp.MustCompile(`https?://[^\s"'<>]+`)
)

// Text redacts credentials embedded in free-form prose: bearer tokens, the
// common "key=value" credential shapes and the query/userinfo part of URLs.
// It is deliberately conservative about what it keeps: an audit summary is
// explanatory, not a place where a token should survive for a search feature.
func Text(s string) string {
	if s == "" {
		return ""
	}
	out := authHeaderPattern.ReplaceAllString(s, "$1$2 "+Placeholder)
	out = bearerPattern.ReplaceAllString(out, "Bearer "+Placeholder)
	out = skPattern.ReplaceAllString(out, Placeholder)
	out = kvPattern.ReplaceAllString(out, "$1$2"+Placeholder)
	out = urlPattern.ReplaceAllStringFunc(out, URL)
	return out
}

// URL keeps the scheme, host and path of a URL and drops userinfo, query and
// fragment (query strings carry tokens far more often than they carry meaning).
func URL(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return Placeholder
	}
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	u.RawFragment = ""
	return u.String()
}

// RequiredLogKeys is the fixed log field set (§4A.9).
func RequiredLogKeys() []string {
	return []string{"domain", "sub", "op", "owner_scope", "result", "dur_ms"}
}

// SensitiveValues lists field names whose value is always redacted.
func SensitiveValues() []string {
	return []string{"authorization", "cookie", "password", "secret", "token", "api_key", "url"}
}

// FieldSet validates a log field map: the fixed keys must all be present, no
// unknown keys are allowed, dur_ms is numeric and result is a known outcome.
func FieldSet(fields map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(fields))
	for _, key := range RequiredLogKeys() {
		v, ok := fields[key]
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrMissingField, key)
		}
		out[key] = v
	}
	for key, v := range fields {
		if !isRequiredKey(key) {
			return nil, fmt.Errorf("%w: %s", ErrUnknownField, key)
		}
		if isSensitive(key) {
			out[key] = Secret(v)
		}
	}
	if _, err := strconv.Atoi(out["dur_ms"]); err != nil {
		return nil, ErrBadDuration
	}
	switch out["result"] {
	case "ok", "error", "denied", "retry":
	default:
		return nil, ErrBadResult
	}
	return out, nil
}

// Scrub redacts sensitive keys in an arbitrary map, leaving other keys intact.
// It is the fallback for DTO-ish maps that are not log fields.
func Scrub(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		if isSensitive(k) {
			out[k] = Secret(v)
			continue
		}
		out[k] = v
	}
	return out
}

// String renders a map with sensitive keys redacted, for logs and errors.
func String(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	// deterministic order keeps log lines diffable
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	var b strings.Builder
	b.WriteString("{")
	for i, k := range keys {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(k)
		b.WriteString("=")
		if isSensitive(k) {
			b.WriteString(Secret(m[k]))
		} else {
			b.WriteString(m[k])
		}
	}
	b.WriteString("}")
	return b.String()
}

func isRequiredKey(key string) bool {
	switch key {
	case "domain", "sub", "op", "owner_scope", "result", "dur_ms":
		return true
	}
	return false
}

func isSensitive(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	k = strings.NewReplacer("-", "_", " ", "_").Replace(k)
	switch k {
	case "authorization", "cookie", "password", "passwd", "secret", "token",
		"access_token", "refresh_token", "session_token", "id_token", "api_key",
		"apikey", "url", "dsn", "credential", "credentials", "private_key",
		"client_secret", "secret_key", "api_secret":
		return true
	}
	return strings.Contains(k, "token") || strings.Contains(k, "secret") ||
		strings.Contains(k, "password") || strings.Contains(k, "credential")
}
