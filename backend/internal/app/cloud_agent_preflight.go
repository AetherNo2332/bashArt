package app

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/agent/sessionprewarm"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/platform"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"context"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvascommand/facade"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
)

// cloudAgentHandleMediaBatchControlFallback 只在调度绕过批次执行器时触发：
// media_batch_control 必须由 advanceCloudAgentMediaBatchControl 在检查点内处理。
func cloudAgentHandleMediaBatchControlFallback(*repository.Repository, string, *cloudAgentRuntime, cloudAgentCall, ...*Service) (any, error) {
	return nil, kernel.BadAuthRequest("批次控制只能在批次执行器里处理，请重试本次调用")
}

// cloudAgentHandleCanvasPreflight 是批量生成前的只读体检。静态检查（节点能否提交、提示词、
// 参考就绪、@标签）总会执行；带模型选择时再逐条做无扣费准入，核对能力、报价与本轮预算。
// 体检不创建任务、不预留积分，结果只是建议；真正提交时仍以准入为准。
func cloudAgentHandleCanvasPreflight(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Service) (any, error) {
	if len(services) == 0 || services[0] == nil || state == nil {
		return nil, kernel.BadAuthRequest("体检服务不可用")
	}
	s := services[0]
	args, err := s.decodeCloudAgentBatchSelection(userID, call.Function.Arguments)
	if err != nil {
		return nil, err
	}
	canvas, _, doc, err := repo.CanvasDocumentMap(userID, state.Request.CanvasID)
	if err != nil {
		return nil, err
	}
	nodes, err := creationObjects(doc["nodes"])
	if err != nil {
		return nil, err
	}
	withModel := args.LogicalModelID != "" || (args.ChannelID != "" && args.ChannelModelKey != "")
	run, err := repo.CloudAgent(userID, state.RuntimeRunID)
	if err != nil {
		return nil, err
	}
	probe := cloudAgentMediaBatchProbeState(state)
	items := make([]map[string]any, 0, len(args.Items))
	failed, warned := 0, 0
	var total int64
	videoSeconds := 0
	activeLimitHit := false
	for index := range args.Items {
		entry, level, amount, seconds, limitHit, err := s.preflightCloudAgentItem(repo, run, probe, call, doc, nodes, canvas.ProjectID, args, index, withModel)
		if err != nil {
			return nil, err
		}
		total += amount
		videoSeconds += seconds
		activeLimitHit = activeLimitHit || limitHit
		switch level {
		case "error":
			failed++
		case "warning":
			warned++
		}
		entry["status"] = level
		items = append(items, entry)
	}
	result := map[string]any{
		"ok": failed == 0, "failed": failed, "warnings": warned, "total": len(items), "items": items,
	}
	budgetIssues, err := cloudAgentPreflightBudget(repo, userID, state, result, withModel, args.Mode, len(items), total, videoSeconds)
	if err != nil {
		return nil, err
	}
	if len(budgetIssues) > 0 {
		result["ok"] = false
		result["budgetIssues"] = budgetIssues
	}
	cloudAgentPreflightSummary(result, failed, warned, len(items), total, budgetIssues, activeLimitHit)
	return result, nil
}

func cloudAgentPreflightReferences(repo *repository.Repository, userID, projectID string, nodes map[string]map[string]any, a cloudAgentMediaArgs, mode string, fail, warn func(string)) {
	counts := map[string]int{}
	for _, refID := range a.ReferenceNodeIDs {
		ref := nodes[refID]
		label := kernel.TruncateRunes(stringValue(ref["title"]), 30)
		if _, field, refErr := canvasruntime.ReadMediaReference(repo, userID, projectID, mediaJSON(ref)); refErr != nil {
			fail(fmt.Sprintf("参考《%s》还不能用：%s", label, cloudAgentSafeToolError(refErr)))
		} else {
			counts[field]++
		}
	}
	for _, mention := range agenttool.MediaMentions(a.Prompt) {
		field := map[string]string{"图片": "referenceImages", "视频": "referenceVideos", "音频": "referenceAudios"}
		for label, key := range field {
			if strings.HasPrefix(mention, "@"+label) {
				number, _ := strconv.Atoi(strings.TrimPrefix(mention, "@"+label))
				if number > counts[key] {
					fail(fmt.Sprintf("提示词里的 %s 没有对应的参考连线", mention))
				}
			}
		}
	}
	if utf8.RuneCountInString(a.Prompt) > 16000 {
		fail("提示词超过 16000 字符")
	}
	if mode == "video" && len(a.ReferenceNodeIDs) == 0 {
		warn("没有参考图，将按文生视频提交，人物和场景一致性靠提示词")
	}
	if mode == "image" && len(a.ReferenceNodeIDs) == 0 {
		warn("没有资产参考，跨镜头一致性可能不稳定")
	}

}

