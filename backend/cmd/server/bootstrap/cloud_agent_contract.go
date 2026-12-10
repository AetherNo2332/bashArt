package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"strconv"
	"yingce/backend/internal/agent/checkpointpatch"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/agent/conversation"
	"yingce/backend/internal/agent/pi"
	agentreceiptcontract "yingce/backend/internal/agent/receipt"
	"yingce/backend/internal/agent/runlife"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionconversation"
	"yingce/backend/internal/agent/sessionevent"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const (
	cloudAgentContractVersionFirstStep = 2
	cloudAgentPhaseAwaitingFirstStep   = "awaiting_first_step"
	cloudAgentHoldingOperation         = agentruntime.HoldingOperation
	cloudAgentContractSnapshotVersion  = 1
	cloudAgentStepOperation            = agentruntime.StepOperation
	cloudAgentMaxOutputBytes           = agentcontext.MaxOutputBytes
	cloudAgentRuntimeContextMarker     = agentcontext.RuntimeContextMarker
	cloudAgentContextSourceKey         = agentcontext.ContextSourceKey
)

type cloudAgentTokenAnchor = agentruntime.TokenAnchor

func cloudAgentAnchorSelection(request CloudAgentRequest) agentruntime.ModelSelection {
	return agentruntime.SelectionFor(request)
}
func cloudAgentInheritedTokenAnchor(parent *cloudAgentRuntime, request CloudAgentRequest) *cloudAgentTokenAnchor {
	if parent == nil {
		return nil
	}
	return agentruntime.InheritTokenAnchor(parent.TokenAnchor, cloudAgentAnchorSelection(parent.Request), cloudAgentAnchorSelection(request))
}
func cloudAgentRequestSignature(state *cloudAgentRuntime, canonical canonicalAgentRequest, channelID, model string) string {
	if state == nil {
		return ""
	}
	tools, _ := json.Marshal(canonical.Tools)
	return agentruntime.RequestSignature(cloudAgentAnchorSelection(state.Request), channelID, model, canonical.SystemPrompt, tools)
}
func cloudAgentStepSignature(state *cloudAgentRuntime) string {
	if state == nil {
		return ""
	}
	return cloudAgentRequestSignature(state, state.Canonical, "", "")
}
func cloudAgentExpireTokenAnchor(runID string, state *cloudAgentRuntime) {
	if state == nil {
		return
	}
	result := agentruntime.PlanAnchorExpiry(state.TokenAnchor, agentruntime.AnchorExpiryRequest{Selection: cloudAgentAnchorSelection(state.Request), LastModel: state.LastStepModel, LastChannelID: state.LastStepChannelID})
	state.TokenAnchor = result.Decision.Anchor
	cloudAgentApplyUsageEvents(runID, state, result)
}
func cloudAgentExpireTokenAnchorForSelection(runID string, state *cloudAgentRuntime) {
	if state == nil {
		return
	}
	result := agentruntime.PlanAnchorExpiry(state.TokenAnchor, agentruntime.AnchorExpiryRequest{Selection: cloudAgentAnchorSelection(state.Request)})
	state.TokenAnchor = result.Decision.Anchor
	cloudAgentApplyUsageEvents(runID, state, result)
}
func cloudAgentExpireTokenAnchorForRequest(runID string, state *cloudAgentRuntime, _ int, _ string, model, channelID string) {
	if state == nil {
		return
	}
	transition, changed := agentruntime.ExpireTokenAnchor(state.TokenAnchor, model, channelID)
	if changed {
		state.event(runID, "context_transition", map[string]any{"kind": transition.Kind, "reason": transition.Reason, "text": transition.Text})
	}
}
func cloudAgentPendingGenerationIndexID(state *cloudAgentRuntime) string {
	if len(state.PendingGenerations) == 0 {
		return ""
	}
	return state.PendingGenerations[0].TaskID
}

type cloudAgentHarnessPart = agentcontext.HarnessPart
type cloudAgentHarnessSnapshot = agentruntime.HarnessSnapshot
type cloudAgentContractSnapshot = agentruntime.ContractSnapshot

var cloudAgentTextDigest = agentruntime.TextDigest

