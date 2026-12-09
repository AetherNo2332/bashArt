package app

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	agentcontext "yingce/backend/internal/agent/context"
	agentreceiptcontract "yingce/backend/internal/agent/receipt"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const cloudAgentContextCompactionOperation = "cloud_agent_context_compaction"
const (
	cloudAgentMaxCompactionsPerRun = 4
	cloudAgentContextKeepPairs     = 2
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
type cloudAgentPressureReading struct {
	ProjectedTokens   int     `json:"projectedTokens"`
	UsableInputTokens int     `json:"usableInputTokens"`
	Ratio             float64 `json:"ratio"`
	TokenSource       string  `json:"tokenSource"`
	CompactAtTokens   int     `json:"compactAtTokens,omitempty"`
	OverheadTokens    int     `json:"overheadTokens,omitempty"`
	BudgetSource      string  `json:"budgetSource,omitempty"`
}

func cloudAgentCompactionReadingFor(budget cloudAgentContextBudget, projectedTokens int, state *cloudAgentRuntime) (cloudAgentPressureReading, bool) {
	projectedTokens, source := cloudAgentProjectedInputTokens(cloudAgentContextPressure{EstimatedInputTokens: projectedTokens}, state)
	reading := cloudAgentPressureReading{
		ProjectedTokens:   projectedTokens,
		UsableInputTokens: budget.InputBudgetTokens,
		CompactAtTokens:   budget.CompactAtTokens,
		OverheadTokens:    budget.OverheadTokens,
		BudgetSource:      budget.Source,
		TokenSource:       source,
	}
	if budget.InputBudgetTokens > 0 {
		reading.Ratio = math.Round(float64(projectedTokens)/float64(budget.InputBudgetTokens)*10000) / 10000
	}
	if budget.Source == "" || budget.Source == "default" {
		return reading, false
	}
	return reading, true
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
	payload := map[string]any{"reason": "threshold", "sourceBytes": sourceBytes, "turnCount": turnCount}
	if !hasReading {
		payload["basis"] = "bytes"
		return payload
	}
	payload["basis"] = "tokens"
	payload["projectedTokens"] = reading.ProjectedTokens
	payload["usableInputTokens"] = reading.UsableInputTokens
	payload["compactAtTokens"] = reading.CompactAtTokens
	payload["pressureRatio"] = math.Round(reading.Ratio*10000) / 10000
	payload["budgetSource"] = reading.BudgetSource
	payload["thresholdRatio"] = cloudAgentCompactionRatio
	payload["tokenSource"] = reading.TokenSource
	if reading.OverheadTokens > 0 {
		payload["overheadTokens"] = reading.OverheadTokens
	}
	return payload
}
func (s *Service) cloudAgentRequestCompaction(run *model.CloudAgentExecution, state *cloudAgentRuntime, budget cloudAgentContextBudget, projectedTokens int) (bool, error) {
	if run == nil || state == nil || state.ContextCompaction != nil {
		return false, nil
	}
	if state.ActiveTaskID != "" {
		return false, nil
	}
	if state.ContextCompactionCount >= cloudAgentMaxCompactionsPerRun {
		return false, nil
	}
	reading, hasReading := cloudAgentCompactionReadingFor(budget, projectedTokens, state)
	sourceBytes, turnCount := cloudAgentCompactionSourceFacts(state)
	needed := false
	if hasReading {
		needed = reading.ProjectedTokens >= reading.CompactAtTokens
	} else {
		needed = cloudAgentContextShouldCompact(len(state.Canonical.Messages), sourceBytes)
	}
	if !needed {
		return false, nil
	}
	state.ContextCompaction = &cloudAgentContextCompaction{
		Status: "requested", SourceBytes: sourceBytes, TurnCount: turnCount, Resume: true,
		ProjectedTokens: reading.ProjectedTokens, UsableInputTokens: reading.UsableInputTokens,
		Ratio: reading.Ratio, TokenSource: reading.TokenSource,
	}
	state.event(run.ID, "context_compaction_requested", cloudAgentCompactionEventPayload(reading, hasReading, sourceBytes, turnCount))
	return true, s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return cloudAgentSave(current, state)
	})
}
func cloudAgentConversationTurnCount(messages []map[string]any) int {
	count := 0
	for _, message := range messages {
		if stringField(message, "role") != "user" || isTransientAgentContextSource(stringField(message, cloudAgentContextSourceKey)) {
			continue
		}
		content := stringField(message, "content")
		if stringField(message, cloudAgentContextSourceKey) == "checkpoint" {
			if checkpoint, err := agentcontext.ParseFrame(content); err == nil {
				if checkpoint.CompactedTurnCount > count {
					count = checkpoint.CompactedTurnCount
				}
				continue
			}
		}
		count++
	}
	return count
}
func cloudAgentContextFacts(events []CloudAgentEvent) []map[string]any {
	start := max(0, len(events)-200)
	facts := make([]map[string]any, 0, len(events)-start)
	for _, event := range events[start:] {
		switch event.Type {
		case "tool_completed", "tool_failed", "generation_task_created", "approval_decided", "run_failed", "canvas_updated":
		default:
			continue
		}
		if stringValue(event.Payload["toolName"]) == "skills_load" {
			continue
		}
		fact := map[string]any{"event": event.Type, "seq": event.Seq}
		for _, key := range []string{"toolName", "callId", "nodeId", "nodeIds", "referenceNodeIds", "taskId", "title", "summary", "status", "decision", "phase", "taskSubmitted", "reason", "operation"} {
			if value, ok := event.Payload[key]; ok {
				fact[key] = value
			}
		}
		if result, ok := event.Payload["result"].(map[string]any); ok {
			for _, key := range []string{"nodeId", "nodeIds", "referenceNodeIds", "taskId", "title", "summary", "status", "phase", "taskSubmitted"} {
				if value, exists := result[key]; exists {
					fact[key] = value
				}
			}
		}
		if event.Type == "canvas_updated" {
			ids := make([]string, 0, 3)
			for _, action := range creationMaps(event.Payload["actions"]) {
				if id := stringValue(action["nodeId"]); id != "" && !cloudAgentContainsString(ids, id) {
					ids = append(ids, id)
					if len(ids) == 3 {
						break
					}
				}
			}
			if len(ids) > 0 {
				fact["nodeIds"] = ids
			}
			if event.Payload["requiresRefresh"] == true {
				fact["requiresRefresh"] = true
			}
		}
		facts = append(facts, fact)
	}
	return facts
}
func cloudAgentJSON(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return "null"
	}
	return string(raw)
}
func cloudAgentFallbackCheckpoint(state *cloudAgentRuntime) agentcontext.Checkpoint {
	checkpoint := agentcontext.Checkpoint{Version: agentcontext.Version}
	if state.ContextCompaction != nil {
		checkpoint.CompactedTurnCount = state.ContextCompaction.TurnCount
	}
	var history []string
	for _, message := range state.Canonical.Messages {
		role := stringField(message, "role")
		content := strings.TrimSpace(stringField(message, "content"))
		if isTransientAgentContextSource(stringField(message, cloudAgentContextSourceKey)) {
			continue
		}
		if stringField(message, cloudAgentContextSourceKey) == "checkpoint" {
			if previous, err := agentcontext.ParseFrame(content); err == nil {
				checkpoint = previous
				continue
			}
		}
		if (role == "user" || role == "assistant") && content != "" {
			history = append(history, role+": "+kernel.TruncateRunes(content, 1800))
		}
	}
	if len(history) > 8 {
		history = history[len(history)-8:]
	}
	currentHistory := strings.Join(history, "\n")
	checkpoint.HistorySummary = kernel.TruncateRunes(strings.TrimSpace(checkpoint.HistorySummary+"\n"+currentHistory), 10000)
	checkpoint.ScriptDesign = kernel.TruncateRunes(strings.TrimSpace(checkpoint.ScriptDesign+"\n"+state.CreativeAnchor.UserPrompt+"\n"+currentHistory), 10000)
	checkpoint.CurrentWork = kernel.TruncateRunes(state.Request.Prompt, 3000)
	checkpoint.NextStep = "继续当前工作；执行前重新读取画布和任务状态，并优先处理未完成任务。"
	checkpoint.Constraints = append(checkpoint.Constraints, fmt.Sprintf("权限模式：%s；本轮预算上限：%.4f credits", state.Request.PermissionMode, state.Request.Budget.MaxCredits))
	keys := make([]string, 0, len(state.Decisions))
	for key := range state.Decisions {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		checkpoint.Decisions = append(checkpoint.Decisions, key+": "+kernel.TruncateRunes(state.Decisions[key], 1200))
	}
	for _, fact := range cloudAgentContextFacts(state.Events) {
		encoded := kernel.TruncateRunes(cloudAgentJSON(fact), 1200)
		checkpoint.OperationHistory = append(checkpoint.OperationHistory, encoded)
		if fact["event"] == "generation_task_created" || stringValue(fact["status"]) == "running" {
			checkpoint.PendingTasks = append(checkpoint.PendingTasks, encoded)
		}
	}
	if len(checkpoint.OperationHistory) > 24 {
		checkpoint.OperationHistory = checkpoint.OperationHistory[len(checkpoint.OperationHistory)-24:]
	}
	if len(checkpoint.PendingTasks) > 12 {
		checkpoint.PendingTasks = checkpoint.PendingTasks[len(checkpoint.PendingTasks)-12:]
	}
	return checkpoint
}
func cloudAgentBoundCheckpoint(checkpoint agentcontext.Checkpoint) agentcontext.Checkpoint {
	checkpoint.HistorySummary = kernel.TruncateRunes(checkpoint.HistorySummary, 3000)
	checkpoint.ScriptDesign = kernel.TruncateRunes(checkpoint.ScriptDesign, 4000)
	checkpoint.CurrentWork = kernel.TruncateRunes(checkpoint.CurrentWork, 800)
	checkpoint.NextStep = kernel.TruncateRunes(checkpoint.NextStep, 500)
	bound := func(values []string, maxItems, maxRunes int) []string {
		if len(values) > maxItems {
			values = values[len(values)-maxItems:]
		}
		result := make([]string, 0, len(values))
		for _, value := range values {
			result = append(result, kernel.TruncateRunes(value, maxRunes))
		}
		return result
	}
	checkpoint.OperationHistory = bound(checkpoint.OperationHistory, 10, 150)
	checkpoint.PendingTasks = bound(checkpoint.PendingTasks, 6, 150)
	checkpoint.Decisions = bound(checkpoint.Decisions, 8, 150)
	checkpoint.Constraints = bound(checkpoint.Constraints, 8, 150)
	checkpoint.UserPreferences = bound(checkpoint.UserPreferences, 6, 300)
	return checkpoint
}
func (s *Service) completeCloudAgentContextFallback(run *model.CloudAgentExecution, state *cloudAgentRuntime, reason string) error {
	checkpoint := cloudAgentFallbackCheckpoint(state)
	if state.ContextCompaction != nil {
		checkpoint.CompactedTurnCount = state.ContextCompaction.TurnCount
	}
	return s.persistCloudAgentContextCheckpoint(run, state, checkpoint, "fallback", reason)
}
func (s *Service) persistCloudAgentContextCheckpoint(run *model.CloudAgentExecution, state *cloudAgentRuntime, checkpoint agentcontext.Checkpoint, mode, reason string) error {
	return s.writeCloudAgentContextCheckpoint(run, state, checkpoint, mode, reason, false)
}
func (s *Service) finalizeCloudAgentInterruptedCompaction(run *model.CloudAgentExecution, state *cloudAgentRuntime, reason string) error {
	if run == nil || state == nil || state.ContextCompaction == nil {
		return nil
	}
	checkpoint := cloudAgentFallbackCheckpoint(state)
	checkpoint.CompactedTurnCount = state.ContextCompaction.TurnCount
	return s.writeCloudAgentContextCheckpoint(run, state, checkpoint, "fallback", reason, true)
}
func (s *Service) writeCloudAgentContextCheckpoint(run *model.CloudAgentExecution, state *cloudAgentRuntime, checkpoint agentcontext.Checkpoint, mode, reason string, keepTerminal bool) error {
	checkpoint = cloudAgentBoundCheckpoint(checkpoint)
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return applyCloudAgentContextCheckpoint(run.ID, current, state, checkpoint, mode, reason, keepTerminal)
	})
}
func applyCloudAgentContextCheckpoint(runID string, current *model.CloudAgentExecution, state *cloudAgentRuntime, checkpoint agentcontext.Checkpoint, mode, reason string, keepTerminal bool) error {
	nativeSummary := checkpoint.HistorySummary
	checkpoint = cloudAgentBoundCheckpoint(checkpoint)
	if mode == "pi-native" {
		checkpoint.HistorySummary = nativeSummary
	}
	turnsBefore := cloudAgentConversationTurnCount(state.Canonical.Messages)
	beforeMessages := len(state.Canonical.Messages)
	beforeRaw, _ := json.Marshal(state.Canonical.Messages)
	beforeBytes, beforeTokens := len(beforeRaw), estimateCloudAgentTokens(beforeRaw)
	recent := cloudAgentCompleteTurnTail(state.Canonical.Messages, cloudAgentContextKeepPairs)
	var nativeTail []map[string]any
	if compaction := state.ContextCompaction; compaction != nil && compaction.PiOperationID != "" &&
		compaction.PiFirstKeptIndex >= 0 && compaction.PiFirstKeptIndex <= len(state.Canonical.Messages) {
		nativeTail = append(make([]map[string]any, 0), state.Canonical.Messages[compaction.PiFirstKeptIndex:]...)
		recent = nil
		for _, message := range nativeTail {
			recent = append(recent, providerTextMessage{Role: stringField(message, "role"), Content: stringField(message, "content")})
		}
	}
	history, err := cloudAgentCheckpointHistory(checkpoint, recent)
	if err != nil {
		return fmt.Errorf("%w: %v", errCloudAgentCheckpoint, err)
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
	resume := state.ContextCompaction != nil && state.ContextCompaction.Resume
	state.ContextCompaction = nil
	if resume {
		state.ContextCompactionCount++
		if current.Status != "cancelled" && current.Status != "failed" {
			current.Status = "running"
		}
	} else if !keepTerminal {
		current.Status = "completed"
	}
	state.TokenAnchor = nil
	retainedTurns := cloudAgentRetainedTurnCount(recent)
	droppedTurns := max(0, turnsBefore-retainedTurns)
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
