package bootstrap

import (
	"encoding/json"
	"fmt"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/agent/pi"
	agentreceiptcontract "yingce/backend/internal/agent/receipt"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const cloudAgentContextCompactionOperation = agentcontext.CompactionOperation
const (
	cloudAgentMaxCompactionsPerRun = agentcontext.MaxCompactionsPerRun
	cloudAgentContextKeepPairs     = agentcontext.KeepContextPairs
)

type cloudAgentContextCompaction struct {
	Status               string                        `json:"status"`
	SourceBytes          int                           `json:"sourceBytes"`
	TurnCount            int                           `json:"turnCount"`
	PiOperationID        string                        `json:"piOperationId,omitempty"`
	PiSourceDigest       string                        `json:"piSourceDigest,omitempty"`
	PiSessionRevision    int64                         `json:"piSessionRevision,omitempty"`
	PiSourceLeafID       string                        `json:"piSourceLeafId,omitempty"`
	PiFirstKeptEntryID   string                        `json:"piFirstKeptEntryId,omitempty"`
	PiFirstKeptIndex     int                           `json:"piFirstKeptIndex,omitempty"`
	PiReason             string                        `json:"piReason,omitempty"`
	PiWillRetry          bool                          `json:"piWillRetry,omitempty"`
	PiTokensBefore       int                           `json:"piTokensBefore,omitempty"`
	PiNative             *cloudAgentPiNativeCompaction `json:"piNative,omitempty"`
	PiFallbackCheckpoint *agentcontext.Checkpoint      `json:"piFallbackCheckpoint,omitempty"`
	PiFallbackReason     string                        `json:"piFallbackReason,omitempty"`
	Resume               bool                          `json:"resume,omitempty"`
	ProjectedTokens      int                           `json:"projectedTokens,omitempty"`
	UsableInputTokens    int                           `json:"usableInputTokens,omitempty"`
	Ratio                float64                       `json:"ratio,omitempty"`
	TokenSource          string                        `json:"tokenSource,omitempty"`
}
type cloudAgentPressureReading = agentcontext.PressureReading

func cloudAgentCompactionReadingFor(budget cloudAgentContextBudget, projectedTokens int, state *cloudAgentRuntime) (cloudAgentPressureReading, bool) {
	var anchor *cloudAgentTokenAnchor
	if state != nil {
		anchor = state.TokenAnchor
	}
	return agentcontext.CompactionReading(budget, projectedTokens, anchor)
}
func cloudAgentContextShouldCompact(historyMessages, encodedBytes int) bool {
	return agentcontext.ShouldCompact(historyMessages, encodedBytes, agentcontext.ThresholdHistoryMessages, agentcontext.ThresholdBytes)
}
func cloudAgentCompactionSourceFacts(state *cloudAgentRuntime) (int, int) {
	raw, err := json.Marshal(state.Canonical.Messages)
	if err != nil {
		raw = nil
	}
	return len(raw), cloudAgentConversationTurnCount(state.Canonical.Messages)
}
func cloudAgentCompactionEventPayload(reading cloudAgentPressureReading, hasReading bool, sourceBytes, turnCount int) map[string]any {
	return contextMetricResult(agentcontext.CompactionEvent(reading, hasReading, sourceBytes, turnCount), nil)
}
func (s *Host) cloudAgentRequestCompaction(run *model.CloudAgentExecution, state *cloudAgentRuntime, budget cloudAgentContextBudget, projectedTokens int) (bool, error) {
	if run == nil || state == nil {
		return false, nil
	}
	projection, err := agentcontext.ProjectCompaction(agentcontext.CompactionFacts{
		Pending: state.ContextCompaction != nil, ActiveTaskID: state.ActiveTaskID,
		Count: state.ContextCompactionCount, Budget: budget, EstimatedTokens: projectedTokens, Anchor: state.TokenAnchor,
	}, mediaDecode[[]json.RawMessage](contextMetricJSON(state.Canonical.Messages), nil))
	if err != nil {
		return false, err
	}
	if !projection.Needed {
		return false, nil
	}
	request := projection.Request
	state.ContextCompaction = &cloudAgentContextCompaction{Status: request.Status, SourceBytes: request.SourceBytes, TurnCount: request.TurnCount, Resume: request.Resume, ProjectedTokens: request.ProjectedTokens, UsableInputTokens: request.UsableInputTokens, Ratio: request.Ratio, TokenSource: request.TokenSource}
	state.event(run.ID, projection.Event.Type, contextMetricResult(projection.Event.Payload, nil))
	return true, s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return cloudAgentSave(current, state)
	})
}
func cloudAgentConversationTurnCount(messages []map[string]any) int {
	return agentcontext.ConversationTurnCount(cloudAgentHistoryMessages(messages))
}

