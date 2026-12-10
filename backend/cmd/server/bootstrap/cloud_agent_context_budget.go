package bootstrap

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/agent/checkpointpatch"
	agentcontext "yingce/backend/internal/agent/context"
	agentpreset "yingce/backend/internal/agent/preset"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionpreset"
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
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

var defaultCloudAgentContextBudget = agentruntime.DefaultBudget
var cloudAgentOverheadTokens = agentruntime.OverheadTokens

func cloudAgentEffectiveOutputReserve(text *generation.TextCapabilityConfig) int {
	if text == nil {
		return 0
	}
	return agentruntime.EffectiveOutputReserve(text.ContextWindowTokens, text.MaxOutputTokens)
}

var cloudAgentContextBudgetFor = agentruntime.BudgetFor

func cloudAgentBudgetSelection(request CloudAgentRequest) agentcontext.BudgetSelection {
	return agentcontext.BudgetSelection{LogicalModelID: request.LogicalModelID, ChannelID: request.ChannelID, ChannelModelKey: request.ChannelModelKey}
}

type cloudAgentBudgetHost struct {
	stepOutput      func() (int, error)
	channelCapacity func(channel, key string) (agentcontext.TextCapacity, bool)
	logicalRoutes   func(id string) ([]agentruntime.RouteCapacity, error)
}

func (h cloudAgentBudgetHost) StepOutputLimit() (int, error) { return h.stepOutput() }
func (h cloudAgentBudgetHost) ChannelCapacity(channel, key string) (agentcontext.TextCapacity, bool) {
	return h.channelCapacity(channel, key)
}
func (h cloudAgentBudgetHost) LogicalRouteCapacities(id string) ([]agentruntime.RouteCapacity, error) {
	return h.logicalRoutes(id)
}
func (s *Host) newCloudAgentBudgetHost() cloudAgentBudgetHost {
	return cloudAgentBudgetHost{
		stepOutput: func() (int, error) {
			limits, err := s.cloudAgentStepLimits()
			return limits.OutputTokens, err
		},
		channelCapacity: func(channel, key string) (agentcontext.TextCapacity, bool) {
			text := s.cloudAgentChannelTextCapability(CloudAgentRequest{ChannelID: channel, ChannelModelKey: key})
			if text == nil {
				return agentcontext.TextCapacity{}, false
			}
			return agentcontext.TextCapacity{ContextWindowTokens: text.ContextWindowTokens, MaxOutputTokens: text.MaxOutputTokens, PromptMaxChars: text.References.PromptMaxChars}, true
		},
		logicalRoutes: func(id string) ([]agentruntime.RouteCapacity, error) {
			snapshot, err := agentRouteCatalog(s.ModelRuntime)
			if err != nil || snapshot == nil {
				return nil, err
			}
			entry, ok := snapshot.Models[id]
			if !ok {
				return nil, nil
			}
			return cloudAgentRouteCapacities(entry.Routes, func(item *model.ChannelModel) (*generation.ModelCapabilityConfig, error) {
				return agentNormalizedCapability(s.ModelRuntime, item)
			}), nil
		},
	}
}

