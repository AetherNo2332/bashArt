package app

import (
	"encoding/json"
	"slices"
	"strings"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"

	agentruntime "yingce/backend/internal/agent/runtime"
)

// 预算算式、派生字段与路由交集已迁 internal/agent/runtime；本文件只保留
// "从请求/渠道/路由解析真实能力"这一层 app 编排，并把旧名字保持为薄调用。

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

// cloudAgentContextBudget 仍是 app 内所有预算读数的类型名；定义与派生规则归 runtime。
type cloudAgentContextBudget = agentruntime.ContextBudget

func defaultCloudAgentContextBudget() cloudAgentContextBudget {
	return agentruntime.DefaultBudget()
}

// cloudAgentOverheadTokens 是工具 schema / 协议包装与兜底轮的比例预留（窗口的 4%，夹在 4K–32K）。
func cloudAgentOverheadTokens(contextWindow int) int {
	return agentruntime.OverheadTokens(contextWindow)
}

// cloudAgentEffectiveOutputReserve uses the declared output ceiling, or a bounded
// window-based request budget when no output ceiling has been declared.
func cloudAgentEffectiveOutputReserve(text *generation.TextCapabilityConfig) int {
	if text == nil {
		return 0
	}
	return agentruntime.EffectiveOutputReserve(text.ContextWindowTokens, text.MaxOutputTokens)
}

// cloudAgentContextBudgetFor 由窗口与输出预留算出输入预算与压缩触发线。
func cloudAgentContextBudgetFor(contextWindow, maxOutput int, source string) cloudAgentContextBudget {
	return agentruntime.BudgetFor(contextWindow, maxOutput, source)
}

// cloudAgentContextBudgetForRequest 解析"下一次文本调用真正会用的预算"。
// 解析不到真实能力时返回兜底默认预算（Configured=false），调用方据此退回字节兜底。
func (s *Service) cloudAgentContextBudgetForRequest(req CloudAgentRequest) cloudAgentContextBudget {
	if s == nil || s.repo == nil {
		return defaultCloudAgentContextBudget()
	}
	// 保留我方的入口（内部走 cloudAgentResolvedContextBudget）：它多一条"逻辑模型按所有可用
	// text 路由取窗口/输出交集"的路径与 IncludingDisabled 的渠道模型解析；上游这里是内联版，
	// 只覆盖渠道模型那一支，取能力字段也没算 effectiveOutputReserve，合并后按我方为准。
	if budget, ok := s.cloudAgentResolvedContextBudget(req); ok {
		return budget
	}
	budget := defaultCloudAgentContextBudget()
	if text := s.cloudAgentChannelTextCapability(req); text != nil && text.MaxOutputTokens > 0 {
		budget = cloudAgentContextBudgetFor(budget.ContextWindowTokens, min(budget.MaxOutputTokens, text.MaxOutputTokens), "default")
		budget.Configured = false
	}
	if limits, err := s.cloudAgentStepLimits(); err == nil && limits.OutputTokens > 0 {
		budget = cloudAgentContextBudgetFor(budget.ContextWindowTokens, min(budget.MaxOutputTokens, limits.OutputTokens), "default")
		budget.Configured = false
	}
	return budget.Seal()
}

// cloudAgentResolvedContextBudget 是"能不能给出真实窗口"的判据入口。
//
//   - 逻辑模型：分别保留最小可用输入容量与最小输出上限。为什么取交集而不是
//     "随便挑一条"：路由选择发生在上下文装配之后，装配按大窗口做、执行落到小窗口的路由时，
//     请求会被上游直接拒（或者被悄悄截断）。窗口未知（0）的路由不参与；
//     一条可用 text 路由都没有时返回 false，让调用方退回字节/条数兜底。
//   - 渠道模型：任务行的 channel_model_id 在画布 Agent 上一直是空的（实测 82 个 agent 任务全为空），
//     所以必须能从请求里的渠道 + 模型键兜底解析，否则模型窗口占比永远显示不出来、
//     压缩判据也只能退回字节口径。
func (s *Service) cloudAgentResolvedContextBudget(req CloudAgentRequest) (cloudAgentContextBudget, bool) {
	if s == nil || s.repo == nil {
		return cloudAgentContextBudget{}, false
	}
	limits, err := s.cloudAgentStepLimits()
	if err != nil {
		return cloudAgentContextBudget{}, false
	}
	if id := strings.TrimSpace(req.LogicalModelID); id != "" {
		if snapshot, err := agentRouteCatalog(s.ModelRuntime); err == nil && snapshot != nil {
			if entry, ok := snapshot.Models[id]; ok {
				if budget, ok := cloudAgentRouteIntersectionBudget(entry.Routes, func(item *model.ChannelModel) (*generation.ModelCapabilityConfig, error) {
					return agentNormalizedCapability(s.ModelRuntime, item)
				}, limits.OutputTokens); ok {
					return budget, true
				}
			}
		}
		return cloudAgentContextBudget{}, false
	}
	text := s.cloudAgentChannelTextCapability(req)
	if text == nil {
		return cloudAgentContextBudget{}, false
	}
	output := cloudAgentEffectiveOutputReserve(text)
	if limits.OutputTokens > 0 {
		output = min(output, limits.OutputTokens)
	}
	budget := cloudAgentContextBudgetFor(text.ContextWindowTokens, output, "channel-model")
	if !budget.Configured {
		return cloudAgentContextBudget{}, false
	}
	return budget, true
}

// cloudAgentChannelTextCapability 解析这次调用所属**渠道模型**的文本能力。
// 逻辑模型没有单一渠道模型，这里返回 nil（走路由交集那条路）。
func (s *Service) cloudAgentChannelTextCapability(request CloudAgentRequest) *generation.TextCapabilityConfig {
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

// cloudAgentRouteIntersectionBudget 把可用路由归一成 runtime 的纯数字输入。
// 取所有 text 路由中最小的可用输入容量，而不是分别取最小窗口与最小输出：
// 两者落在不同路由时，小窗口会被高估，按高估预算装配的请求会被上游拒绝。
func cloudAgentRouteIntersectionBudget(routes []logicalmodel.CachedLogicalRoute, normalize func(*model.ChannelModel) (*generation.ModelCapabilityConfig, error), stepOutput ...int) (cloudAgentContextBudget, bool) {
	if normalize == nil {
		return cloudAgentContextBudget{}, false
	}
	capacities := make([]agentruntime.RouteCapacity, 0, len(routes))
	for _, route := range routes {
		if analytics.NormalizeCapability(route.CapabilitySpec.Capability) != "text" {
			continue
		}
		channelModel := route.ChannelModel
		config, err := normalize(&channelModel)
		if err != nil || config == nil || config.Text == nil {
			continue
		}
		capacities = append(capacities, agentruntime.RouteCapacity{
			ContextWindowTokens: config.Text.ContextWindowTokens,
			MaxOutputTokens:     config.Text.MaxOutputTokens,
		})
	}
	return agentruntime.RouteIntersectionBudget(capacities, stepOutput...)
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
	return canvasRuleResult(canvasruntime.AskUser(call))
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
	if state == nil || state.Approval != nil || len(state.Plan) != 0 || state.Request.readOnlyProfile || state.Request.PermissionMode != "request_approval" {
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
	// Legacy capability JSON used maxImages as the only vision signal.
	return config.References.MaxImages > 0
}