func cloudAgentContextFacts(events []cloudAgentEvent) []map[string]any {
	facts := make([]agentcontext.EventFact, len(events))
	for index, event := range events {
		facts[index] = agentcontext.EventFact{Type: event.Type, Seq: int64(event.Seq), Payload: contextMetricJSON(event.Payload)}
	}
	raw, err := agentcontext.CompactionEventFacts(facts)
	if err != nil {
		panic(err)
	}
	result := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		result = append(result, contextMetricResult(item, nil))
	}
	return result
}
func cloudAgentJSON(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return "null"
	}
	return string(raw)
}
func cloudAgentFallbackCheckpoint(state *cloudAgentRuntime) agentcontext.Checkpoint {
	facts := agentcontext.FallbackFacts{Messages: cloudAgentHistoryMessages(state.Canonical.Messages), UserPrompt: state.CreativeAnchor.UserPrompt, CurrentPrompt: state.Request.Prompt, PermissionMode: state.Request.PermissionMode, MaxCredits: state.Request.Budget.MaxCredits}
	var pendingTurns *int
	if state.ContextCompaction != nil {
		pendingTurns = &state.ContextCompaction.TurnCount
	}
	for key, value := range state.Decisions {
		facts.Decisions = append(facts.Decisions, agentcontext.DecisionFact{Key: key, Value: value})
	}
	events := make([]agentcontext.EventFact, 0, len(state.Events))
	for _, event := range state.Events {
		events = append(events, agentcontext.EventFact{Type: event.Type, Seq: int64(event.Seq), Payload: contextMetricJSON(event.Payload)})
	}
	checkpoint, err := agentcontext.FallbackFromEvents(facts, events, pendingTurns)
	if err != nil {
		panic(err)
	}
	return checkpoint
}

var cloudAgentBoundCheckpoint = agentcontext.BoundCheckpoint

func (s *Host) completeCloudAgentContextFallback(run *model.CloudAgentExecution, state *cloudAgentRuntime, reason string) error {
	checkpoint := cloudAgentFallbackCheckpoint(state)
	return s.persistCloudAgentContextCheckpoint(run, state, checkpoint, "fallback", reason)
}
func (s *Host) persistCloudAgentContextCheckpoint(run *model.CloudAgentExecution, state *cloudAgentRuntime, checkpoint agentcontext.Checkpoint, mode, reason string) error {
	return s.writeCloudAgentContextCheckpoint(run, state, checkpoint, mode, reason, false)
}
func (s *Host) finalizeCloudAgentInterruptedCompaction(run *model.CloudAgentExecution, state *cloudAgentRuntime, reason string) error {
	if run == nil || state == nil || state.ContextCompaction == nil {
		return nil
	}
	checkpoint := cloudAgentFallbackCheckpoint(state)
	return s.writeCloudAgentContextCheckpoint(run, state, checkpoint, "fallback", reason, true)
}
func (s *Host) writeCloudAgentContextCheckpoint(run *model.CloudAgentExecution, state *cloudAgentRuntime, checkpoint agentcontext.Checkpoint, mode, reason string, keepTerminal bool) error {
	checkpoint = cloudAgentBoundCheckpoint(checkpoint)
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return applyCloudAgentContextCheckpoint(run.ID, current, state, checkpoint, mode, reason, keepTerminal)
	})
}
func applyCloudAgentContextCheckpoint(runID string, current *model.CloudAgentExecution, state *cloudAgentRuntime, checkpoint agentcontext.Checkpoint, mode, reason string, keepTerminal bool) error {
	facts := agentcontext.CheckpointTransitionFacts{Checkpoint: checkpoint, Mode: mode, CurrentStatus: current.Status, KeepTerminal: keepTerminal}
	if pending := state.ContextCompaction; pending != nil {
		facts.Pending = true
		facts.Resume = pending.Resume
		facts.PiOperationID = pending.PiOperationID
		facts.FirstKeptIndex = pending.PiFirstKeptIndex
	}
	projection, err := agentcontext.ProjectCheckpoint(agentcontext.CheckpointProjectionFacts{
		Transition: facts, Messages: mediaDecode[[]json.RawMessage](contextMetricJSON(state.Canonical.Messages), nil), Reason: reason,
	})
	if err != nil {
		return fmt.Errorf("%w: %v", errCloudAgentCheckpoint, err)
	}
	transition := projection.Transition
	checkpoint = transition.Checkpoint
	state.ContextCheckpoint = &checkpoint
	state.TextHistory = projection.TextHistory
	state.HistoryIncludesCurrent = projection.HistoryIncludesCurrent
	original := state.Canonical.Messages
	state.Canonical.Messages = make([]map[string]any, len(projection.Messages))
	for index, message := range projection.Messages {
		if transition.NativeTail && index >= 2 {
			break
		}
		state.Canonical.Messages[index] = contextMetricResult(message, nil)
	}
	if transition.NativeTail {
		state.Canonical.Messages = append(state.Canonical.Messages[:2:2], original[transition.TailIndex:]...)
	}
	state.SkillReads = nil
	state.ActiveTaskID, state.ActiveTextDraft = "", ""
	state.ContextCompaction = nil
	state.ContextCompactionCount += transition.CountIncrement
	current.Status = transition.Status
	state.TokenAnchor = nil
	for _, event := range projection.Events {
		state.event(runID, event.Type, contextMetricResult(event.Payload, nil))
	}
	return cloudAgentSave(current, state)
}

