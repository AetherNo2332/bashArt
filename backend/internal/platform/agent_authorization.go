package platform

import (
	"strings"
	"yingce/backend/internal/agent/promptcontract"
	"yingce/backend/internal/kernel"
)

func AuthorizeAgent(userID, scopeType, scopeID string) error {
	if strings.TrimSpace(userID) == "" || scopeType != AgentPlatformBusinessType || scopeID != userID {
		return kernel.NotFound("平台 Agent 会话不存在")
	}
	return nil
}

func AgentPromptPolicy(profilesEnabled bool) promptcontract.BusinessPolicy {
	if profilesEnabled {
		return promptcontract.BusinessPolicy{}
	}
	text := "\n本轮是普通创作平台对话。只使用已披露的运行控制工具；没有画布、短剧、文件、媒体生成或业务读写权限。不要把普通聊天描述成已修改作品或已提交任务。\n"
	return promptcontract.BusinessPolicy{Suffix: text, Rules: []promptcontract.RuleSnapshot{{Source: AgentPlatformBusinessType, Revision: 1, Text: text}}, SegmentLabel: "普通平台对话边界", SegmentText: text}
}
