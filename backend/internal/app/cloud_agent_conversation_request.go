package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"os"
	"strings"
	"unicode/utf8"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/repository"

	"yingce/backend/internal/agent/conversation"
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
			return CloudAgentRequest{}, kernel.BadAuthRequest("子会话 permissionMode 无效")
		}
		if cloudAgentPermissionRank(args.PermissionMode) > cloudAgentPermissionRank(state.Request.PermissionMode) {
			return CloudAgentRequest{}, kernel.BadAuthRequest("子会话权限不得高于本会话（本会话为 " + state.Request.PermissionMode + "）")
		}
		permissionMode = args.PermissionMode
	}
	if args.ReasoningMode != "" && args.ReasoningMode != "off" && args.ReasoningMode != "auto" && args.ReasoningMode != "deep" {
		return CloudAgentRequest{}, kernel.BadAuthRequest("无效的 Agent 推理模式")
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
			return CloudAgentRequest{}, kernel.BadAuthRequest("conversation_create 不能用 focusNodeTitles：本会话未绑定画布")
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
	text, err := conversation.MessageText(raw)
	if err != nil {
		return "", kernel.BadAuthRequest(err.Error())
	}
	return text, nil
}

const AgentSDKContractVersion = agentruntime.SDKContractVersion

type AgentBusinessScope = agentruntime.BusinessScope

type AgentRuleSnapshot = agentruntime.RuleSnapshot

var cloudAgentID = agentruntime.ExecutionID

func cloudAgentFingerprint(req CloudAgentRequest, parent string) string {
	// Equivalent Canvas Scope and legacy payloads share a retry identity.
	if req.Scope != nil && req.Scope.Type == "canvas" {
		req.Scope = nil
	}
	data, _ := json.Marshal(struct {
		Request CloudAgentRequest
		Parent  string
	}{req, parent})
	return agentruntime.RequestFingerprint(data)
}

func agentBusinessScope(req CloudAgentRequest) AgentBusinessScope {
	if req.Scope != nil {
		return *req.Scope
	}
	return AgentBusinessScope{Type: "canvas", ID: req.CanvasID}
}

func validateAgentBusinessScope(req *CloudAgentRequest) error {
	if req.Scope == nil {
		if req.DramaEpisodeID == "" {
			return nil
		}
		return kernel.BadAuthRequest("剧集分析需要明确的短剧范围")
	}
	if !validAgentScopedRequest(req) {
		err := kernel.BadAuthRequest("Agent 业务范围无效或与画布不一致")
		err.Reason = "agent_scope_invalid"
		return err
	}
	return nil
}

func validAgentScopedRequest(req *CloudAgentRequest) bool {
	if req.Scope.Type == "canvas" {
		return req.Scope.ID == req.CanvasID && req.DramaEpisodeID == ""
	}
	if req.CanvasID != "" || len(req.ContextScope) != 0 || len(req.FocusNodeIDs) != 0 {
		return false
	}
	// 短剧/平台是只读业务：无写工具，只允许 request_approval，不允许提到 auto。
	// 删掉 read_only 权限态后，这条准入不变量改由"业务类型 + 非 auto 模式"表达，
	// 不再依赖已删除的模式名。
	if req.Scope.Type == AgentPlatformBusinessType {
		return req.PermissionMode != "auto" && len(req.SkillIDs) == 0 &&
			validateCloudAgentID(req.Scope.ID, "平台账号 ID", 80) == nil
	}
	if req.Scope.Type != "drama" {
		return validateCloudAgentID(req.Scope.Type, "业务类型", 40) == nil && req.DramaEpisodeID == ""
	}
	return req.PermissionMode != "auto" && validateCloudAgentID(req.Scope.ID, "短剧项目 ID", 36) == nil &&
		(req.DramaEpisodeID == "" || validateCloudAgentID(req.DramaEpisodeID, "短剧集 ID", 36) == nil)
}