func cloudAgentActivatedCategories(state *cloudAgentRuntime) []string {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentActivatedCategories(view)
}
func cloudAgentAdmissionFor(state *cloudAgentRuntime, index int) (canvasruntime.CloudAgentCallAdmission, bool) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentAdmissionFor(view, index)
}
func cloudAgentAdvertisedTool(state *cloudAgentRuntime, name string) (map[string]any, bool) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentAdvertisedTool(view, name)
}
func cloudAgentAdvertisedToolNames(req CloudAgentRequest) []string {
	return canvasruntime.CloudAgentAdvertisedToolNames(cloudAgentToolRequest(req))
}
func cloudAgentArgumentFeedback(state *cloudAgentRuntime, call cloudAgentCall, detail map[string]any) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	canvasruntime.CloudAgentArgumentFeedback(view, call, detail)
}
func cloudAgentCallPermitted(state *cloudAgentRuntime, call cloudAgentCall) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentCallPermitted(view, call)
}
func cloudAgentInvalidateReadCache(state *cloudAgentRuntime) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	canvasruntime.CloudAgentInvalidateReadCache(view)
}
func cloudAgentNextAdvertisedToolNames(state *cloudAgentRuntime) []string {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentNextAdvertisedToolNames(view)
}
func cloudAgentPlatformToolNames() map[string]bool {
	return canvasruntime.CloudAgentPlatformToolNames(cloudAgentToolRequest(CloudAgentRequest{}).Environment)
}
func cloudAgentPreflightBatch(state *cloudAgentRuntime, calls []cloudAgentCall) []canvasruntime.CloudAgentCallAdmission {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentPreflightBatch(view, calls)
}
func cloudAgentReadOnlyDirectorWrite(state *cloudAgentRuntime, call cloudAgentCall) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentReadOnlyDirectorWrite(view, call)
}
func cloudAgentReadResultInContext(state *cloudAgentRuntime, result json.RawMessage) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentReadResultInContext(view, result)
}
func cloudAgentReceiptForAgentWithState(state *cloudAgentRuntime, toolName string, result any, err error) any {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentReceiptForAgentWithState(view, toolName, result, err)
}
func cloudAgentRecordToolResult(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, result any, err error) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	canvasruntime.CloudAgentRecordToolResult(run, view, call, result, err)
}
func cloudAgentScrubModelToolResult(state *cloudAgentRuntime, toolName string, result any) any {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentScrubModelToolResult(view, toolName, result)
}
func cloudAgentSnapshotFeedback(state *cloudAgentRuntime, call cloudAgentCall, detail map[string]any) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	canvasruntime.CloudAgentSnapshotFeedback(view, call, detail)
}
func cloudAgentToolAdvertisedForRun(state *cloudAgentRuntime, name string) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentToolAdvertisedForRun(view, name)
}
func cloudAgentToolErrorClass(req CloudAgentRequest, call cloudAgentCall, err error, allowed bool) (string, bool, string) {
	return canvasruntime.CloudAgentToolErrorClass(cloudAgentToolRequest(req), call, err, allowed)
}
func cloudAgentToolInScope(state *cloudAgentRuntime, name string) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentToolInScope(view, name)
}
func cloudAgentToolParameterContracts(name string, schema map[string]any) {
	canvasruntime.CloudAgentToolParameterContracts(cloudAgentSchemaHost{}, name, schema)
}
func cloudAgentToolResult(runID string, state *cloudAgentRuntime, call cloudAgentCall, result any, err error) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentToolResult(runID, view, call, result, err)
}
func cloudAgentTrackToolRepair(runID string, state *cloudAgentRuntime, call cloudAgentCall, result any, err error, payload map[string]any) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentTrackToolRepair(runID, view, call, result, err, payload)
}
func cloudAgentUnadvertisedToolAdmission(state *cloudAgentRuntime, name string) (string, string) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentUnadvertisedToolAdmission(view, name)
}
func validateCloudAgentRuntimeEnvironmentConflicts(state *cloudAgentRuntime) error {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.ValidateCloudAgentRuntimeEnvironmentConflicts(view)
}

