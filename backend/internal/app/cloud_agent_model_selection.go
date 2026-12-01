package app

import (
	"encoding/json"
	"fmt"
	"strings"

	"yingce/backend/internal/model"
)

// Keep cross-field validation server-side rather than adding provider-specific
// root schema combinators. The same contract is advertised by both media tools.
var cloudAgentModelSelectionDescription = cloudAgentToolText("model_selection")

// applyCloudAgentProjectDefaultModel only fills a selection when the Agent did
// not send any model-selection field at all. An explicitly empty, partial, or
// null selection remains invalid so a malformed tool call cannot silently turn
// into a different model.
func (s *Service) applyCloudAgentProjectDefaultModel(run *model.CloudAgentExecution, state *cloudAgentRuntime, raw string, a *cloudAgentMediaArgs) (bool, error) {
	if s == nil || s.repo == nil || run == nil || state == nil || a == nil || cloudAgentModelSelectionProvided(raw) {
		return false, nil
	}
	a.Mode = strings.ToLower(strings.TrimSpace(a.Mode))
	if a.Mode != "image" && a.Mode != "video" || strings.TrimSpace(state.Request.CanvasID) == "" {
		return false, nil
	}
	defaultModel, err := s.cloudAgentDefaultModelFor(run.UserID, state.Request.CanvasID, a.Mode)
	if err != nil || defaultModel == "" {
		return false, err
	}
	access, err := s.userGroupAccess(run.UserID)
	if err != nil {
		return false, err
	}

	if channelID, channelModelKey, ok := splitCloudAgentChannelModel(defaultModel); ok {
		return s.matchCloudAgentDefaultChannelModel(access, channelID, channelModelKey, a)
	}
	return s.matchCloudAgentDefaultLogicalModel(access, defaultModel, a)
}

// cloudAgentDefaultModelFor reads the canvas project's default image or video
// model; "" means the canvas has no project or no default for this mode.
func (s *Service) cloudAgentDefaultModelFor(userID, canvasID, mode string) (string, error) {
	canvas, err := s.repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(canvas.ProjectID) == "" {
		return "", nil
	}
	project, err := s.repo.ProjectForUser(userID, canvas.ProjectID)
	if err != nil {
		return "", err
	}
	defaultModel := strings.TrimSpace(project.DefaultImageModel)
	if mode == "video" {
		defaultModel = strings.TrimSpace(project.DefaultVideoModel)
	}
	return defaultModel, nil
}

func (s *Service) matchCloudAgentDefaultChannelModel(access *userGroupAccess, channelID, channelModelKey string, a *cloudAgentMediaArgs) (bool, error) {
	catalog, catalogErr := s.ModelCatalog(access, nil)
	if catalogErr != nil {
		return false, catalogErr
	}
	for _, channel := range catalog.Channels {
		if channel.ID != channelID {
			continue
		}
		for _, channelModel := range channel.Models {
			if channelModel.ModelKey == channelModelKey && channelModel.Available && normalizeCapability(channelModel.Capability) == a.Mode {
				a.ChannelID, a.ChannelModelKey, a.ServerResolved = channelID, channelModelKey, true
				return true, nil
			}
		}
	}
	return false, fmt.Errorf("项目默认%s模型不可用或能力不匹配，请在项目设置中重新选择模型", cloudAgentModeLabel(a.Mode))
}

func (s *Service) matchCloudAgentDefaultLogicalModel(access *userGroupAccess, defaultModel string, a *cloudAgentMediaArgs) (bool, error) {
	logicalModels, err := s.PublicLogicalModels(access, nil)
	if err != nil {
		return false, err
	}
	for _, logicalModel := range logicalModels {
		if logicalModel.ID == defaultModel && logicalModel.Available && normalizeCapability(logicalModel.Capability) == a.Mode {
			a.LogicalModelID, a.ServerResolved = defaultModel, true
			return true, nil
		}
	}
	return false, fmt.Errorf("项目默认%s模型不可用或能力不匹配，请在项目设置中重新选择模型", cloudAgentModeLabel(a.Mode))
}