func (s *Service) preflightCloudAgentModel(run *model.CloudAgentExecution, probe *cloudAgentRuntime, call cloudAgentCall, index int, a cloudAgentMediaArgs, entry map[string]any, fail, warn func(string)) (int64, int, bool, error) {
	var total int64
	videoSeconds := 0
	activeLimitHit := false
	userID := run.UserID
	itemCall, callErr := cloudAgentMediaBatchItemCall(call.ID, index, a)
	if callErr != nil {
		return 0, 0, false, callErr
	}
	req, plan, prepareErr := s.prepareCloudAgentInternalMedia(run, probe, itemCall, a)
	if prepareErr != nil {
		fail("准入未通过：" + cloudAgentSafeToolError(prepareErr))
	} else {
		preparation := &creationTaskPreparation{}
		req.creationPrepare = preparation
		task, createErr := s.CreateTask(userID, req)
		switch {
		case createErr != nil && strings.Contains(createErr.Error(), "同时排队或运行的任务"):
			activeLimitHit = true
			warn("当前同时任务已满，暂时无法核对报价")
		case createErr != nil:
			fail("准入未通过：" + cloudAgentSafeToolError(createErr))
		default:
			if defaultsErr := applyCloudAgentResolvedMediaDefaults(&req, plan, task); defaultsErr != nil {
				fail("规格解析未通过：" + cloudAgentSafeToolError(defaultsErr))
			} else {
				amount := int64(0)
				if preparation.Order != nil {
					amount = preparation.Order.AmountMicrocredits
				}
				total = amount
				videoSeconds = plan.Args.Duration
				entry["quote"] = cloudAgentCreditsLabel(amount)
				spec := []string{}
				for _, value := range []string{plan.Args.Size, plan.Args.Quality, plan.Args.ImageResolution} {
					if strings.TrimSpace(value) != "" {
						spec = append(spec, value)
					}
				}
				if plan.Args.Duration > 0 {
					spec = append(spec, fmt.Sprintf("%d秒", plan.Args.Duration))
				}
				entry["spec"] = strings.Join(spec, " · ")
			}
		}
	}
	return total, videoSeconds, activeLimitHit, nil
}

func cloudAgentPreflightBudget(repo *repository.Repository, userID string, state *cloudAgentRuntime, result map[string]any, withModel bool, mode string, itemCount int, total int64, videoSeconds int) ([]string, error) {
	budgetIssues := []string{}
	if withModel {
		budget := state.Request.Budget
		orders, err := repo.BillingOrdersByTaskIDs(userID, state.TaskIDs)
		if err != nil {
			return nil, err
		}
		remaining := int64(math.Floor(budget.MaxCredits * float64(billing.CreditScale)))
		for _, order := range orders {
			remaining -= order.AmountMicrocredits
		}
		result["estimatedCredits"] = cloudAgentCreditsLabel(total)
		result["remainingCredits"] = cloudAgentCreditsLabel(remaining)
		if total > remaining {
			budgetIssues = append(budgetIssues, fmt.Sprintf("预计 %s，超过本轮剩余积分 %s", cloudAgentCreditsLabel(total), cloudAgentCreditsLabel(remaining)))
		}
		if budget.MaxGenerationTasks > 0 && state.Generations+itemCount > budget.MaxGenerationTasks {
			budgetIssues = append(budgetIssues, fmt.Sprintf("本轮最多还能生成 %d 条", budget.MaxGenerationTasks-state.Generations))
		}
		if mode == "video" && budget.MaxVideoSeconds > 0 && state.VideoSeconds+videoSeconds > budget.MaxVideoSeconds {
			budgetIssues = append(budgetIssues, fmt.Sprintf("视频共 %d 秒，超过本轮剩余时长 %d 秒", videoSeconds, budget.MaxVideoSeconds-state.VideoSeconds))
		}
	}

	return budgetIssues, nil
}