func agentSDKAdmissionEnabled(req CloudAgentRequest) error {
	scope := agentBusinessScope(req)
	if (scope.Type == "drama" || scope.Type == AgentPlatformBusinessType) && os.Getenv("CANVAS_AGENT_SDK_BUSINESS_DISABLED") == "true" {
		err := kernel.NewAppError(503, "短剧 Agent 新准入已暂停，已有运行仍可查看或取消")
		err.Reason = "agent_business_admission_disabled"
		return err
	}
	return nil
}

func agentTaskProjectID(req CloudAgentRequest) string {
	return agentBusinessScope(req).ID
}

func agentIdempotencyConflict(message string) error {
	err := kernel.NewAppError(409, message)
	err.Reason = "agent_idempotency_conflict"
	return err
}

func validateCloudAgentRequestModelIDs(req *CloudAgentRequest) error {
	view := cloudAgentRequestValidation(req)
	err := agentruntime.ValidateCloudAgentRequestModelIDs(&view)
	req.SkillIDs = view.SkillIDs
	return err
}

func validateCloudAgentRequestModelRoute(req *CloudAgentRequest) error {
	view := cloudAgentRequestValidation(req)
	err := agentruntime.ValidateCloudAgentRequestModelRoute(&view)
	req.SkillIDs = view.SkillIDs
	return err
}

func validateCloudAgentRequestBudgetBounds(req *CloudAgentRequest) error {
	view := cloudAgentRequestValidation(req)
	err := agentruntime.ValidateCloudAgentRequestBudgetBounds(&view)
	req.SkillIDs = view.SkillIDs
	return err
}

func validateCloudAgentRequestSkills(req *CloudAgentRequest) error {
	view := cloudAgentRequestValidation(req)
	err := agentruntime.ValidateCloudAgentRequestSkills(&view)
	req.SkillIDs = view.SkillIDs
	return err
}

func validateCloudAgentRequest(req *CloudAgentRequest) error {
	if req == nil {
		return kernel.BadAuthRequest("请求不能为空")
	}
	// Checks run in this fixed order; the first failing one is reported.
	for _, check := range []func(*CloudAgentRequest) error{
		validateAgentBusinessScope,
		validateCloudAgentRequestBasics,
		validateCloudAgentRequestModelIDs,
		validateCloudAgentRequestFocus,
		validateCloudAgentRequestModelRoute,
		validateCloudAgentRequestBudgetBounds,
		validateCloudAgentRequestSkills,
		validateCloudAgentRequestScope,
	} {
		if err := check(req); err != nil {
			return err
		}
	}
	return nil
}

func validateCloudAgentRequestBasics(req *CloudAgentRequest) error {
	// IDs and protocol selectors are identifiers, not free-form text. Keep their
	// validation in one place so byte/rune and Unicode handling cannot drift.
	if err := validateCloudAgentID(agentTaskProjectID(*req), "业务对象 ID", 80); err != nil {
		return err
	}
	if req.AgentDefinitionID != "" && validateCloudAgentID(req.AgentDefinitionID, "Agent 配置 ID", 80) != nil {
		return kernel.BadAuthRequest("Agent 配置 ID 无效")
	}
	req.CanvasID = strings.TrimSpace(req.CanvasID)
	if err := validateCloudAgentPrompt(req.Prompt, cloudAgentPromptMaxRunes); err != nil {
		return err
	}
	req.Prompt = strings.TrimSpace(req.Prompt)
	// Historical runs must remain readable and cancellable after workflow retirement.
	if req.Workflow != "" && req.Workflow != "image_to_director" {
		return kernel.BadAuthRequest("无效的 Agent 工作流")
	}
	if err := validateCloudAgentID(req.IdempotencyKey, "幂等键", 128); err != nil || utf8.RuneCountInString(req.IdempotencyKey) < 8 {
		return kernel.BadAuthRequest("需要 8–128 个字符的幂等键")
	}
	if req.PermissionMode != "request_approval" && req.PermissionMode != "auto" {
		return kernel.BadAuthRequest("无效的 Agent 执行权限")
	}
	return nil
}