func (s *Host) cloudAgentContextBudgetForRequest(request CloudAgentRequest) cloudAgentContextBudget {
	if s == nil || s.repo == nil {
		return defaultCloudAgentContextBudget()
	}
	return agentcontext.RequestBudget(s.newCloudAgentBudgetHost(), cloudAgentBudgetSelection(request))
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

// cloudAgentRouteFacts 把缓存路由投影为 runtime 的中立事实；resolver 与 facts
// 必须来自同一份 routes，Index 是该契约的一部分。
func cloudAgentRouteFacts(routes []logicalmodel.CachedLogicalRoute) []agentruntime.LogicalRouteFact {
	facts := make([]agentruntime.LogicalRouteFact, len(routes))
	for i, route := range routes {
		facts[i] = agentruntime.LogicalRouteFact{Capability: route.CapabilitySpec.Capability, Index: i}
	}
	return facts
}

func cloudAgentRouteCapacityResolver(routes []logicalmodel.CachedLogicalRoute, normalize func(*model.ChannelModel) (*generation.ModelCapabilityConfig, error)) agentruntime.RouteCapacityResolver {
	if normalize == nil {
		return nil
	}
	return func(fact agentruntime.LogicalRouteFact) (agentruntime.RouteCapacity, bool) {
		if fact.Index < 0 || fact.Index >= len(routes) {
			return agentruntime.RouteCapacity{}, false
		}
		item := routes[fact.Index].ChannelModel
		config, err := normalize(&item)
		if err != nil || config == nil || config.Text == nil {
			return agentruntime.RouteCapacity{}, false
		}
		return agentruntime.RouteCapacity{ContextWindowTokens: config.Text.ContextWindowTokens, MaxOutputTokens: config.Text.MaxOutputTokens}, true
	}
}

func cloudAgentRouteCapacities(routes []logicalmodel.CachedLogicalRoute, normalize func(*model.ChannelModel) (*generation.ModelCapabilityConfig, error)) []agentruntime.RouteCapacity {
	return agentruntime.LogicalRouteCapacities(cloudAgentRouteFacts(routes), cloudAgentRouteCapacityResolver(routes, normalize))
}

func cloudAgentRouteIntersectionBudget(routes []logicalmodel.CachedLogicalRoute, normalize func(*model.ChannelModel) (*generation.ModelCapabilityConfig, error), stepOutput ...int) (cloudAgentContextBudget, bool) {
	return agentruntime.LogicalRouteIntersectionBudget(cloudAgentRouteFacts(routes), cloudAgentRouteCapacityResolver(routes, normalize), stepOutput...)
}

var cloudAgentEstimatedTokens = agentruntime.EstimatedTokens

func cloudAgentRequestEstimatedTokens(request *canonicalAgentRequest) (int, error) {
	return agentruntime.EstimatedRequestTokens(request)
}

var cloudAgentContextBudgetMessage = agentruntime.BudgetMessage
var formatTokenCount = agentruntime.FormatTokenCount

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
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	changes, receipt, err := canvasruntime.PlanUpdateChanges(raw, call)
	if err != nil {
		return nil, err
	}
	if err := cloudAgentApplyCheckpointChanges(state, changes); err != nil {
		return nil, err
	}
	return canvasRuleResult(receipt, nil)
}
func cloudAgentAskUser(call cloudAgentCall) (any, error) {
	return canvasRuleResult(canvasruntime.AskUser(call))
}
func isCloudAgentRuntimeContextMessage(message map[string]any) bool {
	if stringField(message, "role") != "user" {
		return false
	}
	return stringField(message, cloudAgentContextSourceKey) == "runtime"
}