func (s *Service) preflightCloudAgentItem(repo *repository.Repository, run *model.CloudAgentExecution, probe *cloudAgentRuntime, call cloudAgentCall, doc map[string]any, nodes map[string]map[string]any, projectID string, args cloudAgentMediaBatchArgs, index int, withModel bool) (map[string]any, string, int64, int, bool, error) {
	var total int64
	videoSeconds := 0
	activeLimitHit := false
	userID := run.UserID
	nodeID := args.Items[index].NodeID
	entry := map[string]any{"index": index, "nodeId": nodeID}
	if node := nodes[nodeID]; node != nil {
		entry["title"] = kernel.TruncateRunes(stringValue(node["title"]), 60)
	}
	level := "ok"
	issues := []string{}
	fail := func(message string) {
		issues = append(issues, kernel.TruncateRunes(message, 160))
		level = "error"
	}
	warn := func(message string) {
		issues = append(issues, kernel.TruncateRunes(message, 160))
		if level == "ok" {
			level = "warning"
		}
	}
	a, argErr := cloudAgentMediaBatchItemArgs(doc, args, index)
	if argErr != nil {
		fail(cloudAgentSafeToolError(argErr))
	} else {
		cloudAgentPreflightReferences(repo, userID, projectID, nodes, a, args.Mode, fail, warn)
		if withModel && level != "error" {
			amount, seconds, limitHit, err := s.preflightCloudAgentModel(run, probe, call, index, a, entry, fail, warn)
			if err != nil {
				return nil, "", 0, 0, false, err
			}
			total = amount
			videoSeconds = seconds
			activeLimitHit = activeLimitHit || limitHit
		}
	}
	if len(issues) > 0 {
		entry["issues"] = issues
	}
	return entry, level, total, videoSeconds, activeLimitHit, nil
}

func cloudAgentPreflightSummary(result map[string]any, failed, warned, itemCount int, total int64, budgetIssues []string, activeLimitHit bool) {
	summary := fmt.Sprintf("体检：%d 失败 / %d 警告（共 %d 条）", failed, warned, itemCount)
	if total > 0 {
		summary += "，预计 " + cloudAgentCreditsLabel(total)
	}
	if len(budgetIssues) > 0 {
		summary += "；预算：" + strings.Join(budgetIssues, "；")
	}
	if activeLimitHit {
		summary += "；部分报价因同时任务已满未核对"
	}
	result["summary"] = summary
	if result["ok"] == true {
		result["next"] = "可以用 canvas 的 run 子命令按相同目标提交生成（需审批）；条目多或模型新时建议 --canary 先试跑"
	} else {
		result["next"] = "先修正失败项（补提示词、等待参考生成完成、移出已有结果的节点或拆批），再重新体检"
	}
}

func (s *Service) cloudAgentPrewarmExecute(userID string, req CloudAgentRequest, program string, items []CloudAgentPrewarmTool, strict bool, skills []cloudAgentSkill) ([]map[string]any, map[string]cloudAgentCachedToolResult, *cloudAgentCanvasReadLedger, error) {
	reader := &cloudAgentPrewarmReader{service: s, userID: userID, request: req, current: &cloudAgentRuntime{RuntimeRunID: "prewarm", SkillRuntimeMode: cloudAgentSkillRuntimeNative, Request: req, Skills: skills, Decisions: map[string]string{}}}
	entries, err := sessionprewarm.Execute(reader, runops.PrewarmCompiler{}, program, items, strict)
	if err != nil {
		return nil, nil, nil, err
	}
	results := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		result := map[string]any{"tool": entry.Tool}
		if len(entry.Arguments) > 0 {
			var arguments any
			if err := json.Unmarshal(entry.Arguments, &arguments); err != nil {
				return nil, nil, nil, err
			}
			result["arguments"] = arguments
		}
		if len(entry.Result) > 0 {
			result["result"] = entry.Result
		} else {
			result["error"] = entry.Error
		}
		results = append(results, result)
	}
	return results, reader.current.ToolReadResults, reader.current.CanvasRead, nil
}

type cloudAgentPrewarmReader struct {
	service *Service
	userID  string
	request CloudAgentRequest
	current *cloudAgentRuntime
}