func (s *Service) cloudAgentMediaModelName(a cloudAgentMediaArgs) (string, error) {
	if !cloudAgentGenerationModeSupported(a.Mode) {
		return "", BadAuthRequest("生成模式当前不受 Agent 支持")
	}
	// 只把模型标识翻译成展示名，不做授权；授权在任务准入和账单预留中按用户分组完成。
	access, err := s.systemGroupAccess()
	if err != nil {
		return "", err
	}
	if a.LogicalModelID != "" {
		models, err := s.PublicLogicalModels(access, nil)
		if err != nil {
			return "", err
		}
		for _, m := range models {
			if m.ID == a.LogicalModelID && m.Available && normalizeCapability(m.Capability) == normalizeCapability(a.Mode) {
				return m.Name, nil
			}
		}
		return "", BadAuthRequest("模型目录已变化，请重新读取目录并询问用户选择模型")
	}
	catalog, err := s.ModelCatalog(access, nil)
	if err != nil {
		return "", err
	}
	for _, channel := range catalog.Channels {
		if channel.ID != a.ChannelID {
			continue
		}
		for _, m := range channel.Models {
			if m.ModelKey == a.ChannelModelKey && m.Available && normalizeCapability(m.Capability) == normalizeCapability(a.Mode) {
				return m.DisplayName, nil
			}
		}
	}
	return "", BadAuthRequest("模型目录已变化，请重新读取目录并询问用户选择模型")
}

func cloudAgentModelSelectionProvided(raw string) bool {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil || fields == nil {
		return true
	}
	for _, field := range []string{"selectionId", "logicalModelId", "channelId", "channelModelKey"} {
		if _, ok := fields[field]; ok {
			return true
		}
	}
	return false
}

func splitCloudAgentChannelModel(value string) (string, string, bool) {
	channelID, channelModelKey, ok := strings.Cut(strings.TrimSpace(value), "::")
	channelID, channelModelKey = strings.TrimSpace(channelID), strings.TrimSpace(channelModelKey)
	return channelID, channelModelKey, ok && channelID != "" && channelModelKey != ""
}

func cloudAgentModeLabel(mode string) string {
	if mode == "video" {
		return "视频"
	}
	return "图片"
}

// validateCloudAgentModelSelection 校验并**归一化**模型选择。
//
// Agent 表面只有 selectionId 一种显式选择：它按渠道模型记录身份解析成当前的渠道与
// 模型键，下游代码只看到归一化后的内部字段。旧三字段入参不再是可选方式：模型发来的
// 旧入参返回可识别的 model_query_required，要求重新查询；服务端自己解析的默认模型
// （serverDefault）与内部重放（_serverResolved）不受此限。
func (s *Service) validateCloudAgentModelSelection(userID, raw string, a *cloudAgentMediaArgs, serverDefaultFlags ...bool) error {
	serverDefault := len(serverDefaultFlags) > 0 && serverDefaultFlags[0]
	if err := validateCloudAgentModelSelectionFields(raw); err != nil {
		return err
	}
	if serverDefault || cloudAgentSelectionServerResolved(raw) {
		return validateCloudAgentResolvedSelection(a)
	}
	if a.SelectionID == "" {
		if legacy := firstCloudAgentLegacySelectionField(raw); legacy != "" {
			return cloudAgentModelQueryRequired(legacy, "该字段已不再是模型选择方式；请先调用 model_list，再把返回的 selectionId 原样传入")
		}
		return cloudAgentModelQueryRequired("selectionId", "缺少模型选择：请先调用 model_list，选择返回的 selectionId；仅当调用允许省略模型时才使用项目默认模型")
	}
	if a.LogicalModelID != "" || a.ChannelID != "" || a.ChannelModelKey != "" {
		return cloudAgentFieldError("selectionId", "mutually_exclusive", "模型选择冲突：selectionId 与其他模型选择字段不得混用，只能给 selectionId")
	}
	selection, err := s.resolveCloudAgentSelectionID(userID, a.SelectionID)
	if err != nil {
		return err
	}
	a.LogicalModelID, a.ChannelID, a.ChannelModelKey = selection.LogicalModelID, selection.ChannelID, selection.ChannelModelKey
	return nil
}

