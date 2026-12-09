package app

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	agentcapability "yingce/backend/internal/agent/capability"
	agentctx "yingce/backend/internal/agent/context"
	agentskill "yingce/backend/internal/agent/skill"
	"yingce/backend/internal/model"
	toolkit "yingce/backend/internal/tools"
)

// 目录装配规则在 internal/tools；这里直接使用该包类型，避免在 agent 作用域
// 重新导出带未类型化 map 的协议类型。
func CloudAgentToolSchemaArtifact() toolkit.AgentToolSchemaArtifact { return backendToolArtifact() }

func CloudAgentToolCount() int { return len(backendToolArtifact().Tools) }

// cloudAgentSchemaArtifactRequests 为每个受支持业务提供一个代表性请求。离线全集
// 是这些请求工具表的并集，平台共同工具只出现一次。
func cloudAgentSchemaArtifactRequests() []CloudAgentRequest {
	canvas := CloudAgentRequest{
		PermissionMode: "auto", ContextScope: []string{"canvas"}, VisionEnabled: true,
		MemoryMode: model.AgentMemoryDocumentModeAuto, WebSearchEnabled: true, SkillIDs: []string{"schema-artifact-skill"},
	}
	canvas.Budget.MaxCredits = 1
	// 短剧顾问是只读业务：目录里不应出现任何写入或画布工具。
	drama := CloudAgentRequest{
		PermissionMode: "request_approval", readOnlyProfile: true, Scope: &AgentBusinessScope{Type: "drama", ID: "schema-artifact-drama"},
		SkillIDs: []string{"schema-artifact-skill"},
	}
	drama.Budget.MaxCredits = 1
	return []CloudAgentRequest{canvas, drama}
}

func backendToolArtifact() toolkit.AgentToolSchemaArtifact {
	requests := cloudAgentSchemaArtifactRequests()
	toolLists := make([][]map[string]any, 0, len(requests))
	for _, request := range requests {
		toolLists = append(toolLists, cloudAgentTools(request))
	}
	return toolkit.CompileAgentToolSchemaArtifact(cloudAgentToolSchemaVersion, toolLists, nativeSkillReadToolSchema())
}

func builtinAgentToolRegistry() map[string]agentToolRegistration {
	catalog := backendToolArtifact().Tools
	readOnly := agentSchemasByName(compileCloudAgentTools(CloudAgentRequest{PermissionMode: "request_approval", readOnlyProfile: true, ContextScope: []string{"canvas"}}))
	registrations := make(map[string]agentToolRegistration, len(catalog))
	for index, schema := range catalog {
		name, _ := cloudAgentToolSchemaIdentity(schema)
		tool := builtinAgentToolPolicy(name)
		tool.name, tool.order, tool.version, tool.schema = name, index, 1, schema
		// These executors now require record-bound selectionId handles. A sealed
		// directory from the old bare-selection contract must not resume them.
		switch name {
		case "model_list", "generate_media", "storyboard", "canvas_preflight":
			tool.version = 2
		}
		tool.readOnlySchema = readOnly[name]
		if err := registerAgentTool(registrations, tool); err != nil {
			panic(err)
		}
	}
	return registrations
}

func agentSchemasByName(tools []map[string]any) map[string]map[string]any {
	schemas := make(map[string]map[string]any, len(tools))
	for _, schema := range tools {
		name, _ := cloudAgentToolSchemaIdentity(schema)
		schemas[name] = schema
	}
	return schemas
}

func builtinAgentToolPolicy(name string) agentToolRegistration {
	tool := agentToolRegistration{businesses: []string{"canvas"}, execute: (*Service).routeCloudAgentToolCall}
	canvas := func(req CloudAgentRequest) bool { return len(req.ContextScope) > 0 }
	switch name {
	case "plan_update", "ask_user", "finish_run", "read":
		tool.platform = true
	case "memory_update":
		tool.platform, tool.writeOnly = true, true
		tool.allowed = func(req CloudAgentRequest) bool {
			return req.MemoryMode == model.AgentMemoryDocumentModeAuto || req.MemoryMode == model.AgentMemoryDocumentModeReview
		}
	case "task_get":
		tool.businesses = []string{"canvas", "drama"}
	case "drama_read_episode":
		tool.businesses = []string{"drama"}
	case "web_search":
		tool.allowed = func(req CloudAgentRequest) bool { return req.WebSearchEnabled }
	case "canvas_inspect_image":
		tool.allowed = func(req CloudAgentRequest) bool { return canvas(req) && req.VisionEnabled }
	case "storyboard":
		tool.allowed = canvas
	// 短剧资产工具只对短剧工作台的集画布披露：能力目录在画布上限内要给画布、
	// 生成工具留空间，自由画布上这两个工具也没有可操作对象。
	case "shortplay_list_assets":
		tool.allowed = func(req CloudAgentRequest) bool { return canvas(req) && req.ShortplayEnabled }
	case "shortplay_asset":
		tool.allowed, tool.writeOnly = func(req CloudAgentRequest) bool { return canvas(req) && req.ShortplayEnabled }, true
	case "model_list", "director", "canvas_list_node_types", "canvas_list_assets", "canvas_read_content",
		"canvas_search_nodes", "canvas_get_state", "canvas_read_batch_table", "canvas":
		tool.allowed = canvas
	case "canvas_undo", "canvas_redo", "canvas_bind_asset", "canvas_create_character",
		"canvas_edit_batch_table", "canvas_apply_ops", "canvas_arrange_nodes", "generate_media",
		"media_batch_control", "canvas_build_board", "canvas_preflight":
		tool.allowed, tool.writeOnly = canvas, true
	// 会话族是基础能力：不要求配方声明（BusinessTools 已登记），任何权限模式都可查状态；
	// 创建与发送写的是别的 run，不参与画布写审批，但只读配置不暴露。
	// 4AI 没有 internal/agent/tool/policy.go：这里的 case 就是该分支 Policy 行的落点。
	case "conversation_status":
		tool.allowed = canvas
		tool.execute = (*Service).dispatchCloudAgentConversationTool
	case "conversation_create", "conversation_send":
		tool.allowed, tool.writeOnly = canvas, true
		tool.execute = (*Service).dispatchCloudAgentConversationTool
	default:
		tool.execute = nil
	}
	return tool
}