const cloudAgentRereadTargetMessage = canvasruntime.CloudAgentRereadTargetMessage

var cloudAgentScrubModelValue = agentreceiptcontract.ScrubModelValue[any]

const cloudAgentAdmissionBatchCancel = canvasruntime.CloudAgentAdmissionBatchCancel

var cloudAgentAdmissionError = canvasruntime.CloudAgentAdmissionError

const cloudAgentAdmissionInvalidOutput = canvasruntime.CloudAgentAdmissionInvalidOutput
const cloudAgentAdmissionPermission = canvasruntime.CloudAgentAdmissionPermission
const cloudAgentAdmissionSingleWrite = canvasruntime.CloudAgentAdmissionSingleWrite

var cloudAgentAppendActivatedCategory = canvasruntime.CloudAgentAppendActivatedCategory
var cloudAgentCanvasCommandDestructive = canvasruntime.CloudAgentCanvasCommandDestructive
var cloudAgentCanvasCommandReadOnlyError = canvasruntime.CloudAgentCanvasCommandReadOnlyError
var cloudAgentCanvasSummaryFromRaw = canvasruntime.CloudAgentCanvasSummaryFromRaw
var cloudAgentCategoryChildren = canvasruntime.CloudAgentCategoryChildren
var cloudAgentFieldError = canvasruntime.CloudAgentFieldError
var cloudAgentIsToolCategory = canvasruntime.CloudAgentIsToolCategory
var cloudAgentJSONArgumentError = canvasruntime.CloudAgentJSONArgumentError
var cloudAgentLegacyStoryboardTool = canvasruntime.CloudAgentLegacyStoryboardTool
var cloudAgentMissingRequiredArguments = canvasruntime.CloudAgentMissingRequiredArguments
var cloudAgentProjectNodeFields = canvasruntime.CloudAgentProjectNodeFields
var cloudAgentReceiptForAgent = canvasruntime.CloudAgentReceiptForAgent
var cloudAgentReferenceMigrationRequired = canvasruntime.CloudAgentReferenceMigrationRequired
var cloudAgentSafeToolError = canvasruntime.CloudAgentSafeToolError
var cloudAgentScopedTools = canvasruntime.CloudAgentScopedTools
var cloudAgentSelectAdvertisedTools = canvasruntime.CloudAgentSelectAdvertisedTools

const cloudAgentToolAttemptLimit = canvasruntime.CloudAgentToolAttemptLimit

var cloudAgentToolCategory = canvasruntime.CloudAgentToolCategory

const cloudAgentToolDisclosureVersion = canvasruntime.CloudAgentToolDisclosureVersion
const cloudAgentToolErrorCallSkipped = canvasruntime.CloudAgentToolErrorCallSkipped
const cloudAgentToolErrorInvalidModelOutput = canvasruntime.CloudAgentToolErrorInvalidModelOutput