type PiAgentToolSpec = pi.ToolSpec
type PiPendingContextCompaction = pi.PendingContextCompaction
type PiPendingInterjection = pi.PendingInterjection
type PiAgentSessionEntry = pi.SessionEntry
type PiAgentModelLimits = cloudAgentContextBudget
type PiRunContextMessage = pi.RunContextMessage
type PiAgentSnapshot = pi.Snapshot

// Pi compaction wire contract. The worker submits only boundary metadata and
// the server rebuilds message bodies from the Pi session tree.
const cloudAgentPiCompactionProtocol = "canvas-pi-compaction/v1"

type PiContextCompactionStart = pi.CompactionStart
type PiContextCompactionView = pi.CompactionView
type PiContextCompactionCommit = pi.CompactionCommitRequest

type piCompactionEntry = pi.CompactionCommitEntry
type piCompactionDetails = pi.CompactionDetails

type cloudAgentPiCompactionStore interface {
	CloudAgentPiSession(userID, conversationID string) (*model.CloudAgentPiSession, []model.CloudAgentPiEntry, error)
	AppendCloudAgentPiSessionEntries(userID, conversationID, runID string, expectedRevision int64, activeLeafID string, entries []model.CloudAgentPiEntry) (int64, error)
}

func piCompactionSession(session *model.CloudAgentPiSession) pi.CompactionSession {
	return pi.CompactionSession{ID: session.ID, ActiveRunID: session.ActiveRunID, ActiveLeafID: session.ActiveLeafID, Revision: session.Revision}
}
func piCompactionBoundary(c *cloudAgentContextCompaction) *pi.CompactionBoundary {
	if c == nil {
		return nil
	}
	return &pi.CompactionBoundary{OperationID: c.PiOperationID, SourceLeafID: c.PiSourceLeafID, FirstKeptEntryID: c.PiFirstKeptEntryID, SourceDigest: c.PiSourceDigest, SessionRevision: c.PiSessionRevision, TokensBefore: c.PiTokensBefore}
}
func cloudAgentPiCompactionOperationID(sessionID, runID string, input PiContextCompactionStart, sourceDigest string) string {
	return pi.CompactionOperationID(sessionID, runID, input, sourceDigest)
}
func cloudAgentPiCompactionEntryForOperation(entries []model.CloudAgentPiEntry, operationID string) (piCompactionEntry, bool) {
	raw := make([]json.RawMessage, 0, len(entries))
	for _, entry := range entries {
		raw = append(raw, json.RawMessage(entry.EntryJSON))
	}
	return pi.FindCompactionEntry(raw, operationID)
}

// piCompactionCommit carries one compaction commit into its checkpoint
// transaction; updatedRevision receives the appended session revision.
type piCompactionCommit struct {
	userID, runID, operationID string
	input                      PiContextCompactionCommit
	entry                      piCompactionEntry
	details                    piCompactionDetails
	updatedRevision            *int64
}

type AgentContextScope = agentcontext.ContextScope
type AgentContextPolicy = agentcontext.ContextPolicy
type AgentContextSnapshot = agentcontext.ContextSnapshot

type agentUserInstructionSnapshot = agentcontext.UserInstructionSnapshot
type agentUserInstructionsPayload = agentcontext.UserInstructionsPayload

const agentUserInstructionsPrefix = agentcontext.UserInstructionsPrefix

var renderAgentUserInstructions = agentcontext.RenderUserInstructions
var agentRequireIsolatedContext = agentcontext.RequireIsolated

const (
	cloudAgentConversationMessageMaxRunes = conversation.MessageMaxRunes
	cloudAgentConversationSummaryRunes    = conversation.SummaryRunes
	cloudAgentConversationNameMaxRunes    = conversation.NameMaxRunes
	cloudAgentConversationDirectoryLimit  = sessionconversation.DirectoryLimit
	cloudAgentConversationEventLimit      = sessionconversation.EventLimit
)

type cloudAgentConversationCreation = sessionconversation.Creation
type cloudAgentConversationFacts = sessionconversation.Facts

