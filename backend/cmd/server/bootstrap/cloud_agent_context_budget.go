package bootstrap

import (
	"encoding/json"
	"slices"
	"strings"
	agentcontext "yingce/backend/internal/agent/context"
	agentpreset "yingce/backend/internal/agent/preset"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionpreset"
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/skills"
)

const (
	defaultCloudAgentContextWindowTokens = agentruntime.DefaultContextWindowTokens
	defaultCloudAgentMaxOutputTokens     = agentruntime.DefaultMaxOutputTokens
	minCloudAgentContextWindowTokens     = agentruntime.MinContextWindowTokens
	maxCloudAgentContextWindowTokens     = agentruntime.MaxContextWindowTokens
	cloudAgentBudgetMinOverheadTokens    = agentruntime.MinOverheadTokens
	cloudAgentBudgetMaxOverheadTokens    = agentruntime.MaxOverheadTokens
	cloudAgentBudgetMinInputTokens       = agentruntime.MinInputTokens
	cloudAgentCompactionPercent          = agentruntime.CompactionPercent
)

type cloudAgentContextBudget = agentruntime.ContextBudget

func defaultCloudAgentContextBudget() cloudAgentContextBudget {
	return agentruntime.DefaultBudget()
}
func cloudAgentOverheadTokens(contextWindow int) int {
	return agentruntime.OverheadTokens(contextWindow)
}
func cloudAgentEffectiveOutputReserve(text *generation.TextCapabilityConfig) int {
	if text == nil {
		return 0
	}
	return agentruntime.EffectiveOutputReserve(text.ContextWindowTokens, text.MaxOutputTokens)
}
func cloudAgentContextBudgetFor(contextWindow, maxOutput int, source string) cloudAgentContextBudget {
	return agentruntime.BudgetFor(contextWindow, maxOutput, source)
}
func cloudAgentBudgetSelection(request CloudAgentRequest) agentcontext.BudgetSelection {
	return agentcontext.BudgetSelection{LogicalModelID: request.LogicalModelID, ChannelID: request.ChannelID, ChannelModelKey: request.ChannelModelKey}
}

type cloudAgentBudgetHost struct{ service *Host }

func (h cloudAgentBudgetHost) StepOutputLimit() (int, error) {
	limits, err := h.service.cloudAgentStepLimits()
	return limits.OutputTokens, err
}
func (h cloudAgentBudgetHost) ChannelCapacity(channel, key string) (agentcontext.TextCapacity, bool) {
	text := h.service.cloudAgentChannelTextCapability(CloudAgentRequest{ChannelID: channel, ChannelModelKey: key})
	if text == nil {
		return agentcontext.TextCapacity{}, false
	}
	return agentcontext.TextCapacity{ContextWindowTokens: text.ContextWindowTokens, MaxOutputTokens: text.MaxOutputTokens, PromptMaxChars: text.References.PromptMaxChars}, true
}
func (h cloudAgentBudgetHost) LogicalRouteCapacities(id string) ([]agentruntime.RouteCapacity, error) {
	snapshot, err := agentRouteCatalog(h.service.ModelRuntime)
	if err != nil || snapshot == nil {
		return nil, err
	}
	entry, ok := snapshot.Models[id]
	if !ok {
		return nil, nil
	}
	return cloudAgentRouteCapacities(entry.Routes, func(item *model.ChannelModel) (*generation.ModelCapabilityConfig, error) {
		return agentNormalizedCapability(h.service.ModelRuntime, item)
	}), nil
}
func (s *Host) cloudAgentContextBudgetForRequest(request CloudAgentRequest) cloudAgentContextBudget {
	if s == nil || s.repo == nil {
		return defaultCloudAgentContextBudget()
	}
	return agentcontext.RequestBudget(cloudAgentBudgetHost{s}, cloudAgentBudgetSelection(request))
}
func (s *Host) cloudAgentResolvedContextBudget(request CloudAgentRequest) (cloudAgentContextBudget, bool) {
	if s == nil || s.repo == nil {
		return cloudAgentContextBudget{}, false
	}
	return agentcontext.ResolvedBudget(cloudAgentBudgetHost{s}, cloudAgentBudgetSelection(request))
}