var cloudAgentToolErrorIsBusiness = canvasruntime.CloudAgentToolErrorIsBusiness
var cloudAgentToolErrorLabel = canvasruntime.CloudAgentToolErrorLabel

const cloudAgentToolErrorPermission = canvasruntime.CloudAgentToolErrorPermission
const cloudAgentToolErrorSchemaError = canvasruntime.CloudAgentToolErrorSchemaError
const cloudAgentToolErrorStateConflict = canvasruntime.CloudAgentToolErrorStateConflict
const cloudAgentToolErrorUnknown = canvasruntime.CloudAgentToolErrorUnknown
const cloudAgentToolErrorUpstream = canvasruntime.CloudAgentToolErrorUpstream

var cloudAgentToolNames = canvasruntime.CloudAgentToolNames
var cloudAgentToolStringSchema = canvasruntime.CloudAgentToolStringSchema
var cloudAgentToolText = canvasruntime.CloudAgentToolText
var cloudAgentToolsNamed = canvasruntime.CloudAgentToolsNamed
var cloudAgentVisibleTools = canvasruntime.CloudAgentVisibleTools
var cloudAgentVisibleToolsForCategories = canvasruntime.CloudAgentVisibleToolsForCategories
var errCloudAgentSnapshotConflict = canvasruntime.ErrCloudAgentSnapshotConflict
var validateCloudAgentToolArguments = canvasruntime.ValidateCloudAgentToolArguments

type cloudAgentCallAdmission = canvasruntime.CloudAgentCallAdmission
type cloudAgentToolRepair = canvasruntime.CloudAgentToolRepair
type cloudAgentEnvironmentConflict = canvasruntime.CloudAgentEnvironmentConflict
type cloudAgentCallAdmissionError = canvasruntime.CallAdmissionError
type cloudAgentArgumentError = canvasruntime.ArgumentError
type cloudAgentFieldArgumentError = canvasruntime.FieldArgumentError
type cloudAgentMediaVersionError = canvasruntime.MediaVersionError
type cloudAgentMediaAdmissionError = canvasruntime.MediaAdmissionError

var cloudAgentStrictArgumentObjectError = canvasruntime.CloudAgentStrictArgumentObjectError

func cloudAgentPrepareNativeCompaction(raw json.RawMessage, tokens int, source *cloudAgentPiCompactionSource, branch []cloudAgentPiCompactionEntry) (*cloudAgentPiNativeCompaction, error) {
	sourceRaw, err := json.Marshal(source)
	if err != nil {
		return nil, err
	}
	native, updated, err := pi.PreparedNativeSource(raw, tokens, sourceRaw, branch)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(updated, source); err != nil {
		return nil, err
	}
	return native, nil
}

func cloudAgentNativeCompactionView(c *cloudAgentContextCompaction) (*PiContextCompactionView, error) {
	if c == nil {
		return nil, pi.ErrOwnerUnavailable
	}
	return pi.NativeCompactionView(*piCompactionBoundary(c), c.PiNative)
}

func (s *Host) piNativeCompactionRun(userID, runID, owner, operationID string) (*model.CloudAgentExecution, cloudAgentRuntime, error) {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		return nil, cloudAgentRuntime{}, err
	}
	if cloudAgentRunTerminal(run.Status) {
		return nil, cloudAgentRuntime{}, kernel.Forbidden("Agent 运行已结束")
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, state, err
	}
	c := state.ContextCompaction
	if c == nil || c.PiOperationID != operationID || c.PiNative == nil {
		return nil, state, kernel.NotFound("Pi 原生压缩操作不存在")
	}
	session, _, err := s.repo.CloudAgentPiSession(userID, run.ConversationID)
	if err != nil {
		return nil, state, err
	}
	if err := pi.ValidateNativeSession(piCompactionSession(session), *piCompactionBoundary(c), runID); err != nil {
		return nil, state, err
	}
	return run, state, nil
}

func nativeCompactionCallIDs(prep piNativePreparation) []string { return pi.NativeCallIDs(prep) }