func cloudAgentAwaitingFirstStep(state *cloudAgentRuntime) bool {
	return agentruntime.AwaitingFirstStep(cloudAgentFirstStepView(state))
}
func cloudAgentFirstStepView(state *cloudAgentRuntime) agentruntime.FirstStepView {
	return agentruntime.FirstStepView{ContractVersion: state.ContractVersion, Phase: state.Phase, ActiveTaskID: state.ActiveTaskID, MediaTaskID: state.MediaTaskID, NoToolTaskID: state.PiNoToolTaskID, Step: state.Step, CallIndex: state.CallIndex, CallCount: len(state.Calls), SystemPrompt: state.Canonical.SystemPrompt, PlaceholderTaskID: state.PlaceholderTaskID, Snapshot: state.Snapshot}
}
func cloudAgentFirstStepWaitError(state *cloudAgentRuntime) error {
	return agentruntime.FirstStepWaitError(cloudAgentFirstStepView(state))
}
func cloudAgentContractSnapshotFor(systemPrompt string, tools []map[string]any) *cloudAgentContractSnapshot {
	return agentruntime.NewContractSnapshot(systemPrompt, strconv.Itoa(cloudAgentToolDisclosureVersion), cloudAgentToolNames(tools), cloudAgentToolSchemaValues(tools))
}
func cloudAgentFrozenHarness(snapshot *cloudAgentContractSnapshot) *cloudAgentHarnessSnapshot {
	if snapshot == nil {
		return nil
	}
	return snapshot.Harness
}
func cloudAgentVerifyFrozenContract(state *cloudAgentRuntime) error {
	return agentruntime.VerifyFrozenContract(cloudAgentFirstStepView(state))
}
func cloudAgentToolsDigest(tools []map[string]any) string {
	return agentruntime.ToolsDigest(cloudAgentToolSchemaValues(tools))
}
func cloudAgentToolSchemaValues(tools []map[string]any) []agentruntime.ToolSchema {
	values := make([]agentruntime.ToolSchema, 0, len(tools))
	for _, tool := range tools {
		function, _ := tool["function"].(map[string]any)
		if function == nil {
			function = tool
		}
		name, _ := function["name"].(string)
		parameters, err := json.Marshal(function["parameters"])
		values = append(values, agentruntime.ToolSchema{Name: name, Parameters: parameters, Invalid: err != nil})
	}
	return values
}

var cloudAgentHarnessMatchesSnapshot = agentruntime.HarnessMatchesSnapshot

func (s *Host) cloudAgentHoldingTask(userID, runID, placeholderTaskID string) (*model.Task, error) {
	return cloudAgentHoldingTaskFrom(s.repo, userID, runID, placeholderTaskID)
}
func cloudAgentHoldingTaskFrom(repo *repository.Repository, userID, runID, placeholderTaskID string) (*model.Task, error) {
	var task *model.Task
	err := agentruntime.RequireHoldingTask(runID, placeholderTaskID, agentruntime.HoldingTaskPorts{
		Read: func(id string) (agentruntime.HoldingTaskIdentity, error) {
			if repo == nil {
				return agentruntime.HoldingTaskIdentity{}, agentruntime.ErrHoldingPort
			}
			var err error
			task, err = repo.TaskForUser(userID, id)
			if err != nil {
				return agentruntime.HoldingTaskIdentity{}, err
			}
			if task == nil {
				return agentruntime.HoldingTaskIdentity{}, agentruntime.ErrHoldingMissing
			}
			return agentruntime.HoldingTaskIdentity{ID: task.ID, Operation: task.Operation}, nil
		},
		Missing: func(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) },
	})
	if err != nil {
		return nil, err
	}
	return task, nil
}
func cloudAgentFirstStepAdmissionMessage(cause error) string {
	return agentruntime.FirstStepAdmissionMessage(cause, agentruntime.AdmissionCauses{ActiveTaskLimit: repository.ErrActiveTaskLimit, InsufficientCredits: repository.ErrInsufficientCredits, LogicalModelUnavailable: repository.ErrLogicalModelUnavailable}, cloudAgentSafeToolError)
}
func (s *Host) failCloudAgentFirstStepAdmission(run *model.CloudAgentExecution, state *cloudAgentRuntime, cause error) error {
	plan := runlife.PlanFailure(runlife.FirstStepAdmissionFailure, cloudAgentFirstStepAdmissionMessage(cause))
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		return runlife.CommitFailure(plan, runlife.FailurePorts{
			RefundHolding: func() error {
				placeholder, err := cloudAgentHoldingTaskFrom(repo, run.UserID, run.ID, state.PlaceholderTaskID)
				if err != nil {
					return err
				}
				return repo.RefundCloudAgentHoldingOrder(placeholder, "Agent 首步准入失败，占位预留退还")
			},
			Apply: func(plan runlife.FailurePlan) error { return cloudAgentApplyFailure(current, state, run.ID, plan) },
			Save:  func() error { return cloudAgentSave(current, state) },
		})
	})
}
func cloudAgentRefundHoldingReservation(repo *repository.Repository, run *model.CloudAgentExecution, note string) error {
	placeholder, err := repo.HoldingTaskForRun(run.UserID, run.ID, cloudAgentHoldingOperation)
	if err != nil {
		return err
	}
	if placeholder == nil {
		return nil
	}
	return repo.RefundCloudAgentHoldingOrder(placeholder, note)
}