type cloudAgentPrewarmAttempt struct {
	reader   *cloudAgentPrewarmReader
	next     *cloudAgentRuntime
	result   any
	outcomes []cloudAgentCanvasOpOutcome
	err      error
}

func (a *cloudAgentPrewarmAttempt) Result() (json.RawMessage, error) {
	return sessionprewarm.Marshal(a.result)
}

func (a *cloudAgentPrewarmAttempt) Failure(program string) error {
	return runops.PrewarmFailure(program, a.outcomes, a.err)
}

func (a *cloudAgentPrewarmAttempt) Commit() { a.reader.current = a.next }

func (r *cloudAgentPrewarmReader) SafeError(err error) string { return cloudAgentSafeToolError(err) }

func (r *cloudAgentPrewarmReader) Read(item CloudAgentPrewarmTool, id string) (sessionprewarm.Attempt, error) {
	attempt := &cloudAgentPrewarmAttempt{reader: r, next: &cloudAgentRuntime{}}
	raw, err := json.Marshal(r.current)
	if err != nil {
		attempt.err = err
		return attempt, err
	}
	if err := json.Unmarshal(raw, attempt.next); err != nil {
		attempt.err = err
		return attempt, err
	}
	attempt.next.Request.ReadOnlyProfile = r.current.Request.ReadOnlyProfile
	attempt.next.Request.PrewarmItems = r.current.Request.PrewarmItems
	call := cloudAgentCall{ID: id}
	call.Function.Name = item.Tool
	call.Function.Arguments = item.Arguments
	if item.Tool == "canvas" {
		attempt.result, attempt.outcomes, attempt.err = r.readProgram(attempt.next, call)
	} else {
		attempt.result, attempt.err = cloudAgentReadToolCached(r.service.repo, r.userID, attempt.next, call, r.service)
	}
	return attempt, attempt.err
}

func (r *cloudAgentPrewarmReader) readProgram(state *cloudAgentRuntime, call cloudAgentCall) (any, []cloudAgentCanvasOpOutcome, error) {
	compiled, err := runops.CompileReadPrewarm(call)
	if err != nil {
		return nil, nil, err
	}
	return cloudAgentCanvasCommandRunCompiledOutcomes(r.service.repo, r.userID, strings.TrimSpace(r.request.CanvasID), state, call, compiled, platform.RuntimePolicySetting{}, nil, r.service)
}

// Direct canvas owner aliases shared by runtime and command consumers.
type cloudAgentCanvasCall = runops.ProgramCall
type cloudAgentCanvasProgram = runops.Program
type cloudAgentCanvasOpOutcome = runops.OpOutcome

var planToProgram = runops.PlanToProgram
var cloudAgentCanvasWriteOps = runops.WriteOps
var cloudAgentCanvasShouldRun = runops.ShouldRun
var cloudAgentCanvasProgramReceipt = runops.ProgramReceipt
var cloudAgentCanvasOpText = runops.OpText
var cloudAgentCanvasNoProgress = runops.NoProgress
var cloudAgentCanvasAllReads = runops.AllReads
var cloudAgentCanvasJoinReadOutputs = runops.JoinReadOutputs
var cloudAgentCanvasFirstError = runops.FirstError

type cloudAgentNodeCapability = capability.Descriptor

var canvasCapabilityRegistry = capability.BuiltinRegistry()

const cloudAgentCapabilitySetVersion = capability.SetVersion

var cloudAgentNodeCapabilityForType = canvasCapabilityRegistry.Resolve
var cloudAgentNodeCapabilityForGenerationMode = canvasCapabilityRegistry.ResolveGenerationMode
var cloudAgentNodeTypeNames = canvasCapabilityRegistry.Types
var cloudAgentGenerationModeNames = canvasruntime.GenerationModeNames
var cloudAgentGenerationModeSupported = canvasruntime.GenerationModeSupported
var cloudAgentCapabilitySetHash = canvasruntime.CapabilitySetHash

type CloudAgentCapabilitySet = canvasruntime.CapabilitySet