func (s *Host) cloudAgentChannelTextCapability(request CloudAgentRequest) *generation.TextCapabilityConfig {
	if s == nil || s.repo == nil {
		return nil
	}
	if strings.TrimSpace(request.ChannelID) == "" || strings.TrimSpace(request.ChannelModelKey) == "" {
		return nil
	}
	channelModel, err := s.repo.ChannelModelByKeyIncludingDisabled(request.ChannelID, request.ChannelModelKey)
	if err != nil || channelModel == nil {
		return nil
	}
	config, err := agentNormalizedCapability(s.ModelRuntime, channelModel)
	if err != nil || config == nil || config.Text == nil {
		return nil
	}
	return config.Text
}
func cloudAgentRouteCapacities(routes []logicalmodel.CachedLogicalRoute, normalize func(*model.ChannelModel) (*generation.ModelCapabilityConfig, error)) []agentruntime.RouteCapacity {
	var capacities []agentruntime.RouteCapacity
	for _, route := range routes {
		if analytics.NormalizeCapability(route.CapabilitySpec.Capability) != "text" {
			continue
		}
		item := route.ChannelModel
		config, err := normalize(&item)
		if err != nil || config == nil || config.Text == nil {
			continue
		}
		capacities = append(capacities, agentruntime.RouteCapacity{ContextWindowTokens: config.Text.ContextWindowTokens, MaxOutputTokens: config.Text.MaxOutputTokens})
	}
	return capacities
}
func cloudAgentRouteIntersectionBudget(routes []logicalmodel.CachedLogicalRoute, normalize func(*model.ChannelModel) (*generation.ModelCapabilityConfig, error), stepOutput ...int) (cloudAgentContextBudget, bool) {
	if normalize == nil {
		return cloudAgentContextBudget{}, false
	}
	return agentruntime.RouteIntersectionBudget(cloudAgentRouteCapacities(routes, normalize), stepOutput...)
}

func cloudAgentEstimatedTokens(value []byte) int {
	return agentruntime.EstimatedTokens(value)
}
func cloudAgentRequestEstimatedTokens(request *canonicalAgentRequest) (int, error) {
	return agentruntime.EstimatedRequestTokens(request)
}
func cloudAgentContextBudgetMessage(budget cloudAgentContextBudget) string {
	return agentruntime.BudgetMessage(budget)
}
func formatTokenCount(value int) string {
	return agentruntime.FormatTokenCount(value)
}

type cloudAgentPlanItem = canvasruntime.PlanItem
type cloudAgentAskUserField = canvasruntime.AskUserField
type cloudAgentAskUserFieldOption = canvasruntime.AskUserFieldOption

var cloudAgentPendingPlanItems = canvasruntime.PendingPlanItems
var cloudAgentPlanApprovalPreview = canvasruntime.PlanApprovalPreview

const cloudAgentPlanBlockMarker = "\n\n## 本轮待办清单\n\n"
const cloudAgentAskUserMaxRounds = 2
const cloudAgentAskUserMaxOptions = 6
const cloudAgentAskUserMinOptions = 2
const cloudAgentAskUserMaxFields = 16
const cloudAgentAskUserMaxFieldOptions = 8

