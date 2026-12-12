package app

import "yingce/backend/internal/provider/text"

// readableAgentToolMentions 把发给模型的文本里 @[tool:type:ID:label:icon] 的标签从
// encodeURIComponent 形式还原成可读文字。规则本体在 internal/provider/text。
func readableAgentToolMentions(value string) string {
	return text.ReadableToolMentions(value)
}

func readableAgentMessages(messages []map[string]interface{}) []map[string]interface{} {
	return text.ReadableMessages(messages)
}
