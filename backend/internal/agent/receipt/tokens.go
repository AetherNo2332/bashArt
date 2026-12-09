package receipt

import (
	"regexp"
	"strings"
)

var modelTokenKeys = map[string]bool{
	"snapshot": true, "snapshothash": true, "beforesnapshothash": true,
	"aftersnapshothash": true, "canvassnapshothash": true, "mediasnapshothash": true,
	"expectedscenehash": true, "scenehash": true,
}

// TokenKeyName normalizes camelCase, snake_case and case variants.
func TokenKeyName(key string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(key) {
		if r >= 'a' && r <= 'z' {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func IsModelTokenKey(key string) bool {
	return modelTokenKeys[TokenKeyName(key)]
}

var tokenInText = regexp.MustCompile(`(?i)[A-Za-z0-9_]*snapshot[A-Za-z0-9_]*`)
var repeatedSpace = regexp.MustCompile(` {2,}`)

func ScrubTokenText(text string) string {
	cleaned := tokenInText.ReplaceAllString(text, "")
	cleaned = strings.ReplaceAll(cleaned, "版本令牌", "")
	return strings.TrimSpace(repeatedSpace.ReplaceAllString(cleaned, " "))
}

// ScrubModelValue preserves container types and never modifies the input.
// Token bookkeeping applies only to the top-level receipt, before scrubbing.
func ScrubModelValue[V any](value V) V {
	scrubbed := scrubModelValue(value)
	if scrubbed == nil {
		var zero V
		return zero
	}
	return scrubbed.(V)
}

func scrubModelValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			if IsModelTokenKey(key) {
				continue
			}
			out[key] = scrubModelValue(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, item := range typed {
			out[index] = scrubModelValue(item)
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, len(typed))
		for index, item := range typed {
			out[index] = scrubModelValue(item).(map[string]any)
		}
		return out
	case string:
		return ScrubTokenText(typed)
	default:
		return value
	}
}

// TopLevelTokens returns valid server facts without inspecting nested values.
func TopLevelTokens[V any](fields map[string]V) map[string]string {
	var tokens map[string]string
	for key, item := range fields {
		name := TokenKeyName(key)
		if name == "snapshot" || !modelTokenKeys[name] {
			continue
		}
		text, ok := any(item).(string)
		if !ok || strings.TrimSpace(text) == "" || strings.HasPrefix(text, "<") ||
			TokenKeyName(text) == name {
			continue
		}
		if tokens == nil {
			tokens = map[string]string{}
		}
		tokens[name] = text
	}
	return tokens
}

// RewriteModelStale replaces internal repair fields with the existing retry
// presentation. textValue constructs a string value in the caller's field type.
func RewriteModelStale[V any](fields map[string]V, issue, rereadMessage string, textValue func(string) V) map[string]V {
	clean := make(map[string]V, len(fields)+2)
	for key, value := range fields {
		switch key {
		case "field", "issue", "guidance", "parameters", "argumentHints", "exampleArguments", "retryArgumentsPatch":
			continue
		}
		clean[key] = value
	}
	// Exhausted conflict retries must keep their ask-user policy.
	if any(fields["requiredAction"]) == "ask_user" {
		return clean
	}
	clean["requiredAction"] = textValue("reread")
	message := "目标内容已被其他改动更新，请重新读取后重试"
	if issue == "reread_required" {
		message = rereadMessage
	}
	clean["message"] = textValue(message)
	return clean
}