func stripCloudAgentPlanBlock(system string) string {
	if index := strings.Index(system, cloudAgentPlanBlockMarker); index >= 0 {
		return system[:index]
	}
	return system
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
	raw, err := json.Marshal(struct {
		Canonical canonicalAgentRequest `json:"canonical"`
	}{*canonical})
	if err != nil {
		panic(err)
	}
	changes, err := canvasruntime.PlanContext(raw, plan)
	if err != nil {
		panic(err)
	}
	patched, err := checkpointpatch.Apply(raw, changes)
	if err != nil {
		panic(err)
	}
	var owned struct {
		Canonical struct {
			SystemPrompt string            `json:"systemPrompt"`
			Messages     []json.RawMessage `json:"messages"`
		} `json:"canonical"`
	}
	if err := json.Unmarshal(patched, &owned); err != nil {
		panic(err)
	}
	canonical.SystemPrompt = owned.Canonical.SystemPrompt
	canonical.Messages = make([]map[string]any, len(owned.Canonical.Messages))
	for index, message := range owned.Canonical.Messages {
		canonical.Messages[index] = contextMetricResult(message, nil)
	}
}
func cloudAgentPlanRequiresFirstApproval(state *cloudAgentRuntime, call cloudAgentCall) bool {
	if state == nil {
		return false
	}
	return runops.FirstPlanApproval(runops.ToolRouteScope{
		HasApproval: state.Approval != nil, PlanItems: len(state.Plan),
		PlanReadOnly: state.Request.ReadOnlyProfile, PermissionMode: state.Request.PermissionMode,
	}, call)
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

type cloudAgentPresetCompiler struct {
	visionEnabled func(agentruntime.CloudAgentRequest) bool
}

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
	return p.visionEnabled != nil && p.visionEnabled(req)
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
	return &sessionpreset.Engine{Files: files, Tools: cloudAgentPresetCompiler{visionEnabled: s.cloudAgentVisionEnabled}, Programs: cloudAgentPresetPrograms{}}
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

func cloudAgentMainSessionPresetOf(skillID string, mains []cloudAgentPreset) (cloudAgentPreset, bool, error) {
	return sessionpreset.MainSessionPresetOf(skillID, mains)
}
func (s *Host) cloudAgentNarrowMainSessionTools(req *CloudAgentRequest) error {
	return s.sessionPresetEngine().NarrowMainSessionTools(req)
}

type cloudAgentPresetFreezeFacts struct {
	userID, parentID string
	request          CloudAgentRequest
	skillSnapshots   []cloudAgentSkill
	scopeSnapshots   []cloudAgentSkill
	businessTools    []string
}

func (s *Host) cloudAgentPresetFreeze(facts cloudAgentPresetFreezeFacts) ([]cloudAgentSkill, []string, error) {
	current, err := sessionPresetSnapshots(facts.skillSnapshots)
	if err != nil {
		return nil, nil, err
	}
	var extra []sessionskill.Snapshot
	if len(facts.scopeSnapshots) > 0 {
		extra, err = sessionPresetSnapshots(facts.scopeSnapshots)
		if err != nil {
			return nil, nil, err
		}
	}
	frozen, err := s.sessionPresetEngine().Freeze(s.AgentSessionSkills, facts.userID, facts.parentID, &facts.request, current, extra)
	if err != nil {
		return nil, nil, err
	}
	raw, err := json.Marshal(frozen)
	if err != nil {
		return nil, nil, err
	}
	var snapshots []cloudAgentSkill
	if err := json.Unmarshal(raw, &snapshots); err != nil {
		return nil, nil, err
	}
	return snapshots, cloudAgentPresetTrimBusinessTools(facts.businessTools, facts.request), nil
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
func cloudAgentPresetTrimBusinessTools(tools []string, req CloudAgentRequest) []string {
	if len(req.PresetTools) == 0 && req.TaskProfile == "" && req.PresetNote == "" {
		return tools
	}
	return agentpreset.FilterTools(tools, req.PresetTools, []string{cloudAgentCanvasToolName, "canvas_get_state", "canvas_list_node_types"})
}

type cloudAgentReadBudget = agentruntime.ReadBudget
type cloudAgentCallLimits = agentruntime.CallLimits

func (state *cloudAgentRuntime) readBudget() cloudAgentReadBudget {
	return state.callLimits().ReadBudget(state.ReadToolCalls)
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
func (state *cloudAgentRuntime) callLimits() cloudAgentCallLimits {
	if state == nil {
		return (cloudAgentCallLimits{}).WithDefaults()
	}
	return state.CallLimits.WithDefaults()
}
func (state *cloudAgentRuntime) callLimitFacts() map[string]any {
	limits := state.callLimits()
	limits.StepsPerRun = limits.StepLimit(state.Request.Budget.MaxSteps)
	return cloudAgentRuntimeMessage(cloudAgentRuntimeContext{
		Kind: cloudAgentRuntimeCallLimits, CallLimits: &limits, ReadToolCalls: state.ReadToolCalls,
	})
}
