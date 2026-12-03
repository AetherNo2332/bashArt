package app

import (
	"regexp"
	"strings"
)

// 模型边界的版本令牌清洗。内部实现（读账本、写前置校验、版本链、UI 事件）允许
// 继续携带令牌；只有进入 Canonical.Messages 的那一份被剥离，并把令牌值静默记到
// ServerSnapshotHashes 供写调用执行时注入。权威始终在服务端读账本。
var cloudAgentModelTokenKeys = map[string]bool{
	"snapshot": true, "snapshothash": true, "beforesnapshothash": true,
	"aftersnapshothash": true, "canvassnapshothash": true, "mediasnapshothash": true,
	"expectedscenehash": true, "scenehash": true,
}

// cloudAgentTokenKeyName 把键归一成只看字母的形态，兼容 camelCase / snake_case / 大小写变体。
func cloudAgentTokenKeyName(key string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(key) {
		if r >= 'a' && r <= 'z' {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func cloudAgentIsModelTokenKey(key string) bool {
	return cloudAgentModelTokenKeys[cloudAgentTokenKeyName(key)]
}

// 文本里的令牌形态（含 stale_snapshot 这类 issue 名）也属于模型可见面，统一抹掉。
var cloudAgentTokenInText = regexp.MustCompile(`(?i)[A-Za-z0-9_]*snapshot[A-Za-z0-9_]*`)
var cloudAgentRepeatedSpace = regexp.MustCompile(` {2,}`)

func cloudAgentScrubTokenText(text string) string {
	cleaned := cloudAgentTokenInText.ReplaceAllString(text, "")
	cleaned = strings.ReplaceAll(cleaned, "版本令牌", "")
	return strings.TrimSpace(cloudAgentRepeatedSpace.ReplaceAllString(cleaned, " "))
}

// cloudAgentScrubModelValue 递归剥离所有版本令牌键，并顺带清理字符串值里的令牌字样。
// 嵌套令牌一律只剥离不记账；顶层令牌由 cloudAgentRecordTopLevelTokens 静默记录。
func cloudAgentScrubModelValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			if cloudAgentIsModelTokenKey(key) {
				continue
			}
			out[key] = cloudAgentScrubModelValue(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, item := range typed {
			out[index] = cloudAgentScrubModelValue(item)
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, len(typed))
		for index, item := range typed {
			out[index] = cloudAgentScrubModelValue(item).(map[string]any)
		}
		return out
	case string:
		return cloudAgentScrubTokenText(typed)
	default:
		return value
	}
}

// cloudAgentRecordTopLevelTokens 在剥离前静默记下该工具交付的令牌值。
func cloudAgentRecordTopLevelTokens(state *cloudAgentRuntime, fields map[string]any) {
	if state == nil {
		return
	}
	for key, item := range fields {
		name := cloudAgentTokenKeyName(key)
		if name == "snapshot" || !cloudAgentModelTokenKeys[name] {
			continue
		}
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" || strings.HasPrefix(text, "<") ||
			cloudAgentTokenKeyName(text) == name {
			continue
		}
		if state.ServerSnapshotHashes == nil {
			state.ServerSnapshotHashes = map[string]string{}
		}
		state.ServerSnapshotHashes[name] = text
	}
}

// cloudAgentRewriteModelStale 把"快照过期"的模型可见错误换成语义提示：模型不需要知道
// 令牌字段名，只要知道要重读目标再提交。内部错误类型与事件载荷保持原样。
func cloudAgentRewriteModelStale(fields map[string]any, issue string) map[string]any {
	clean := make(map[string]any, len(fields)+2)
	for key, value := range fields {
		switch key {
		case "field", "issue", "guidance", "parameters", "argumentHints", "exampleArguments", "retryArgumentsPatch":
			continue
		}
		clean[key] = value
	}
	// Exhausted environment-conflict retries must still ask the user. Scrubbing
	// the internal token vocabulary must not reset the retry policy.
	if fields["requiredAction"] != "ask_user" {
		clean["requiredAction"] = "reread"
	} else {
		return clean
	}
	if issue == "reread_required" {
		clean["message"] = cloudAgentRereadTargetMessage
	} else {
		clean["message"] = "目标内容已被其他改动更新，请重新读取后重试"
	}
	return clean
}
