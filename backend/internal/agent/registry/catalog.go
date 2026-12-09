package registry

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"yingce/backend/internal/agent/capability"
	agentcontext "yingce/backend/internal/agent/context"
	agentruntime "yingce/backend/internal/agent/runtime"
)

type BuiltinPolicy struct {
	Businesses                                    []string
	Platform, WriteOnly, Executable, Conversation bool
	Gate                                          string
	Version                                       int
}

func BuiltinTool(name string) BuiltinPolicy {
	p := BuiltinPolicy{Businesses: []string{"canvas"}, Executable: true, Version: 1}
	switch name {
	case "plan_update", "ask_user", "finish_run", "read":
		p.Platform = true
	case "memory_update":
		p.Platform, p.WriteOnly, p.Gate = true, true, "memory"
	case "task_get":
		p.Businesses = []string{"canvas", "drama"}
	case "drama_read_episode":
		p.Businesses = []string{"drama"}
	case "web_search":
		p.Gate = "web"
	case "canvas_inspect_image":
		p.Gate = "vision"
	case "storyboard":
		p.Gate = "canvas"
	case "shortplay_list_assets":
		p.Gate = "shortplay"
	case "shortplay_asset":
		p.Gate, p.WriteOnly = "shortplay", true
	case "model_list", "director", "canvas_list_node_types", "canvas_list_assets", "canvas_read_content", "canvas_search_nodes", "canvas_get_state", "canvas_read_batch_table", "canvas":
		p.Gate = "canvas"
	case "canvas_undo", "canvas_redo", "canvas_bind_asset", "canvas_create_character", "canvas_edit_batch_table", "canvas_apply_ops", "canvas_arrange_nodes", "generate_media", "media_batch_control", "canvas_build_board", "canvas_preflight":
		p.Gate, p.WriteOnly = "canvas", true
	case "conversation_status":
		p.Gate, p.Conversation = "canvas", true
	case "conversation_create", "conversation_send":
		p.Gate, p.WriteOnly, p.Conversation = "canvas", true, true
	default:
		p.Executable = false
	}
	switch name {
	case "model_list", "generate_media", "storyboard", "canvas_preflight":
		p.Version = 2
	}
	return p
}
func (p BuiltinPolicy) Allowed(req agentruntime.CloudAgentRequest) bool {
	canvas := len(req.ContextScope) > 0
	switch p.Gate {
	case "memory":
		return req.MemoryMode == "auto" || req.MemoryMode == "review"
	case "web":
		return req.WebSearchEnabled
	case "vision":
		return canvas && req.VisionEnabled
	case "canvas":
		return canvas
	case "shortplay":
		return canvas && req.ShortplayEnabled
	}
	return true
}
func ArtifactRequests() []agentruntime.CloudAgentRequest {
	canvas := agentruntime.CloudAgentRequest{PermissionMode: "auto", ContextScope: []string{"canvas"}, VisionEnabled: true, MemoryMode: "auto", WebSearchEnabled: true, SkillIDs: []string{"schema-artifact-skill"}}
	canvas.Budget.MaxCredits = 1
	drama := agentruntime.CloudAgentRequest{PermissionMode: "request_approval", ReadOnlyProfile: true, Scope: &agentruntime.BusinessScope{Type: "drama", ID: "schema-artifact-drama"}, SkillIDs: []string{"schema-artifact-skill"}}
	drama.Budget.MaxCredits = 1
	return []agentruntime.CloudAgentRequest{canvas, drama}
}
func SortedIDs(ids []string) []string {
	out := append([]string(nil), ids...)
	sort.Strings(out)
	return out
}

const PromptCacheSchemaVersion = "cloud-agent-prompt-cache/v2"
const ToolSchemaVersion = "cloud-agent-tools/v31"

func PromptKey(req agentruntime.CloudAgentRequest, scope agentruntime.BusinessScope, compiler, capabilityVersion, reasoning string) string {
	return agentcontext.PromptCacheKey([]string{req.CanvasID, scope.Type, scope.ID, compiler, capabilityVersion, req.PermissionMode, reasoning, strings.Join(req.ContextScope, ","), strings.Join(SortedIDs(req.SkillIDs), ",")})
}

type CachePolicy struct {
	SystemPolicyID                     string
	SystemPolicyVersion                int
	SystemPolicyHash                   string
	MediaPolicyID                      string
	MediaPolicyVersion                 int
	MediaPolicyHash, CapabilitySetHash string
}

func CacheIdentity(req agentruntime.CloudAgentRequest, policy CachePolicy, key string) string {
	return strings.Join([]string{PromptCacheSchemaVersion, ToolSchemaVersion, key, policy.SystemPolicyID, fmt.Sprint(policy.SystemPolicyVersion), policy.SystemPolicyHash, policy.MediaPolicyID, fmt.Sprint(policy.MediaPolicyVersion), policy.MediaPolicyHash, policy.CapabilitySetHash, req.ChannelID, req.ChannelModelKey, req.Model, req.LogicalModelID, strings.Join(req.ContextScope, ","), strings.Join(SortedIDs(req.SkillIDs), ",")}, "\x00")
}
func CacheKey(identity, system string, tools json.RawMessage, fallback string) string {
	key, err := agentcontext.PromptPrefixCacheKey(identity, system, tools)
	if err != nil {
		return fallback
	}
	return key
}
func FilterSchemas(schemas []json.RawMessage, caps *capability.Snapshot) ([]json.RawMessage, error) {
	if caps == nil {
		return schemas, nil
	}
	out := make([]json.RawMessage, 0, len(schemas))
	for _, raw := range schemas {
		var schema struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			return nil, err
		}
		if caps.Tools[schema.Function.Name] != 0 {
			out = append(out, raw)
		}
	}
	return out, nil
}
func SupportedNames(compile func(agentruntime.CloudAgentRequest) []json.RawMessage) []string {
	if compile == nil {
		return nil
	}
	names := []string{}
	seen := map[string]bool{}
	requests := ArtifactRequests()
	for _, req := range requests {
		req.Budget.MaxGenerationTasks = 1
		for _, raw := range compile(req) {
			var schema struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			}
			if json.Unmarshal(raw, &schema) != nil || schema.Function.Name == "" || seen[schema.Function.Name] {
				continue
			}
			seen[schema.Function.Name] = true
			names = append(names, schema.Function.Name)
		}
	}
	return names
}