func agentCapabilityConfigurationError(message, tool string) error {
	return agentcapability.NewConfigurationError(message, tool)
}

func cloudAgentCanonical(system string, history []providerTextMessage, prompt string, req CloudAgentRequest) canonicalAgentRequest {
	return cloudAgentCanonicalWithTools(system, history, prompt, req, compileCloudAgentTools(req))
}

func cloudAgentCanonicalWithTools(system string, history []providerTextMessage, prompt string, req CloudAgentRequest, tools []map[string]any) canonicalAgentRequest {
	messages := []map[string]any{}
	for _, item := range agentctx.CanonicalMessages(agentctx.CanonicalInput{History: history, Prompt: prompt}) {
		message := map[string]any{"role": item.Role, "content": item.Content}
		if item.AgentContextSource != "" {
			message[cloudAgentContextSourceKey] = item.AgentContextSource
		}
		messages = append(messages, message)
	}
	return canonicalAgentRequest{SystemPrompt: system, Messages: messages, Tools: tools, ToolChoice: "auto", PromptCacheKey: cloudAgentPromptCacheKey(req)}
}

func cloudAgentPromptCacheKey(req CloudAgentRequest) string {
	scope := agentBusinessScope(req)
	return agentctx.PromptCacheKey([]string{
		req.CanvasID,
		scope.Type,
		scope.ID,
		cloudAgentCompilerVersion,
		cloudAgentCapabilitySetVersion,
		req.PermissionMode,
		cloudAgentReasoningMode(req),
		strings.Join(req.ContextScope, ","),
		strings.Join(sortedCloudAgentIDs(req.SkillIDs), ","),
	})
}

// sortedCloudAgentIDs makes the cache-key inputs order-independent.
func sortedCloudAgentIDs(ids []string) []string {
	out := append([]string(nil), ids...)
	sort.Strings(out)
	return out
}

const (
	cloudAgentPromptCacheSchemaVersion = "cloud-agent-prompt-cache/v2"
	cloudAgentToolSchemaVersion        = "cloud-agent-tools/v31"
)

func cloudAgentPromptCacheIdentity(req CloudAgentRequest, policy cloudAgentPolicySnapshot) string {
	parts := []string{
		cloudAgentPromptCacheSchemaVersion, cloudAgentToolSchemaVersion, cloudAgentPromptCacheKey(req),
		policy.SystemPolicyID, fmt.Sprint(policy.SystemPolicyVersion), policy.SystemPolicyHash,
		policy.MediaPolicyID, fmt.Sprint(policy.MediaPolicyVersion), policy.MediaPolicyHash,
		policy.CapabilitySetHash,
		req.ChannelID, req.ChannelModelKey, req.Model, req.LogicalModelID,
		strings.Join(req.ContextScope, ","), strings.Join(sortedCloudAgentIDs(req.SkillIDs), ","),
	}
	return strings.Join(parts, "\x00")
}

func cloudAgentPromptCacheKeyForRequest(canvasID, identity, system string, tools []map[string]any) string {
	raw, err := json.Marshal(tools)
	if err != nil {
		return cloudAgentPromptCacheKey(CloudAgentRequest{CanvasID: canvasID})
	}
	key, err := agentctx.PromptPrefixCacheKey(identity, system, raw)
	if err != nil {
		return cloudAgentPromptCacheKey(CloudAgentRequest{CanvasID: canvasID})
	}
	return key
}

func cloudAgentTools(req CloudAgentRequest) []map[string]any {
	return compileCloudAgentTools(req)
}

func compileCloudAgentToolsForRuntime(req CloudAgentRequest, runtimeMode string) []map[string]any {
	tools := compileCloudAgentTools(req)
	if runtimeMode == cloudAgentSkillRuntimeNative {
		tools = append(tools, nativeSkillReadToolSchema())
	}
	return tools
}

func nativeSkillReadToolSchema() map[string]any {
	var schema map[string]any
	if err := json.Unmarshal(agentskill.ReadToolSchema(piNativeSkillReadMaxRunes), &schema); err != nil {
		panic(err)
	}
	return schema
}

func CloudAgentSupportedToolNames() []string {
	// 平台支持的工具全集：覆盖每个受支持业务的目录并集，含只在特定条件下暴露的工具
	// （图片输入能力、长期记忆开启）。同一平台工具只出现一次。
	requests := cloudAgentSchemaArtifactRequests()
	for index := range requests {
		requests[index].Budget.MaxGenerationTasks = 1
	}
	names := []string{}
	seen := map[string]bool{}
	for _, request := range requests {
		for _, tool := range compileCloudAgentToolsForRuntime(request, cloudAgentSkillRuntimeNative) {
			function, _ := tool["function"].(map[string]any)
			name, ok := function["name"].(string)
			if !ok || seen[name] {
				continue
			}
			seen[name] = true
			names = append(names, name)
		}
	}
	return names
}