func validateCloudAgentRequestFocus(req *CloudAgentRequest) error {
	view := canvasruntime.RequestContextValidation{ReasoningMode: req.ReasoningMode, ReasoningModeValid: validCloudAgentReasoningMode(req.ReasoningMode), FocusNodeIDs: req.FocusNodeIDs, ContextScope: req.ContextScope, MaxCredits: req.Budget.MaxCredits}
	err := canvasruntime.ValidateCloudAgentRequestFocus(&view)
	req.FocusNodeIDs = view.FocusNodeIDs
	req.ContextScope = view.ContextScope
	return err
}

func validateCloudAgentRequestScope(req *CloudAgentRequest) error {
	view := canvasruntime.RequestContextValidation{ReasoningMode: req.ReasoningMode, ReasoningModeValid: validCloudAgentReasoningMode(req.ReasoningMode), FocusNodeIDs: req.FocusNodeIDs, ContextScope: req.ContextScope, MaxCredits: req.Budget.MaxCredits}
	err := canvasruntime.ValidateCloudAgentRequestScope(&view)
	req.FocusNodeIDs = view.FocusNodeIDs
	req.ContextScope = view.ContextScope
	return err
}

func cloudAgentRequestValidation(req *CloudAgentRequest) agentruntime.RequestValidation {
	return agentruntime.RequestValidation{Model: req.Model, LogicalModelID: req.LogicalModelID, ChannelID: req.ChannelID, ChannelModelKey: req.ChannelModelKey, SkillIDs: req.SkillIDs, Budget: agentruntime.RequestBudget{MaxCredits: req.Budget.MaxCredits, MaxGenerationTasks: req.Budget.MaxGenerationTasks, MaxVideoSeconds: req.Budget.MaxVideoSeconds, MaxSteps: req.Budget.MaxSteps}}
}

func cloudAgentParentDefinitionMismatch(capabilities *AgentCapabilitySnapshot, id string) bool {
	return capabilities != nil && capabilities.DefinitionID != id
}

type cloudAgentRunScope struct {
	Workspace             *WorkspaceSnapshot
	Skills                []cloudAgentSkill
	ConversationID        string
	ParentID              string
	Prepared              *repository.CloudAgentAdmission
	PresetLookupSnapshots []cloudAgentSkill
	SkillMountParentID    string
	ConversationFacts     *cloudAgentConversationFacts
}

func (s *Service) checkCloudAgentRunRequest(draft *cloudAgentRunDraft) error {
	// These values are resolved from installed Skills by the server. Clients
	// cannot declare a pre-frozen preset or inject its derived notes.
	draft.req.PresetTools, draft.req.PresetSkills, draft.req.PresetNote = nil, nil, ""
	if draft.req.Workflow == "image_to_director" {
		return kernel.BadAuthRequest("图片转导演台工作流已下线：请在图片工具栏使用「生成预演台」，或让 Agent 调用 director 工具")
	}
	if err := validateCloudAgentRequest(&draft.req); err != nil {
		return err
	}
	if draft.userID == "" {
		return kernel.Unauthorized("请先登录")
	}
	definition, err := s.ResolveAgentDefinition(agentBusinessScope(draft.req).Type, draft.req.AgentDefinitionID)
	if err != nil {
		return err
	}
	draft.definition = definition
	// 只读是 profile 的内部态，不占权限模式枚举；冻结进请求供工具编译与提示词裁剪使用。
	draft.req.readOnlyProfile = definition.ReadOnly
	canvas, err := s.authorizeAgentDefinition(definition, draft.userID, draft.req)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return kernel.NotFound("画布不存在或尚未保存到服务端，请先完成画布同步")
		}
		return err
	}
	draft.canvas = canvas
	// subagent 已退役：不再校验子代理授权与写入 carve；权限仅由请求自身的
	// PermissionMode 与注册工具面决定（见 cloud_agent_permission.go）。
	return nil
}
