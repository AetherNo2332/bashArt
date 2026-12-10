package bootstrap

import (
	"encoding/json"
	"fmt"
	"strings"
	"yingce/backend/internal/agent/sessionprewarm"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/platform"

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
func cloudAgentHandleMediaBatchControlFallback(*repository.Repository, string, *cloudAgentRuntime, cloudAgentCall, ...*Host) (any, error) {
	return nil, kernel.BadAuthRequest("批次控制只能在批次执行器里处理，请重试本次调用")
}

// cloudAgentHandleCanvasPreflight 是批量生成前的只读体检。静态检查（节点能否提交、提示词、
// 参考就绪、@标签）总会执行；带模型选择时再逐条做无扣费准入，核对能力、报价与本轮预算。
// 体检不创建任务、不预留积分，结果只是建议；真正提交时仍以准入为准。
func cloudAgentHandleCanvasPreflight(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Host) (any, error) {
	s := firstService(services...)
	if s == nil || s.AgentMedia == nil || state == nil {
		return nil, kernel.BadAuthRequest("体检服务不可用")
	}
	run, err := repo.CloudAgent(userID, state.RuntimeRunID)
	if err != nil {
		return nil, err
	}
	snapshot, err := cloudAgentMediaOperationSnapshot(run, state)
	if err != nil {
		return nil, err
	}
	return canvasRuleLegacyPreflightResult(s.AgentMedia.Preflight(snapshot, call))
}

func (s *Host) cloudAgentPrewarmExecute(userID string, req CloudAgentRequest, program string, items []CloudAgentPrewarmTool, strict bool, skills []cloudAgentSkill) ([]map[string]any, map[string]cloudAgentCachedToolResult, *cloudAgentCanvasReadLedger, error) {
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
	service *Host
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

func cloudAgentNodeCapabilityForType(nodeType string) (cloudAgentNodeCapability, bool) {
	return canvasCapabilityRegistry.Resolve(nodeType)
}

func cloudAgentNodeCapabilityForGenerationMode(mode string) (cloudAgentNodeCapability, bool) {
	return canvasCapabilityRegistry.ResolveGenerationMode(mode)
}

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
func newCloudAgentNodeModels(s *Host, tx *repository.Repository, userID string) *cloudAgentNodeModels {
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

func newCloudAgentNodeProjectionHost(tx *repository.Repository, userID string, services ...*Host) canvasruntime.NodeProjectionHost {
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

func newCanvasNodeFieldProjection(tx *repository.Repository, userID string, services ...*Host) *canvasNodeFieldProjection {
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

func cloudAgentCanvasCommandRunCompiledOutcomes(repo *repository.Repository, userID, canvasID string, state *cloudAgentRuntime, call cloudAgentCall, program *cloudAgentCanvasProgram, policy platform.RuntimePolicySetting, _ cloudAgentMutationRecorder, services ...*Host) (any, []cloudAgentCanvasOpOutcome, error) {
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