// firstCloudAgentLegacySelectionField 返回旧选择字段中第一个被显式给出的字段名，
// 用于把旧调用引导到重新查询；null 与空串不算显式选择。
func firstCloudAgentLegacySelectionField(raw string) string {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return ""
	}
	for _, field := range []string{"logicalModelId", "channelId", "channelModelKey"} {
		value, exists := fields[field]
		if !exists {
			continue
		}
		var text *string
		if err := json.Unmarshal(value, &text); err == nil && text != nil && strings.TrimSpace(*text) != "" {
			return field
		}
	}
	return ""
}

// cloudAgentSelectionServerResolved 识别服务端自己回填选择字段的内部重放参数。
// 它不是模型可见合同：工具 Schema 不声明，模型传入会被拒绝为未知字段。
func cloudAgentSelectionServerResolved(raw string) bool {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return false
	}
	value, exists := fields["_selectionResolved"]
	if !exists {
		return false
	}
	var resolved bool
	return json.Unmarshal(value, &resolved) == nil && resolved
}

// firstCloudAgentLegacySelectionFieldIn 是 map 版本的旧字段探测，供分镜等非媒体入参使用。
func firstCloudAgentLegacySelectionFieldIn(fields map[string]any) string {
	for _, field := range []string{"logicalModelId", "channelId", "channelModelKey"} {
		if value := strings.TrimSpace(stringValue(fields[field])); value != "" {
			return field
		}
	}
	return ""
}

// validateCloudAgentResolvedSelection 校验服务端已解析的选择恰好是一种完整形态。
func validateCloudAgentResolvedSelection(a *cloudAgentMediaArgs) error {
	switch {
	case a.LogicalModelID != "" && (a.ChannelID != "" || a.ChannelModelKey != ""):
		return cloudAgentFieldError("logicalModelId", "mutually_exclusive", "服务端解析的模型选择同时包含逻辑模型与渠道模型")
	case a.LogicalModelID != "":
		return nil
	case a.ChannelID == "" && a.ChannelModelKey == "":
		return cloudAgentModelQueryRequired("selectionId", "缺少模型选择：请先调用 model_list 获取 selectionId")
	case a.ChannelID == "" || a.ChannelModelKey == "":
		return cloudAgentFieldError("selectionId", "invalid_value", "服务端解析的渠道模型选择不完整")
	default:
		return nil
	}
}

// validateCloudAgentModelSelectionFields checks the presence and JSON type of
// each raw model-selection field before the decoded selection is interpreted.
func validateCloudAgentModelSelectionFields(raw string) error {
	// Go's JSON decoder accepts null for string fields; the tool contract does
	// not. Check presence/type before interpreting the decoded selection.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return cloudAgentJSONArgumentError(err)
	}
	if value, exists := fields["selectionId"]; exists {
		var text *string
		if err := json.Unmarshal(value, &text); err != nil || text == nil {
			return cloudAgentFieldError("selectionId", "type_mismatch", "selectionId 必须是字符串，不能为 null")
		}
	}
	for _, field := range []string{"selectionId", "logicalModelId", "channelId", "channelModelKey"} {
		if value, exists := fields[field]; exists {
			var text *string
			if err := json.Unmarshal(value, &text); err != nil || text == nil {
				return cloudAgentFieldError(field, "type_mismatch", "模型选择字段必须是字符串，不能为 null")
			}
			if *text != "" && strings.TrimSpace(*text) == "" {
				return cloudAgentFieldError(field, "invalid_value", "模型选择字段不能仅包含空白字符")
			}
		}
	}
	return nil
}