var cloudAgentHarnessBodyDigest = agentruntime.HarnessBodyDigest

func cloudAgentFreezeFirstStepContract(state *cloudAgentRuntime, harnessHash string, parts *cloudAgentHarnessSnapshot, assembledPrompt string) error {
	hash, err := agentruntime.FreezeFirstStepContract(cloudAgentFirstStepView(state), harnessHash, parts, cloudAgentAssembledPromptIdentity(state, assembledPrompt))
	if err == nil && hash != "" {
		state.PromptContract = hash
	}
	return err
}
func cloudAgentVerifyAssembledPrompt(state *cloudAgentRuntime, assembledPrompt string) error {
	return agentruntime.VerifyAssembledPrompt(state.Snapshot, cloudAgentAssembledPromptIdentity(state, assembledPrompt))
}
func cloudAgentToolSchemaDrift(canonical, request []map[string]any) error {
	return agentruntime.ToolSchemaDrift(cloudAgentToolSchemaValues(canonical), cloudAgentToolSchemaValues(request))
}
func cloudAgentToolSchemaIdentity(tool map[string]any) (string, string) {
	return agentruntime.ToolSchemaIdentity(cloudAgentToolSchemaValues([]map[string]any{tool})[0])
}
func cloudAgentApplyCheckpointChanges(state *cloudAgentRuntime, changes []checkpointpatch.Change) error {
	if state == nil {
		return errors.New("Agent checkpoint state unavailable")
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	updated, err := checkpointpatch.Apply(raw, changes)
	if err != nil {
		return err
	}
	next, err := cloudAgentCheckpointStateWithPatch(state, updated, changes)
	if err != nil {
		return err
	}
	*state = next
	return nil
}

const cloudAgentRunEventDeltaLimit = 500

func (s *Host) cloudAgentRunEventsForView(userID string, run *model.CloudAgentExecution, state *cloudAgentRuntime, sinceSeq, limit int, fromStart ...bool) []cloudAgentEvent {
	if s == nil || s.AgentSessionEvents == nil {
		return nil
	}
	events, err := sessionevent.Page(s.AgentSessionEvents, userID, run.ID, state.Events, state.EventSeqBase, sinceSeq, limit, cloudAgentRunEventPageLimit, len(fromStart) > 0 && fromStart[0], cloudAgentEventFromRecord, func(event cloudAgentEvent) int { return event.Seq })
	if err != nil {
		return nil
	}
	return events
}
func cloudAgentEventFromRecord(row model.CloudAgentEventRecord) cloudAgentEvent {
	return cloudAgentEventFromSession(sessionevent.FromRecord(row))
}
func (s *Host) cloudAgentRunEventCount(userID string, run *model.CloudAgentExecution, state *cloudAgentRuntime) int {
	if s == nil || s.AgentSessionEvents == nil {
		return max(state.EventSeqBase+len(state.Events), run.EventCount)
	}
	total, err := s.AgentSessionEvents.Count(userID, run.ID, state.EventSeqBase, len(state.Events), run.EventCount)
	if err != nil {
		return max(state.EventSeqBase+len(state.Events), run.EventCount)
	}
	return total
}
func cloudAgentRestoreTranscript(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	canonical, history, err := cloudAgentRestoreMessages(run, state)
	if err != nil {
		return err
	}
	if err := agentcontext.ValidateMessageCount(len(run.Transcript), run.MessageCount); err != nil {
		return err
	}
	if c := state.ContextCompaction; c != nil && c.PiNative != nil && len(c.PiNative.Preparation) == 0 {
		return errors.New("Pi compaction preparation is missing")
	}
	events, eventSeqBase, err := cloudAgentRestoreJournal(run)
	if err != nil {
		return err
	}
	state.EventSeqBase = eventSeqBase
	state.Canonical.Messages, state.TextHistory = canonical, history
	state.Events = events
	return nil
}
func cloudAgentRestoreMessages(run *model.CloudAgentExecution, state *cloudAgentRuntime) ([]map[string]any, []providerTextMessage, error) {
	records := make([]agentcontext.TranscriptRecord, 0, len(run.Transcript))
	for _, row := range run.Transcript {
		records = append(records, agentcontext.TranscriptRecord{Kind: row.Kind, Sequence: row.Sequence, MessageJSON: row.MessageJSON})
	}
	var preparation *agentcontext.FrozenPreparation
	if c := state.ContextCompaction; c != nil && c.PiNative != nil {
		preparation = &agentcontext.FrozenPreparation{Preparation: c.PiNative.Preparation, PreparationDigest: c.PiNative.PreparationDigest}
	}
	restored, err := agentcontext.RestoreMessages(records, preparation)
	if preparation != nil {
		state.ContextCompaction.PiNative.Preparation = preparation.Preparation
	}
	if err != nil {
		return nil, nil, err
	}
	canonical := make([]map[string]any, 0, len(restored.Canonical))
	for _, raw := range restored.Canonical {
		var message map[string]any
		if err := json.Unmarshal(raw, &message); err != nil {
			return nil, nil, fmt.Errorf("decode Agent message: %w", err)
		}
		canonical = append(canonical, message)
	}
	return canonical, restored.History, nil
}
func cloudAgentRestoreJournal(run *model.CloudAgentExecution) ([]cloudAgentEvent, int, error) {
	events, base, err := sessionevent.RestoreJournal(run)
	if err != nil {
		return nil, 0, err
	}
	return cloudAgentEventsFromSession(events), base, nil
}
func cloudAgentSave(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	if run == nil || state == nil {
		return errors.New("Agent runtime state is missing")
	}
	if err := cloudAgentValidateSaveState(run, state); err != nil {
		return err
	}
	checkpoint := *state
	checkpoint.Canonical.Messages = nil
	checkpoint.TextHistory = nil
	checkpoint.Events = nil
	raw, err := json.Marshal(checkpoint)
	if err != nil {
		return fmt.Errorf("%w: %v", errCloudAgentCheckpoint, err)
	}
	events, err := sessionEventValues(state.Events)
	if err != nil {
		return fmt.Errorf("%w: encode Agent event: %v", errCloudAgentCheckpoint, err)
	}
	canonical, history, err := cloudAgentTranscriptValues(state)
	if err != nil {
		return err
	}
	encoded, err := sessionevent.Encode(run, sessionevent.SaveInput{Checkpoint: raw, EventBase: state.EventSeqBase, Events: events, Canonical: canonical, History: history, Preparation: cloudAgentTranscriptPreparation(state)})
	if err != nil {
		return err
	}
	cloudAgentApplySaveIndexes(run, state)
	run.Journal, run.Transcript = encoded.Journal, encoded.Transcript
	run.CheckpointVersion, run.EventCount, run.MessageCount = cloudAgentCheckpointVersion, encoded.EventCount, len(encoded.Transcript)
	run.StateJSON = encoded.StateJSON
	return nil
}
func cloudAgentValidateSaveState(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	if run.ID == "" {
		return nil
	}
	if err := validateCloudAgentRuntime(run, state); err != nil {
		return fmt.Errorf("%w: %v", errCloudAgentCheckpoint, err)
	}
	window := make([]agentcontext.JournalEvent, 0, len(state.Events))
	for _, event := range state.Events {
		window = append(window, agentcontext.JournalEvent{
			RowSequence: event.Seq,
			Sequence:    event.Seq,
			RunID:       event.RunID,
			EventID:     event.EventID,
		})
	}
	if err := agentcontext.ValidateJournalSequence(run.ID, state.EventSeqBase, window); err != nil {
		return fmt.Errorf("%w: %v", errCloudAgentCheckpoint, err)
	}
	return nil
}
func cloudAgentApplySaveIndexes(run *model.CloudAgentExecution, state *cloudAgentRuntime) {
	run.CanvasID, run.ActiveTaskID = state.Request.CanvasID, state.ActiveTaskID
	run.MediaTaskID = cloudAgentPendingGenerationIndexID(state)
	run.ParentID = state.ParentID
	if run.Status == "waiting_approval" && state.Approval != nil {
		run.RuntimePhase = "waiting_approval"
		run.WaitKind = "approval"
		run.WaitID = state.Approval.ID
		run.WaitReason = "等待用户审批"
	}
	if run.Title == "" {
		run.Title = kernel.TruncateRunes(state.Request.Prompt, 80)
	}
}
func cloudAgentEncodeJournal(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	events, err := sessionEventValues(state.Events)
	if err != nil {
		return fmt.Errorf("%w: encode Agent event: %v", errCloudAgentCheckpoint, err)
	}
	run.Journal, err = sessionevent.EncodeJournal(run, events, state.EventSeqBase)
	return err
}
func cloudAgentEncodeTranscript(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	canonical, history, err := cloudAgentTranscriptValues(state)
	if err != nil {
		return err
	}
	run.Transcript, err = sessionevent.EncodeTranscript(run, canonical, history, cloudAgentTranscriptPreparation(state))
	return err
}
func sessionEventValues(events []cloudAgentEvent) ([]sessionevent.Event[json.RawMessage], error) {
	values := make([]sessionevent.Event[json.RawMessage], 0, len(events))
	for _, event := range events {
		raw, err := json.Marshal(event.Payload)
		if err != nil {
			return nil, err
		}
		values = append(values, sessionevent.Event[json.RawMessage]{EventID: event.EventID, RunID: event.RunID, Seq: event.Seq, Type: event.Type, Payload: raw, CreatedAt: event.CreatedAt})
	}
	return values, nil
}
func cloudAgentEventFromSession(event sessionevent.Event[json.RawMessage]) cloudAgentEvent {
	var payload map[string]any
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return cloudAgentEvent{EventID: event.EventID, RunID: event.RunID, Seq: event.Seq, Type: "unreadable_event", Payload: map[string]any{"text": "该事件记录无法解析，请以服务端画布与任务状态为准"}, CreatedAt: event.CreatedAt}
	}
	return cloudAgentEvent{EventID: event.EventID, RunID: event.RunID, Seq: event.Seq, Type: event.Type, Payload: payload, CreatedAt: event.CreatedAt}
}
func cloudAgentEventsFromSession(events []sessionevent.Event[json.RawMessage]) []cloudAgentEvent {
	if events == nil {
		return nil
	}
	values := make([]cloudAgentEvent, 0, len(events))
	for _, event := range events {
		values = append(values, cloudAgentEventFromSession(event))
	}
	return values
}
func cloudAgentTranscriptPreparation(state *cloudAgentRuntime) *agentcontext.FrozenPreparation {
	if c := state.ContextCompaction; c != nil && c.PiNative != nil {
		return &agentcontext.FrozenPreparation{Preparation: c.PiNative.Preparation, PreparationDigest: c.PiNative.PreparationDigest}
	}
	return nil
}
func cloudAgentTranscriptValues(state *cloudAgentRuntime) ([]json.RawMessage, []json.RawMessage, error) {
	canonical := make([]json.RawMessage, 0, len(state.Canonical.Messages))
	history := make([]json.RawMessage, 0, len(state.TextHistory))
	for _, message := range state.Canonical.Messages {
		raw, err := json.Marshal(message)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: encode Agent message: %v", errCloudAgentCheckpoint, err)
		}
		canonical = append(canonical, raw)
	}
	for _, message := range state.TextHistory {
		raw, err := json.Marshal(message)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: encode Agent history: %v", errCloudAgentCheckpoint, err)
		}
		history = append(history, raw)
	}
	return canonical, history, nil
}