var CloudAgentCapabilitySetInfo = canvasruntime.CapabilitySetInfo
var cloudAgentPreviewBuildBoard = canvasruntime.PreviewBuildBoard
var cloudAgentApprovalCallHash = canvasruntime.ApprovalCallHash
var cloudAgentLayoutLane = canvasruntime.LayoutLane
var cloudAgentAddedNodeSize = canvasruntime.AddedNodeSize
var cloudAgentSnapshotConflictError = canvasruntime.SnapshotConflictError
var cloudAgentSnapshotConflict = canvasruntime.SnapshotConflict
var cloudAgentMutationRecorderForRun = canvasruntime.MutationRecorderForRun
var recordCloudAgentCanvasMutation = canvasruntime.RecordCanvasMutation
var cloudAgentWriteCall = canvasruntime.WriteCall
var cloudAgentWrite = canvasruntime.WriteTool
var cloudAgentCanvasWriteTool = canvasruntime.CanvasWriteTool
var cloudAgentStrings = canvasruntime.CloudAgentStrings

type agentCanvasArgs = canvasruntime.CanvasArgs
type agentCanvasOp = canvasruntime.CanvasOp
type cloudAgentMutationInput = canvasruntime.Mutation
type cloudAgentMutationRecorder = canvasruntime.MutationRecorder
type cloudAgentApprovalPreview = agentadapter.MutationPreview
type cloudAgentApprovalPreviewItem = agentadapter.MutationPreviewItem
type canvasNodeFieldProjection = canvasruntime.NodeFieldProjection
type cloudAgentNodeModels = canvasruntime.NodeModels

var dedupeStrings = agentadapter.DedupeStrings
var applyCloudAgentNodePatch = canvasruntime.ApplyCloudAgentNodePatch
var normalizeCloudAgentNodeModelPatch = canvasruntime.NormalizeCloudAgentNodeModelPatch
var cloudAgentNodeModelPatchSchema = canvasruntime.CloudAgentNodeModelPatchSchema
var cloudAgentNodeModelMode = canvasruntime.CloudAgentNodeModelMode
var cloudAgentStoredNodeSelection = canvasruntime.CloudAgentStoredNodeSelection

type canvasVideoDurationCapability = canvasruntime.VideoDurationCapability
type canvasVideoBooleanCapability = canvasruntime.VideoBooleanCapability
type canvasVideoNodeCapability = canvasruntime.VideoNodeCapability

var canvasVideoSemanticDuration = canvasruntime.CanvasVideoSemanticDuration
var canvasVideoSemanticAudio = canvasruntime.CanvasVideoSemanticAudio
var canvasVideoDurationFromConstraint = canvasruntime.CanvasVideoDurationFromConstraint
var canvasVideoDurationFromProfile = canvasruntime.CanvasVideoDurationFromProfile
var canvasVideoBooleanFromConstraint = canvasruntime.CanvasVideoBooleanFromConstraint
var canvasVideoClampDuration = canvasruntime.CanvasVideoClampDuration
var canvasVideoDurationValid = canvasruntime.CanvasVideoDurationValid
var canvasVideoResolveRatio = canvasruntime.CanvasVideoResolveRatio
var canvasVideoResolveResolution = canvasruntime.CanvasVideoResolveResolution
var canvasVideoResolutionKey = canvasruntime.CanvasVideoResolutionKey
var canvasVideoSemanticRatios = canvasruntime.CanvasVideoSemanticRatios
var canvasVideoSemanticRatio = canvasruntime.CanvasVideoSemanticRatio
var greatestCommonDivisor = canvasruntime.GreatestCommonDivisor
var optionStringValues = canvasruntime.OptionStringValues
var optionIntValues = canvasruntime.OptionIntValues
var canvasVideoStringValues = canvasruntime.CanvasVideoStringValues
var canvasVideoIntValues = canvasruntime.CanvasVideoIntValues
var canvasVideoBoolValues = canvasruntime.CanvasVideoBoolValues
var canvasVideoNumber = canvasruntime.CanvasVideoNumber
var canvasVideoIntValue = canvasruntime.CanvasVideoIntValue
var videoProfileDefaultRatio = canvasruntime.VideoProfileDefaultRatio
var videoProfileDefaultResolution = canvasruntime.VideoProfileDefaultResolution
var canvasVideoContainsInt = canvasruntime.CanvasVideoContainsInt
var acceptedSemanticRatio = canvasruntime.AcceptedSemanticRatio