func (s *Host) PiNativeContextCompactionModel(userID, runID, owner, operationID string, input PiNativeCompactionModelRequest) (*PiNativeCompactionModelView, error) {
	run, state, err := s.piNativeCompactionRun(userID, runID, owner, operationID)
	if err != nil {
		return nil, err
	}
	native := state.ContextCompaction.PiNative
	return pi.ExecuteNativeModel(native, input, pi.NativeModelPorts{Read: s.piNativeTaskReader(userID), Enqueue: func(request pi.NativeModelRequest, fingerprint string) (pi.NativeCall, error) {
		return s.piEnqueueNativeCompactionCall(run, &state, native, request, fingerprint)
	}})
}

func validatePiNativeCompactionModelRequest(prep piNativePreparation, native *cloudAgentPiNativeCompaction, input PiNativeCompactionModelRequest) error {
	return pi.ValidateNativeModelRequest(prep, native, input)
}

// piEnqueueNativeCompactionCall records and enqueues a new native summary
// sub-call, and returns the call with the task ID set by the enqueue.
func (s *Host) piEnqueueNativeCompactionCall(run *model.CloudAgentExecution, state *cloudAgentRuntime, native *cloudAgentPiNativeCompaction, input PiNativeCompactionModelRequest, fingerprint string) (cloudAgentPiNativeCall, error) {
	raw, err := pi.PlanNativeCall(native, input, fingerprint, pi.NativeModelSelection{ChannelID: state.Request.ChannelID, ChannelModelKey: state.Request.ChannelModelKey, Model: state.Request.Model}, s.piNativeTaskReader(run.UserID))
	if err != nil {
		return cloudAgentPiNativeCall{}, err
	}
	var taskInput map[string]any
	if err := json.Unmarshal(raw, &taskInput); err != nil {
		return cloudAgentPiNativeCall{}, err
	}
	req := CreateTaskRequest{ProjectID: agentTaskProjectID(state.Request), Type: "canvas_text", Operation: cloudAgentContextCompactionOperation,
		Prompt: input.Prompt, Model: state.Request.Model, LogicalModelID: state.Request.LogicalModelID, Input: taskInput}
	if err := s.enqueueCloudAgentTask(run, state, req, nil); err != nil {
		return cloudAgentPiNativeCall{}, err
	}
	return native.Calls[input.CallID], nil
}

func piNativeTaskView(task *model.Task) pi.NativeTask {
	return pi.NativeTask{ID: task.ID, Status: string(task.Status), Result: json.RawMessage(task.ResultJSON)}
}
func (s *Host) piNativeTaskReader(userID string) func(string) (pi.NativeTask, error) {
	return func(id string) (pi.NativeTask, error) {
		task, err := s.repo.TaskForUser(userID, id)
		if err != nil {
			return pi.NativeTask{}, err
		}
		return piNativeTaskView(task), nil
	}
}

func (s *Host) PiFinishNativeContextCompaction(userID, runID, owner, operationID string, input PiNativeCompactionComplete) (*PiContextCompactionView, error) {
	run, state, err := s.piNativeCompactionRun(userID, runID, owner, operationID)
	if err != nil {
		return nil, err
	}
	c := state.ContextCompaction
	err = pi.FinishNative(c.PiNative, input, pi.NativeFinishPorts{Read: s.piNativeTaskReader(userID), Checkpoint: func(prep pi.NativePreparation, result pi.NativeSummaries, request pi.NativeComplete) (agentcontext.Checkpoint, string, string, error) {
		return piNativeCompactionCheckpoint(&state, prep, result.Texts, result.Failed, request)
	}, Save: func() error {
		c.Status = "ready"
		return s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			return cloudAgentSave(current, &state)
		})
	}})
	if err != nil {
		return nil, err
	}
	return cloudAgentNativeCompactionView(c)
}

// piNativeCompactionCheckpoint builds the bounded checkpoint and its mode: the
// verified native summary, or the server fallback when a sub-call failed.
func piNativeCompactionCheckpoint(state *cloudAgentRuntime, prep piNativePreparation, texts map[string]string, failed bool, input PiNativeCompactionComplete) (agentcontext.Checkpoint, string, string, error) {
	return pi.BuildNativeCheckpoint(prep, texts, failed, input, state.ContextCompaction.TurnCount, state.CreativeAnchor.UserPrompt, pi.NativeCheckpointPorts{Fallback: func() agentcontext.Checkpoint { return cloudAgentFallbackCheckpoint(state) }, Bound: cloudAgentBoundCheckpoint})
}