type cloudAgentContextPressure = agentcontext.Pressure

func cloudAgentProjectedInputTokens(pressure cloudAgentContextPressure, state *cloudAgentRuntime) (int, string) {
	var anchor *agentruntime.TokenAnchor
	if state != nil {
		anchor = state.TokenAnchor
	}
	return agentruntime.ProjectedInputTokens(pressure.EstimatedInputTokens, anchor)
}

func cloudAgentMetricInput(state *cloudAgentRuntime, actual ...canonicalAgentRequest) *agentcontext.MetricInput {
	if state == nil {
		return nil
	}
	canonical := state.Canonical
	if len(actual) > 0 {
		canonical = actual[0]
	}
	facts := &agentcontext.MetricInput{CompactionMessages: contextMetricJSON(state.Canonical.Messages), Messages: contextMetricJSON(canonical.Messages), Tools: contextMetricJSON(canonical.Tools), Envelope: contextMetricJSON(canonical), SystemPrompt: canonical.SystemPrompt, Anchor: state.TokenAnchor, Step: state.Step, OutputTokens: state.StepLimits.OutputTokens, Timeout: state.StepLimits.Timeout, SystemSegments: state.Policy.SystemSegments}
	for _, section := range state.SystemPromptSections {
		facts.Sections = append(facts.Sections, agentcontext.MetricSection{ID: section.ID, Label: section.Label, Text: section.Text})
	}
	if len(actual) == 0 && len(state.LastStepBreakdown) > 0 {
		facts.FrozenBreakdown = contextMetricJSON(state.LastStepBreakdown)
	}
	return facts
}

