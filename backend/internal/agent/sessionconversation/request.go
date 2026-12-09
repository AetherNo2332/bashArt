// Package sessionconversation owns conversation requests and history use cases.
package sessionconversation

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"yingce/backend/internal/agent/conversation"
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

var ErrUnavailable = errors.New("Agent conversation port is not configured")

type CreateArgs struct {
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

type FocusResolver interface {
	ResolveFocusTitles(userID, scopeID string, titles []string) ([]string, error)
}

func CreateRequest(resolver FocusResolver, userID, runID string, parent runtime.CloudAgentRequest, args CreateArgs, name, prompt string) (runtime.CloudAgentRequest, error) {
	permission := parent.PermissionMode
	if args.PermissionMode != "" {
		if conversation.PermissionRank(args.PermissionMode) < 0 {
			return runtime.CloudAgentRequest{}, kernel.BadAuthRequest("子会话 permissionMode 无效")
		}
		if conversation.PermissionRank(args.PermissionMode) > conversation.PermissionRank(permission) {
			return runtime.CloudAgentRequest{}, kernel.BadAuthRequest("子会话权限不得高于本会话（本会话为 " + permission + "）")
		}
		permission = args.PermissionMode
	}
	if args.ReasoningMode != "" && args.ReasoningMode != "off" && args.ReasoningMode != "auto" && args.ReasoningMode != "deep" {
		return runtime.CloudAgentRequest{}, kernel.BadAuthRequest("无效的 Agent 推理模式")
	}
	req := parent
	req.Prompt, req.PermissionMode = prompt, permission
	req.IdempotencyKey = conversation.CreateIdempotencyKey(runID, name)
	req.VisionEnabled = false
	if args.ReasoningMode != "" {
		req.ReasoningMode = args.ReasoningMode
	}
	SelectModel(&req, args)
	req.SkillIDs = append([]string(nil), args.SkillIDs...)
	req.PresetTools, req.PresetSkills, req.PresetNote = nil, nil, ""
	req.TaskProfile = strings.TrimSpace(args.TaskProfile)
	req.Prewarm, req.PrewarmItems, req.SkillMountChange = "", nil, nil
	if len(bytes.TrimSpace(args.Prewarm)) > 0 {
		if err := json.Unmarshal(args.Prewarm, &req.Prewarm); err != nil {
			return runtime.CloudAgentRequest{}, err
		}
	}
	req.FocusNodeIDs = nil
	if len(args.FocusNodeTitles) > 0 {
		if parent.CanvasID == "" {
			return runtime.CloudAgentRequest{}, kernel.BadAuthRequest("conversation_create 不能用 focusNodeTitles：本会话未绑定画布")
		}
		if nilPort(resolver) {
			return runtime.CloudAgentRequest{}, ErrUnavailable
		}
		ids, err := resolver.ResolveFocusTitles(userID, parent.CanvasID, args.FocusNodeTitles)
		if err != nil {
			return runtime.CloudAgentRequest{}, err
		}
		req.FocusNodeIDs = ids
	}
	return req, nil
}

func SelectModel(req *runtime.CloudAgentRequest, args CreateArgs) {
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
