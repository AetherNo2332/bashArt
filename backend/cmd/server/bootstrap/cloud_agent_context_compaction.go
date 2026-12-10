package bootstrap

import (
	"encoding/json"
	"fmt"
	agentcontext "yingce/backend/internal/agent/context"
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
	sourceBytes, _ := cloudAgentCompactionSourceFacts(state)
	request, payload, needed := agentcontext.PlanCompaction(agentcontext.CompactionFacts{Pending: state.ContextCompaction != nil, ActiveTaskID: state.ActiveTaskID, Count: state.ContextCompactionCount, Budget: budget, EstimatedTokens: projectedTokens, Anchor: state.TokenAnchor, Messages: cloudAgentHistoryMessages(state.Canonical.Messages), SourceBytes: sourceBytes})
	if !needed {
		return false, nil
	}
	state.ContextCompaction = &cloudAgentContextCompaction{Status: request.Status, SourceBytes: request.SourceBytes, TurnCount: request.TurnCount, Resume: request.Resume, ProjectedTokens: request.ProjectedTokens, UsableInputTokens: request.UsableInputTokens, Ratio: request.Ratio, TokenSource: request.TokenSource}
	state.event(run.ID, "context_compaction_requested", contextMetricResult(payload, nil))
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
	if state.ContextCompaction != nil {
		facts.Turns = state.ContextCompaction.TurnCount
	}
	for key, value := range state.Decisions {
		facts.Decisions = append(facts.Decisions, agentcontext.DecisionFact{Key: key, Value: value})
	}
	for _, fact := range cloudAgentContextFacts(state.Events) {
		facts.Events = append(facts.Events, contextMetricJSON(fact))
	}
	return agentcontext.FallbackCheckpoint(facts)
}
func cloudAgentBoundCheckpoint(checkpoint agentcontext.Checkpoint) agentcontext.Checkpoint {
	return agentcontext.BoundCheckpoint(checkpoint)
}
func (s *Host) completeCloudAgentContextFallback(run *model.CloudAgentExecution, state *cloudAgentRuntime, reason string) error {
	checkpoint := cloudAgentFallbackCheckpoint(state)
	if state.ContextCompaction != nil {
		checkpoint.CompactedTurnCount = state.ContextCompaction.TurnCount
	}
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
	checkpoint.CompactedTurnCount = state.ContextCompaction.TurnCount
	return s.writeCloudAgentContextCheckpoint(run, state, checkpoint, "fallback", reason, true)
}
func (s *Host) writeCloudAgentContextCheckpoint(run *model.CloudAgentExecution, state *cloudAgentRuntime, checkpoint agentcontext.Checkpoint, mode, reason string, keepTerminal bool) error {
	checkpoint = cloudAgentBoundCheckpoint(checkpoint)
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return applyCloudAgentContextCheckpoint(run.ID, current, state, checkpoint, mode, reason, keepTerminal)
	})
}
func applyCloudAgentContextCheckpoint(runID string, current *model.CloudAgentExecution, state *cloudAgentRuntime, checkpoint agentcontext.Checkpoint, mode, reason string, keepTerminal bool) error {
	facts := agentcontext.CheckpointTransitionFacts{Checkpoint: checkpoint, Mode: mode, Messages: cloudAgentHistoryMessages(state.Canonical.Messages), CurrentStatus: current.Status, KeepTerminal: keepTerminal}
	if pending := state.ContextCompaction; pending != nil {
		facts.Pending = true
		facts.Resume = pending.Resume
		facts.PiOperationID = pending.PiOperationID
		facts.FirstKeptIndex = pending.PiFirstKeptIndex
	}
	transition, err := agentcontext.PlanCheckpoint(facts)
	if err != nil {
		return fmt.Errorf("%w: %v", errCloudAgentCheckpoint, err)
	}
	checkpoint = transition.Checkpoint
	history := transition.History
	turnsBefore := cloudAgentConversationTurnCount(state.Canonical.Messages)
	beforeMessages := len(state.Canonical.Messages)
	beforeRaw, _ := json.Marshal(state.Canonical.Messages)
	beforeBytes, beforeTokens := len(beforeRaw), estimateCloudAgentTokens(beforeRaw)
	var nativeTail []map[string]any
	if transition.NativeTail {
		nativeTail = append(make([]map[string]any, 0), state.Canonical.Messages[transition.TailIndex:]...)
	}
	state.ContextCheckpoint = &checkpoint
	state.TextHistory = history
	state.HistoryIncludesCurrent = true
	state.Canonical.Messages = make([]map[string]any, 0, len(history))
	for _, message := range history {
		entry := map[string]any{"role": message.Role, "content": message.Content}
		if message.AgentContextSource != "" {
			entry[cloudAgentContextSourceKey] = message.AgentContextSource
		}
		state.Canonical.Messages = append(state.Canonical.Messages, entry)
	}
	if nativeTail != nil {
		state.Canonical.Messages = append(state.Canonical.Messages[:2], nativeTail...)
	}
	afterMessages := make([]map[string]any, 0, len(history))
	for _, message := range history {
		afterMessages = append(afterMessages, map[string]any{"role": message.Role, "content": message.Content})
	}
	if nativeTail != nil {
		afterMessages = state.Canonical.Messages
	}
	afterRaw, _ := json.Marshal(afterMessages)
	afterBytes, afterTokens := len(afterRaw), estimateCloudAgentTokens(afterRaw)
	state.SkillReads = nil
	state.ActiveTaskID, state.ActiveTextDraft = "", ""
	resume := transition.Resume
	state.ContextCompaction = nil
	state.ContextCompactionCount += transition.CountIncrement
	current.Status = transition.Status
	state.TokenAnchor = nil
	retainedTurns, droppedTurns := transition.RetainedTurns, transition.DroppedTurns
	state.event(runID, "context_transition", map[string]any{
		"kind": "semantic_compaction", "reason": kernel.FirstNonEmpty(reason, "semantic_compaction"),
		"before": map[string]any{"sourceBytes": beforeBytes, "estimatedTokens": beforeTokens, "historyMessages": beforeMessages, "turns": turnsBefore},
		"after":  map[string]any{"sourceBytes": afterBytes, "estimatedTokens": afterTokens, "historyMessages": len(history), "turns": retainedTurns},
	})
	payload := map[string]any{"mode": mode, "resume": resume, "compactedTurnCount": checkpoint.CompactedTurnCount,
		"historyMessages": len(history), "droppedTurns": droppedTurns}
	if reason != "" {
		payload["reason"] = reason
	}
	state.event(runID, "context_compacted", payload)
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

var cloudAgentTokenKeyName = agentreceiptcontract.TokenKeyName
var cloudAgentIsModelTokenKey = agentreceiptcontract.IsModelTokenKey
var cloudAgentScrubModelValue = agentreceiptcontract.ScrubModelValue[any]

const cloudAgentAdmissionBatchCancel = canvasruntime.CloudAgentAdmissionBatchCancel

var cloudAgentAdmissionError = canvasruntime.CloudAgentAdmissionError

const cloudAgentAdmissionInvalidOutput = canvasruntime.CloudAgentAdmissionInvalidOutput
const cloudAgentAdmissionPermission = canvasruntime.CloudAgentAdmissionPermission
const cloudAgentAdmissionSingleWrite = canvasruntime.CloudAgentAdmissionSingleWrite

var cloudAgentAppendActivatedCategory = canvasruntime.CloudAgentAppendActivatedCategory
var cloudAgentCanvasCommandDestructive = canvasruntime.CloudAgentCanvasCommandDestructive
var cloudAgentCanvasCommandReadOnlyError = canvasruntime.CloudAgentCanvasCommandReadOnlyError
var cloudAgentCanvasSummaryForRepo = canvasruntime.CloudAgentCanvasSummaryForRepo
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
var cloudAgentVisionSummarySchema = canvasruntime.CloudAgentVisionSummarySchema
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