var estimateCloudAgentTokens = agentcontext.EstimateTokens

func (s *Host) cloudAgentContextPressure(canonical canonicalAgentRequest, prompt string, request CloudAgentRequest) cloudAgentContextPressure {
	if s == nil || s.repo == nil {
		return agentcontext.RequestPressure(nil, cloudAgentBudgetSelection(request), contextMetricJSON(canonical), prompt)
	}
	return agentcontext.RequestPressure(s.newCloudAgentBudgetHost(), cloudAgentBudgetSelection(request), contextMetricJSON(canonical), prompt)
}

func canonicalAgentRequestFromInput(input map[string]any) (canonicalAgentRequest, bool) {
	requests, ok := input["agentRequests"].(map[string]any)
	if !ok {
		return canonicalAgentRequest{}, false
	}
	if requests["canonical"] == nil {
		return canonicalAgentRequest{}, false
	}
	raw, err := json.Marshal(requests["canonical"])
	if err != nil {
		return canonicalAgentRequest{}, false
	}
	var canonical canonicalAgentRequest
	if json.Unmarshal(raw, &canonical) != nil {
		return canonicalAgentRequest{}, false
	}
	return canonical, true
}

var (
	errPiNativePreparationInvalid  = pi.ErrPreparationInvalid
	errPiNativePreparationTooLarge = pi.ErrPreparationTooLarge
)

