package runtime

import (
	"encoding/json"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
	"yingce/backend/internal/kernel"
)

func Fingerprint(req CloudAgentRequest, parent string) string {
	if req.Scope != nil && req.Scope.Type == "canvas" {
		req.Scope = nil
	}
	data, _ := json.Marshal(struct {
		Request CloudAgentRequest
		Parent  string
	}{req, parent})
	return RequestFingerprint(data)
}

func BusinessScopeFor(req CloudAgentRequest) BusinessScope {
	if req.Scope != nil {
		return *req.Scope
	}
	return BusinessScope{Type: "canvas", ID: req.CanvasID}
}

func ValidateBusinessScope(req *CloudAgentRequest) error {
	if req.Scope == nil {
		if req.DramaEpisodeID == "" {
			return nil
		}
		return kernel.BadAuthRequest("剧集分析需要明确的短剧范围")
	}
	if !ValidScopedRequest(req) {
		err := kernel.BadAuthRequest("Agent 业务范围无效或与画布不一致")
		err.Reason = "agent_scope_invalid"
		return err
	}
	return nil
}

func ValidScopedRequest(req *CloudAgentRequest) bool {
	if req.Scope.Type == "canvas" {
		return req.Scope.ID == req.CanvasID && req.DramaEpisodeID == ""
	}
	if req.CanvasID != "" || len(req.ContextScope) != 0 || len(req.FocusNodeIDs) != 0 {
		return false
	}
	if req.Scope.Type == "platform" {
		return req.PermissionMode != "auto" && len(req.SkillIDs) == 0 &&
			ValidateIdentifier(req.Scope.ID, "平台账号 ID", 80) == nil
	}
	if req.Scope.Type != "drama" {
		return ValidateIdentifier(req.Scope.Type, "业务类型", 40) == nil && req.DramaEpisodeID == ""
	}
	return req.PermissionMode != "auto" && ValidateIdentifier(req.Scope.ID, "短剧项目 ID", 36) == nil &&
		(req.DramaEpisodeID == "" || ValidateIdentifier(req.DramaEpisodeID, "短剧集 ID", 36) == nil)
}

func SDKAdmissionEnabled(req CloudAgentRequest) error {
	scope := BusinessScopeFor(req)
	if (scope.Type == "drama" || scope.Type == "platform") && os.Getenv("CANVAS_AGENT_SDK_BUSINESS_DISABLED") == "true" {
		err := kernel.NewAppError(503, "短剧 Agent 新准入已暂停，已有运行仍可查看或取消")
		err.Reason = "agent_business_admission_disabled"
		return err
	}
	return nil
}

func TaskProjectID(req CloudAgentRequest) string {
	return BusinessScopeFor(req).ID
}

func IdempotencyConflict(message string) error {
	err := kernel.NewAppError(409, message)
	err.Reason = "agent_idempotency_conflict"
	return err
}

func ValidateRequestModelIDs(req *CloudAgentRequest) error {
	view := RequestValidationFor(req)
	err := ValidateCloudAgentRequestModelIDs(&view)
	req.SkillIDs = view.SkillIDs
	return err
}

func ValidateRequestModelRoute(req *CloudAgentRequest) error {
	view := RequestValidationFor(req)
	err := ValidateCloudAgentRequestModelRoute(&view)
	req.SkillIDs = view.SkillIDs
	return err
}

func ValidateRequestBudgetBounds(req *CloudAgentRequest) error {
	view := RequestValidationFor(req)
	err := ValidateCloudAgentRequestBudgetBounds(&view)
	req.SkillIDs = view.SkillIDs
	return err
}

func ValidateRequestSkills(req *CloudAgentRequest) error {
	view := RequestValidationFor(req)
	err := ValidateCloudAgentRequestSkills(&view)
	req.SkillIDs = view.SkillIDs
	return err
}

func ValidateRequestBasics(req *CloudAgentRequest) error {
	if err := ValidateIdentifier(TaskProjectID(*req), "业务对象 ID", 80); err != nil {
		return err
	}
	if req.AgentDefinitionID != "" && ValidateIdentifier(req.AgentDefinitionID, "Agent 配置 ID", 80) != nil {
		return kernel.BadAuthRequest("Agent 配置 ID 无效")
	}
	req.CanvasID = strings.TrimSpace(req.CanvasID)
	if err := ValidatePrompt(req.Prompt, 16000); err != nil {
		return err
	}
	req.Prompt = strings.TrimSpace(req.Prompt)
	if req.Workflow != "" && req.Workflow != "image_to_director" {
		return kernel.BadAuthRequest("无效的 Agent 工作流")
	}
	if err := ValidateIdentifier(req.IdempotencyKey, "幂等键", 128); err != nil || utf8.RuneCountInString(req.IdempotencyKey) < 8 {
		return kernel.BadAuthRequest("需要 8–128 个字符的幂等键")
	}
	if req.PermissionMode != "request_approval" && req.PermissionMode != "auto" {
		return kernel.BadAuthRequest("无效的 Agent 执行权限")
	}
	return nil
}

func RequestValidationFor(req *CloudAgentRequest) RequestValidation {
	return RequestValidation{Model: req.Model, LogicalModelID: req.LogicalModelID, ChannelID: req.ChannelID, ChannelModelKey: req.ChannelModelKey, SkillIDs: req.SkillIDs, Budget: RequestBudget{MaxCredits: req.Budget.MaxCredits, MaxGenerationTasks: req.Budget.MaxGenerationTasks, MaxVideoSeconds: req.Budget.MaxVideoSeconds, MaxSteps: req.Budget.MaxSteps}}
}
func ValidatePrompt(value string, maxRunes int) error {
	if !utf8.ValidString(value) || strings.TrimSpace(value) == "" || utf8.RuneCountInString(strings.TrimSpace(value)) > maxRunes {
		return kernel.BadAuthRequest("需要有效画布和 1–16000 个字符的提示词")
	}
	for _, r := range value {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return kernel.BadAuthRequest("提示词不能包含控制字符")
		}
	}
	return nil
}