type CloudAgentUndoResult = runops.UndoResult

// Shared checkpoint/wire adapters; domain decisions execute through injected owners.
func newCloudAgentNodeModels(s *Service, tx *repository.Repository, userID string) *cloudAgentNodeModels {
	var identity canvasruntime.NodeModelHost
	var projection canvasruntime.NodeProjectionHost = &runops.NodeProjectionHost{}
	if s != nil && s.AgentCanvasNodeHosts != nil {
		modelHost, projectionHost, err := s.AgentCanvasNodeHosts(tx, userID)
		if err != nil {
			projection = &runops.NodeProjectionHost{Cause: err}
		} else {
			identity, projection = modelHost, projectionHost
		}
	}
	return canvasruntime.NewNodeModels(identity, projection)
}

func firstCloudAgentNodeModels(values []*cloudAgentNodeModels) *cloudAgentNodeModels {
	if len(values) > 0 {
		return values[0]
	}
	return nil
}

func newCloudAgentNodeProjectionHost(tx *repository.Repository, userID string, services ...*Service) canvasruntime.NodeProjectionHost {
	s := firstService(services...)
	if s == nil || s.AgentCanvasNodeHosts == nil {
		return &runops.NodeProjectionHost{}
	}
	_, host, err := s.AgentCanvasNodeHosts(tx, userID)
	if err != nil {
		return &runops.NodeProjectionHost{Cause: err}
	}
	if host == nil {
		return &runops.NodeProjectionHost{}
	}
	return host
}

func newCanvasNodeFieldProjection(tx *repository.Repository, userID string, services ...*Service) *canvasNodeFieldProjection {
	return canvasruntime.NewNodeFieldProjection(nil, newCloudAgentNodeProjectionHost(tx, userID, services...))
}

func canvasVideoCapabilityFromSpec(spec generation.CapabilitySpec, defaults map[string]any, profile *generation.VideoCapabilityConfig) canvasVideoNodeCapability {
	return runops.TypedVideoCapability(spec, defaults, profile)
}

func creationObjects(value any) (map[string]map[string]any, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	indexed, err := canvasapp.DomainObjects(raw)
	if err != nil {
		return nil, err
	}
	var values map[string]map[string]any
	if err = logicalmodel.DecodeStateJSON(indexed, &values); err != nil {
		return nil, err
	}
	// Domain validated each object. Return original object pointers to preserve mutation writeback.
	objects := map[string]map[string]any{}
	for _, item := range value.([]any) {
		v := item.(map[string]any)
		objects[stringValue(v["id"])] = v
	}
	return objects, nil
}

func creationDocument(raw string) (map[string]any, error) {
	encoded, err := canvasapp.Document(json.RawMessage(raw))
	if err != nil {
		return nil, err
	}
	var value map[string]any
	err = logicalmodel.DecodeStateJSON(encoded, &value)
	return value, err
}

func creationAddedNode(op cpapp.CreationCanvasOp) map[string]any {
	raw, err := canvasapp.AddedNode(mediaJSON(op))
	if err != nil {
		panic(fmt.Errorf("canvas node codec: %w", err))
	}
	var node map[string]any
	if err = logicalmodel.DecodeStateJSON(raw, &node); err != nil {
		panic(err)
	}
	return node
}

func cloudAgentCanvasCommandRunCompiledOutcomes(repo *repository.Repository, userID, canvasID string, state *cloudAgentRuntime, call cloudAgentCall, program *cloudAgentCanvasProgram, policy platform.RuntimePolicySetting, _ cloudAgentMutationRecorder, services ...*Service) (any, []cloudAgentCanvasOpOutcome, error) {
	if state == nil || state.Request.CanvasID != canvasID {
		return nil, nil, runops.ErrUnavailable
	}
	session, owned, before, err := firstService(services...).canvasFacadeSession(repo, userID, state, call, policy)
	if err != nil {
		return nil, nil, err
	}
	receipt, err := runops.PreexecuteCommand(context.Background(), facade.New(session.Container()), session.Context(), call, program)
	if err != nil {
		return nil, nil, err
	}
	if err = applyCanvasFacadeEffects(state, before, owned); err != nil {
		return nil, nil, err
	}
	result, outcomes := receiptToApp(receipt, program)
	return result, outcomes, nil
}