// The expanded preparation and model call receipts survive worker loss. Node
// supplies only boundary metadata; Go rebuilds message bodies from the Pi tree.
type cloudAgentPiNativeCompaction = pi.NativeCompaction

type cloudAgentPiNativeCall = pi.NativeCall

type piNativePreparationFileOps = pi.PreparationFileOps

type piNativePreparationMetadata = pi.PreparationMetadata

type piNativePreparation = pi.NativePreparation

type PiNativeCompactionModelRequest = pi.NativeModelRequest

type PiNativeCompactionModelView = pi.NativeModelView

type PiNativeCompactionComplete = pi.NativeComplete

const cloudAgentContextCompactionOperation = agentcontext.CompactionOperation
const (
	cloudAgentMaxCompactionsPerRun = agentcontext.MaxCompactionsPerRun
	cloudAgentContextKeepPairs     = agentcontext.KeepContextPairs
)

type cloudAgentContextCompaction = pi.ContextCompaction
type cloudAgentPressureReading = agentcontext.PressureReading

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
type cloudAgentArgumentError = canvasruntime.ArgumentError
type cloudAgentFieldArgumentError = canvasruntime.FieldArgumentError

var cloudAgentStrictArgumentObjectError = canvasruntime.CloudAgentStrictArgumentObjectError

const cloudAgentPrewarmResultBudgetSize = 256 << 10

func cloudAgentNodeTypesFiltered(nodeType string) (map[string]any, error) {
	raw, err := canvasruntime.NodeTypesFiltered(canvasruntime.NodeTypes(), nodeType)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	return result, nil
}
func cloudAgentNodeTypes() map[string]any { return canvasReadPortObject(canvasruntime.NodeTypes()) }

func (state *cloudAgentRuntime) callLimitFacts() map[string]any {
	limits := state.callLimits()
	limits.StepsPerRun = limits.StepLimit(state.Request.Budget.MaxSteps)
	return canvasruntime.RuntimeContextMessage(canvasruntime.RuntimeContext{
		Kind: canvasruntime.RuntimeContextCallLimits, CallLimits: &limits, ReadToolCalls: state.ReadToolCalls,
	})
}
