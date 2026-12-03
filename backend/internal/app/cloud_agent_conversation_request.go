package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/model"
)

type cloudAgentConversationCreateArgs struct {
	Name            string          `json:"name"`
	Prompt          string          `json:"prompt"`
	Model           string          `json:"model"`
	LogicalModelID  string          `json:"logicalModelId"`
	ChannelID       string          `json:"channelId"`
	ChannelModelKey string          `json:"channelModelKey"`
	ReasoningMode   string          `json:"reasoningMode"`
	PermissionMode  string          `json:"permissionMode"`
	TaskProfile     string          `json:"taskProfile"`
	SkillIDs        []string        `json:"skillIds"`
	FocusNodeTitles []string        `json:"focusNodeTitles"`
	Prewarm         json.RawMessage `json:"prewarm"`
}

func (s *Service) cloudAgentConversationCreateRequest(run *model.CloudAgentExecution, state *cloudAgentRuntime, args cloudAgentConversationCreateArgs, name, prompt string) (CloudAgentRequest, error) {
	permissionMode := state.Request.PermissionMode
	if args.PermissionMode != "" {
		if cloudAgentPermissionRank(args.PermissionMode) < 0 {
			return CloudAgentRequest{}, BadAuthRequest("子会话 permissionMode 无效")
		}
		if cloudAgentPermissionRank(args.PermissionMode) > cloudAgentPermissionRank(state.Request.PermissionMode) {
			return CloudAgentRequest{}, BadAuthRequest("子会话权限不得高于本会话（本会话为 " + state.Request.PermissionMode + "）")
		}
		permissionMode = args.PermissionMode
	}
	if args.ReasoningMode != "" && args.ReasoningMode != "off" && args.ReasoningMode != "auto" && args.ReasoningMode != "deep" {
		return CloudAgentRequest{}, BadAuthRequest("无效的 Agent 推理模式")
	}
	req := state.Request
	req.Prompt = prompt
	req.PermissionMode = permissionMode
	req.IdempotencyKey = cloudAgentConversationCreateIdempotencyKey(run.ID, name)
	// 预算、渠道与画布一律继承父会话；视觉能力由服务端按本轮渠道模型合同重新推导。
	req.VisionEnabled = false
	if args.ReasoningMode != "" {
		req.ReasoningMode = args.ReasoningMode
	}
	cloudAgentConversationSelectModel(&req, args)
	// 技能挂载必须显式指定，不继承父会话清单。
	req.SkillIDs = nil
	req.PresetTools, req.PresetSkills, req.PresetNote = nil, nil, ""
	req.TaskProfile = strings.TrimSpace(args.TaskProfile)
	req.Prewarm, req.PrewarmItems, req.SkillMountChange = "", nil, nil
	if len(bytes.TrimSpace(args.Prewarm)) > 0 {
		if err := json.Unmarshal(args.Prewarm, &req.Prewarm); err != nil {
			return CloudAgentRequest{}, err
		}
	}
	if len(args.SkillIDs) > 0 {
		req.SkillIDs = args.SkillIDs
	}
	// 聚焦节点不继承父会话；标题由服务端解析成 ID。
	req.FocusNodeIDs = nil
	if len(args.FocusNodeTitles) > 0 {
		if state.Request.CanvasID == "" {
			return CloudAgentRequest{}, BadAuthRequest("conversation_create 不能用 focusNodeTitles：本会话未绑定画布")
		}
		focusNodeIDs, err := s.cloudAgentResolveConversationFocusTitles(run.UserID, state.Request.CanvasID, args.FocusNodeTitles)
		if err != nil {
			return CloudAgentRequest{}, err
		}
		req.FocusNodeIDs = focusNodeIDs
	}
	return req, nil
}

func cloudAgentConversationSelectModel(req *CloudAgentRequest, args cloudAgentConversationCreateArgs) {
	if args.LogicalModelID != "" {
		req.LogicalModelID = args.LogicalModelID
		req.ChannelID, req.ChannelModelKey, req.Model = "", "", args.Model
	} else if args.ChannelID != "" || args.ChannelModelKey != "" {
		req.LogicalModelID = ""
		if args.ChannelID != "" {
			req.ChannelID = args.ChannelID
		}
		if args.ChannelModelKey != "" {
			req.ChannelModelKey = args.ChannelModelKey
		}
		if args.Model != "" {
			req.Model = args.Model
		}
	} else if args.Model != "" {
		req.Model = args.Model
		if req.ChannelModelKey != "" {
			req.ChannelModelKey = args.Model
		}
	}
}

func cloudAgentConversationMessageText(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", BadAuthRequest("消息内容不能为空")
	}
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return "", BadAuthRequest("消息内容包含无效字符")
	}
	if utf8.RuneCountInString(text) > cloudAgentConversationMessageMaxRunes {
		return "", BadAuthRequest("消息内容过长（上限 " + fmt.Sprint(cloudAgentConversationMessageMaxRunes) + " 字符）")
	}
	return text, nil
}