func cloudAgentApplyPlanUpdate(state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	update, err := canvasruntime.ParsePlanUpdate(call)
	if err != nil {
		return nil, err
	}
	state.Plan = update.Items
	return map[string]any{"items": update.Items, "pendingTitles": update.PendingTitles}, nil
}
func cloudAgentAskUser(call cloudAgentCall) (any, error) {
	raw, err := canvasruntime.AskUser(call)
	if err != nil {
		return nil, err
	}
	var decoded struct {
		Phase          string                           `json:"phase"`
		Kind           string                           `json:"kind"`
		Question       string                           `json:"question"`
		Options        []map[string]any                 `json:"options"`
		Fields         []cloudAgentAskUserResponseField `json:"fields"`
		QuestionID     string                           `json:"questionId"`
		Round          int                              `json:"round"`
		MaxRounds      int                              `json:"maxRounds"`
		AllowFreeform  bool                             `json:"allowFreeform"`
		RecordDecision bool                             `json:"recordDecision"`
		Defaulted      bool                             `json:"defaulted"`
		Reason         string                           `json:"reason"`
		Text           string                           `json:"text"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, err
	}
	body := map[string]any{
		"phase": decoded.Phase, "kind": decoded.Kind, "question": decoded.Question,
		"options": decoded.Options, "questionId": decoded.QuestionID, "round": decoded.Round,
		"maxRounds": decoded.MaxRounds, "allowFreeform": decoded.AllowFreeform,
	}
	if len(decoded.Fields) > 0 {
		body["fields"] = canvasruntimeFields(decoded.Fields)
	}
	if decoded.RecordDecision {
		body["recordDecision"] = true
	}
	if decoded.Defaulted {
		body["defaulted"] = true
	}
	if decoded.Reason != "" {
		body["reason"] = decoded.Reason
	}
	if decoded.Text != "" {
		body["text"] = decoded.Text
	}
	return body, nil
}

type cloudAgentAskUserResponseField struct {
	ID          string                         `json:"id"`
	Title       string                         `json:"title"`
	Type        string                         `json:"type"`
	Required    bool                           `json:"required"`
	AllowCustom bool                           `json:"allowCustom"`
	Section     string                         `json:"section"`
	Default     json.RawMessage                `json:"defaultValue"`
	Placeholder string                         `json:"placeholder"`
	Options     []cloudAgentAskUserFieldOption `json:"options"`
}

func canvasruntimeFields(fields []cloudAgentAskUserResponseField) []map[string]any {
	result := make([]map[string]any, 0, len(fields))
	for _, field := range fields {
		entry := map[string]any{
			"id": field.ID, "title": field.Title, "type": field.Type,
			"required": field.Required, "allowCustom": field.AllowCustom,
		}
		if field.Section != "" {
			entry["section"] = field.Section
		}
		if len(field.Default) > 0 && string(field.Default) != "null" {
			var value any
			if json.Unmarshal(field.Default, &value) == nil {
				entry["defaultValue"] = value
			}
		}
		if field.Placeholder != "" {
			entry["placeholder"] = field.Placeholder
		}
		if len(field.Options) > 0 {
			options := make([]map[string]any, 0, len(field.Options))
			for _, option := range field.Options {
				item := map[string]any{"label": option.Label, "recommended": option.Recommended}
				if option.Detail != "" {
					item["detail"] = option.Detail
				}
				options = append(options, item)
			}
			entry["options"] = options
		}
		result = append(result, entry)
	}
	return result
}
func stripCloudAgentPlanBlock(system string) string {
	if i := strings.Index(system, cloudAgentPlanBlockMarker); i >= 0 {
		return system[:i]
	}
	return system
}
func isCloudAgentRuntimeContextMessage(message map[string]any) bool {
	if stringField(message, "role") != "user" {
		return false
	}
	return stringField(message, cloudAgentContextSourceKey) == "runtime"
}
func stripCloudAgentRuntimeContext(messages []map[string]any) []map[string]any {
	if len(messages) == 0 || !isCloudAgentRuntimeContextMessage(messages[len(messages)-1]) {
		return messages
	}
	var context cloudAgentRuntimeContext
	content := strings.TrimPrefix(stringField(messages[len(messages)-1], "content"), cloudAgentRuntimeContextMarker)
	if json.Unmarshal([]byte(content), &context) != nil || context.Kind != cloudAgentContextPlan {
		return messages
	}
	return messages[:len(messages)-1]
}
func attachCloudAgentPlan(canonical *canonicalAgentRequest, plan []cloudAgentPlanItem) {
	if canonical == nil {
		return
	}
	canonical.SystemPrompt = stripCloudAgentPlanBlock(canonical.SystemPrompt)
	canonical.Messages = stripCloudAgentRuntimeContext(canonical.Messages)
	if len(plan) == 0 {
		return
	}
	canonical.Messages = append(slices.Clone(canonical.Messages), cloudAgentRuntimeMessage(cloudAgentRuntimeContext{Kind: cloudAgentContextPlan, Items: plan}))
}
func cloudAgentPlanRequiresFirstApproval(state *cloudAgentRuntime, call cloudAgentCall) bool {
	if state == nil || state.Approval != nil || len(state.Plan) != 0 || state.Request.ReadOnlyProfile || state.Request.PermissionMode != "request_approval" {
		return false
	}
	_, ok := cloudAgentPlanApprovalPreview(call)
	return ok
}
func skipRemainingCloudAgentCalls(runID string, state *cloudAgentRuntime) {
	for index := state.CallIndex; index < len(state.Calls); index++ {
		cloudAgentToolResult(runID, state, state.Calls[index], map[string]any{"skipped": true}, kernel.BadAuthRequest("本轮已结束（等待用户决定），该调用未执行"))
	}
	cloudAgentFlushPendingImages(state)
}
func cloudAgentCanonicalWithPlan(state *cloudAgentRuntime) canonicalAgentRequest {
	canonical := state.Canonical
	attachCloudAgentPlan(&canonical, state.Plan)
	return canonical
}
func textVisionSupported(config *generation.TextCapabilityConfig) bool {
	if config == nil {
		return false
	}
	if config.VisionSupported != nil {
		return *config.VisionSupported
	}
	return config.References.MaxImages > 0
}

const (
	cloudAgentPresetFileName    = agentpreset.FileName
	cloudAgentPresetFileVersion = agentpreset.FileVersion
)

type cloudAgentPreset = agentpreset.Preset
type cloudAgentPresetFile = agentpreset.File

func cloudAgentParsePresetFile(raw string) (cloudAgentPresetFile, error) {
	return agentpreset.ParseFile(raw)
}
func (s *Host) cloudAgentResolvePreset(userID string, snapshots []cloudAgentSkill, name string) (preset *cloudAgentPreset, sourceSkill string, reason string) {
	projected, err := sessionPresetSnapshots(snapshots)
	if err != nil {
		return nil, "", err.Error()
	}
	return s.sessionPresetEngine().ResolvePreset(userID, projected, name)
}
func cloudAgentUnknownDeclaredTools(declared []string) []string {
	return agentpreset.UnknownToolNames(declared, cloudAgentPlatformToolNames())
}
func cloudAgentOrderDeclaredTools(declared []string) []string {
	return agentpreset.OrderToolNames(declared, CloudAgentSupportedToolNames())
}
func cloudAgentPresetPrewarmCommands(preset cloudAgentPreset, sourceSkill string) ([]string, error) {
	return (&sessionpreset.Engine{}).PresetPrewarmCommands(preset, sourceSkill)
}
func cloudAgentPresetPrewarmCommand(item CloudAgentPrewarmTool, sourceSkill string) (string, error) {
	return (&sessionpreset.Engine{}).PresetPrewarmCommand(item, sourceSkill)
}
func cloudAgentPresetPrewarmTools(commands []string, nodeTypes bool) []string {
	return sessionpreset.PresetPrewarmTools(commands, nodeTypes)
}

const cloudAgentPresetSelfToken = "@self"

func cloudAgentPresetNodeTypesPrewarm(nodeTypes []string) (CloudAgentPrewarmTool, bool) {
	return sessionpreset.PresetNodeTypesPrewarm(nodeTypes)
}
func (s *Host) cloudAgentApplyPreset(userID string, req *CloudAgentRequest, lookupSkills []cloudAgentSkill, firstRun bool) error {
	projected, err := sessionPresetSnapshots(lookupSkills)
	if err != nil {
		return err
	}
	return s.sessionPresetEngine().ApplyPreset(userID, req, projected, firstRun)
}
func cloudAgentPresetNameList(names []string, limit int) string {
	return agentpreset.NameList(names, limit)
}
func cloudAgentUnavailablePresetTools(compiled map[string]bool, declared, prewarm []string) []string {
	return agentpreset.Unavailable(compiled, declared, prewarm)
}

type cloudAgentPresetCompiler struct{ service *Host }

func (cloudAgentPresetCompiler) SupportedTools() []string { return CloudAgentSupportedToolNames() }
func (cloudAgentPresetCompiler) CompiledTools(req agentruntime.CloudAgentRequest) []string {
	names := cloudAgentToolNameSet(req)
	result := make([]string, 0, len(names))
	for _, name := range CloudAgentSupportedToolNames() {
		if names[name] {
			result = append(result, name)
		}
	}
	return result
}
func (p cloudAgentPresetCompiler) VisionEnabled(req agentruntime.CloudAgentRequest) bool {
	return p.service != nil && p.service.cloudAgentVisionEnabled(req)
}

type cloudAgentPresetPrograms struct{}

func (cloudAgentPresetPrograms) AppendCommand(source, command string) (string, error) {
	return cloudAgentPrewarmProgramAppendCommand(source, command)
}
func (s *Host) sessionPresetEngine() *sessionpreset.Engine {
	var files sessionpreset.Files
	if s != nil && s.AgentSessionSkills != nil {
		files = s.AgentSessionSkills
	}
	return &sessionpreset.Engine{Files: files, Tools: cloudAgentPresetCompiler{service: s}, Programs: cloudAgentPresetPrograms{}}
}
func sessionPresetSnapshots(snapshots []cloudAgentSkill) ([]sessionskill.Snapshot, error) {
	raw, err := json.Marshal(snapshots)
	if err != nil {
		return nil, err
	}
	var result []sessionskill.Snapshot
	err = json.Unmarshal(raw, &result)
	return result, err
}

type sessionPresetNoFiles struct{}

func (sessionPresetNoFiles) FrozenFile(string, sessionskill.Snapshot, string) (*skills.SkillPackageFileContent, error) {
	return nil, sessionpreset.ErrUnavailable
}

type cloudAgentMainSessionSource = sessionpreset.MainSource

func (s *Host) cloudAgentMainSessionPresets(userID string, snapshots []cloudAgentSkill) ([]cloudAgentMainSessionSource, []string, error) {
	projected, err := sessionPresetSnapshots(snapshots)
	if err != nil {
		return nil, nil, err
	}
	return s.sessionPresetEngine().MainSessionPresets(userID, projected)
}
func cloudAgentMainSessionPresetOf(skillID string, mains []cloudAgentPreset) (cloudAgentPreset, bool, error) {
	return sessionpreset.MainSessionPresetOf(skillID, mains)
}
func (s *Host) cloudAgentApplyMainSessionPreset(userID string, req *CloudAgentRequest, parentID string, snapshots []cloudAgentSkill) error {
	projected, err := sessionPresetSnapshots(snapshots)
	if err != nil {
		return err
	}
	return s.sessionPresetEngine().ApplyMainSessionPreset(userID, req, parentID, projected)
}
func (s *Host) cloudAgentMergeMainSessionPreset(req *CloudAgentRequest, sources []cloudAgentMainSessionSource, notes []string, firstRun bool) error {
	return s.sessionPresetEngine().MergeMainSessionPreset(req, sources, notes, firstRun)
}
func (s *Host) cloudAgentNarrowMainSessionTools(req *CloudAgentRequest) error {
	return s.sessionPresetEngine().NarrowMainSessionTools(req)
}
func (s *Host) cloudAgentPresetFreeze(draft *cloudAgentRunDraft) error {
	current, err := sessionPresetSnapshots(draft.skillSnapshots)
	if err != nil {
		return err
	}
	var extra []sessionskill.Snapshot
	if draft.scope != nil {
		extra, err = sessionPresetSnapshots(draft.scope.PresetLookupSnapshots)
		if err != nil {
			return err
		}
	}
	frozen, err := s.sessionPresetEngine().Freeze(s.AgentSessionSkills, draft.userID, draft.parentID, &draft.req, current, extra)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(frozen)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &draft.skillSnapshots); err != nil {
		return err
	}
	draft.definition = cloudAgentPresetTrimDefinition(draft.definition, draft.req)
	return nil
}
func (s *Host) cloudAgentMountPresetSources(draft *cloudAgentRunDraft, lookup []cloudAgentSkill) error {
	current, err := sessionPresetSnapshots(draft.skillSnapshots)
	if err != nil {
		return err
	}
	available, err := sessionPresetSnapshots(lookup)
	if err != nil {
		return err
	}
	frozen, err := s.sessionPresetEngine().MountSources(s.AgentSessionSkills, draft.userID, current, available, draft.req.PresetSkills)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(frozen)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, &draft.skillSnapshots)
}
func cloudAgentToolGateReason(req CloudAgentRequest, name string) string {
	if !cloudAgentPlatformToolNames()[name] {
		return "（平台已不支持该工具）"
	}
	if !cloudAgentToolNameSet(req)[name] {
		return "（本轮门控不可用：未绑定画布 / 未挂载技能 / 模型不支持看图等）"
	}
	return ""
}
func cloudAgentToolNameSet(req CloudAgentRequest) map[string]bool {
	names := make(map[string]bool)
	for _, tool := range compileCloudAgentToolsForRuntime(req, cloudAgentSkillRuntimeNative) {
		function, _ := tool["function"].(map[string]any)
		if name, _ := function["name"].(string); name != "" {
			names[name] = true
		}
	}
	return names
}
func validateCloudAgentDeclaredTools(req *CloudAgentRequest) (map[string]bool, error) {
	engine := &sessionpreset.Engine{Files: sessionPresetNoFiles{}, Tools: cloudAgentPresetCompiler{}, Programs: cloudAgentPresetPrograms{}}
	names, err := engine.ValidateDeclared(req)
	if err != nil {
		return nil, err
	}
	result := make(map[string]bool, len(names))
	for _, name := range names {
		result[name] = true
	}
	return result, nil
}
func cloudAgentPresetToolNames(names []string) []string {
	return agentpreset.NormalizeToolNames(names)
}
func cloudAgentPresetMissingTools(preset cloudAgentPreset, tools []string) []string {
	return agentpreset.MissingTools(preset.Tools, tools)
}
func cloudAgentPresetContains(names []string, want string) bool {
	return agentpreset.Contains(names, want)
}
func cloudAgentRetiredToolName(name string) bool {
	switch name {
	case "spawn_subagent", "wait_subagents", "message_subagent", "subagent_status", "send_parent_message", "finish_subagent", "skill_read_file", "skill_search", "generate_media_batch":
		return true
	}
	return false
}
func cloudAgentPresetDropRetiredTools(declared []string) (active, dropped []string) {
	return agentpreset.DropRetired(declared, cloudAgentRetiredToolName)
}
func cloudAgentPresetAppendNote(existing, note string) string {
	return agentpreset.AppendNote(existing, note)
}
func cloudAgentPresetTrimDefinition(definition AgentDefinition, req CloudAgentRequest) AgentDefinition {
	if len(req.PresetTools) == 0 && req.TaskProfile == "" && req.PresetNote == "" {
		return definition
	}
	definition.BusinessTools = agentpreset.FilterTools(definition.BusinessTools, req.PresetTools, []string{cloudAgentCanvasToolName, "canvas_get_state", "canvas_list_node_types"})
	return definition
}

type cloudAgentReadBudget = agentruntime.ReadBudget
type cloudAgentCallLimits agentruntime.CallLimits

func (state *cloudAgentRuntime) readBudget() cloudAgentReadBudget {
	return agentruntime.CallLimits(state.callLimits()).ReadBudget(state.ReadToolCalls)
}
func (state *cloudAgentRuntime) withReadBudget(result any) any {
	fields, ok := result.(map[string]any)
	if !ok {
		return result
	}
	receipt := make(map[string]any, len(fields)+3)
	for key, value := range fields {
		receipt[key] = value
	}
	budget := state.readBudget()
	receipt["readCallsUsed"], receipt["readCallsLimit"], receipt["readCallsRemaining"] = budget.ReadCallsUsed, budget.ReadCallsLimit, budget.ReadCallsRemaining
	return receipt
}
func cloudAgentCallLimitsForPolicy(policy platform.RuntimeTaskPolicy) cloudAgentCallLimits {
	return cloudAgentCallLimits{
		ToolCallsPerStep:     policy.AgentMaxToolCallsPerStep,
		ReadCallsPerRun:      policy.AgentMaxReadToolCallsPerRun,
		StepsPerRun:          policy.AgentMaxStepsPerRun,
		MutationCallsPerStep: 1,
	}
}
func (limits cloudAgentCallLimits) withDefaults() cloudAgentCallLimits {
	return cloudAgentCallLimits(agentruntime.CallLimits(limits).WithDefaults())
}
func (limits cloudAgentCallLimits) stepLimit(req CloudAgentRequest) int {
	return agentruntime.CallLimits(limits).StepLimit(req.Budget.MaxSteps)
}
func (state *cloudAgentRuntime) callLimits() cloudAgentCallLimits {
	if state == nil {
		return (cloudAgentCallLimits{}).withDefaults()
	}
	return state.CallLimits.withDefaults()
}
func (state *cloudAgentRuntime) callLimitFacts() map[string]any {
	limits := state.callLimits()
	limits.StepsPerRun = limits.stepLimit(state.Request)
	return cloudAgentRuntimeMessage(cloudAgentRuntimeContext{
		Kind: cloudAgentRuntimeCallLimits, CallLimits: &limits, ReadToolCalls: state.ReadToolCalls,
	})
}
