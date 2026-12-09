package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"sort"
	"strconv"
	"strings"
	"yingce/backend/internal/agent/checkpointpatch"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/agent/sessionevent"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const (
	cloudAgentContractVersionFirstStep = 2
	cloudAgentPhaseAwaitingFirstStep   = "awaiting_first_step"
	cloudAgentHoldingOperation         = "cloud_agent_holding"
	cloudAgentContractSnapshotVersion  = 1
)

type cloudAgentHarnessPart = agentcontext.HarnessPart
type cloudAgentHarnessSnapshot struct {
	System       *string                 `json:"system,omitempty"`
	AppendSystem *string                 `json:"appendSystem,omitempty"`
	Context      []cloudAgentHarnessPart `json:"context"`
}
type cloudAgentContractSnapshot struct {
	Version             int                        `json:"version"`
	ServerPolicyHash    string                     `json:"serverPolicyHash"`
	HarnessHash         string                     `json:"harnessHash,omitempty"`
	Harness             *cloudAgentHarnessSnapshot `json:"harness,omitempty"`
	AssembledPromptHash string                     `json:"assembledPromptHash,omitempty"`
	ToolSchemaVersion   string                     `json:"toolSchemaVersion,omitempty"`
	ToolNames           []string                   `json:"toolNames,omitempty"`
	ToolsDigest         string                     `json:"toolsDigest,omitempty"`
}

func cloudAgentTextDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
func cloudAgentAwaitingFirstStep(state *cloudAgentRuntime) bool {
	return state.ContractVersion >= cloudAgentContractVersionFirstStep &&
		state.Phase == cloudAgentPhaseAwaitingFirstStep
}
func cloudAgentFirstStepWaitError(state *cloudAgentRuntime) error {
	if !cloudAgentAwaitingFirstStep(state) {
		return errors.New("Agent runtime task history is invalid")
	}
	if state.ActiveTaskID != "" || state.MediaTaskID != "" || state.PiNoToolTaskID != "" ||
		state.Step != 0 || state.CallIndex != 0 || len(state.Calls) != 0 {
		return errors.New("Agent runtime first-step wait has advanced work")
	}
	if state.Snapshot == nil || strings.TrimSpace(state.Snapshot.ServerPolicyHash) == "" || strings.TrimSpace(state.Snapshot.ToolsDigest) == "" {
		return errors.New("Agent runtime first-step contract snapshot is missing")
	}
	if cloudAgentTextDigest(state.Canonical.SystemPrompt) != state.Snapshot.ServerPolicyHash {
		return errors.New("Agent runtime server policy does not match the first-step snapshot")
	}
	if strings.TrimSpace(state.PlaceholderTaskID) == "" {
		return errors.New("Agent runtime first-step holding task is missing")
	}
	return nil
}
func cloudAgentContractSnapshotFor(systemPrompt string, tools []map[string]any) *cloudAgentContractSnapshot {
	names := cloudAgentToolNames(tools)
	sort.Strings(names)
	return &cloudAgentContractSnapshot{
		Version:           cloudAgentContractSnapshotVersion,
		ServerPolicyHash:  cloudAgentTextDigest(systemPrompt),
		ToolSchemaVersion: strconv.Itoa(cloudAgentToolDisclosureVersion),
		ToolNames:         names,
		ToolsDigest:       cloudAgentToolsDigest(tools),
	}
}
func cloudAgentFrozenHarness(snapshot *cloudAgentContractSnapshot) *cloudAgentHarnessSnapshot {
	if snapshot == nil {
		return nil
	}
	return snapshot.Harness
}
func cloudAgentVerifyFrozenContract(state *cloudAgentRuntime) error {
	if state.ContractVersion < cloudAgentContractVersionFirstStep {
		return nil
	}
	if state.Snapshot == nil {
		return errors.New("Agent runtime first-step contract snapshot is missing")
	}
	if cloudAgentTextDigest(state.Canonical.SystemPrompt) != state.Snapshot.ServerPolicyHash {
		return errors.New("Agent runtime server policy does not match the first-step snapshot")
	}
	return nil
}
func cloudAgentToolsDigest(tools []map[string]any) string {
	entries := make([]string, 0, len(tools))
	for _, tool := range tools {
		function, _ := tool["function"].(map[string]any)
		if function == nil {
			function = tool
		}
		name, _ := function["name"].(string)
		payload, err := json.Marshal(map[string]any{"name": name, "parameters": function["parameters"]})
		if err != nil {
			payload = []byte("invalid:" + name)
		}
		entries = append(entries, string(payload))
	}
	sort.Strings(entries)
	hash := sha256.New()
	for _, entry := range entries {
		hash.Write([]byte(strconv.Itoa(len(entry))))
		hash.Write([]byte{':'})
		hash.Write([]byte(entry))
	}
	return hex.EncodeToString(hash.Sum(nil))
}
func cloudAgentHarnessMatchesSnapshot(snapshot *cloudAgentContractSnapshot, hash string, parts *cloudAgentHarnessSnapshot) error {
	if snapshot == nil {
		return errors.New("Agent runtime first-step contract snapshot is missing")
	}
	if strings.TrimSpace(snapshot.HarnessHash) == "" {
		return nil
	}
	frozen := strings.TrimSpace(snapshot.HarnessHash)
	if strings.TrimSpace(hash) == "" {
		return errors.New("Agent runtime prompt contract is missing")
	}
	if hash != frozen {
		return errors.New("Agent runtime prompt contract changed")
	}
	if parts != nil && !cloudAgentHarnessEqual(snapshot.Harness, parts) {
		return errors.New("Agent runtime prompt body changed")
	}
	return nil
}
func cloudAgentHarnessEqual(left, right *cloudAgentHarnessSnapshot) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	if !cloudAgentOptionalTextEqual(left.System, right.System) || !cloudAgentOptionalTextEqual(left.AppendSystem, right.AppendSystem) {
		return false
	}
	if len(left.Context) != len(right.Context) {
		return false
	}
	for index := range left.Context {
		if left.Context[index].Name != right.Context[index].Name || left.Context[index].Text != right.Context[index].Text {
			return false
		}
	}
	return true
}
func cloudAgentOptionalTextEqual(left, right *string) bool {
	leftText, rightText := "", ""
	if left != nil {
		leftText = *left
	}
	if right != nil {
		rightText = *right
	}
	return leftText == rightText
}
func (s *Service) cloudAgentHoldingTask(userID, runID, placeholderTaskID string) (*model.Task, error) {
	return cloudAgentHoldingTaskFrom(s.repo, userID, runID, placeholderTaskID)
}
func cloudAgentHoldingTaskFrom(repo *repository.Repository, userID, runID, placeholderTaskID string) (*model.Task, error) {
	if strings.TrimSpace(placeholderTaskID) == "" {
		return nil, errors.New("Agent runtime first-step holding task is missing")
	}
	placeholder, err := repo.TaskForUser(userID, placeholderTaskID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("Agent runtime first-step holding task is missing")
		}
		return nil, err
	}
	if placeholder.ID != runID || placeholder.Operation != cloudAgentHoldingOperation {
		return nil, errors.New("Agent runtime first-step holding task does not belong to this run")
	}
	return placeholder, nil
}
func cloudAgentFirstStepAdmissionMessage(err error) string {
	switch {
	case errors.Is(err, repository.ErrActiveTaskLimit):
		return "同时排队或运行的任务太多，请等待已有任务完成"
	case errors.Is(err, repository.ErrInsufficientCredits):
		return "积分不足，请先使用兑换码充值"
	case errors.Is(err, repository.ErrLogicalModelUnavailable):
		return "所选模型已停用、归档或配置已更新，请重新选择"
	}
	return cloudAgentSafeToolError(err)
}
func (s *Service) failCloudAgentFirstStepAdmission(run *model.CloudAgentExecution, state *cloudAgentRuntime, cause error) error {
	message := cloudAgentFirstStepAdmissionMessage(cause)
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		placeholder, err := cloudAgentHoldingTaskFrom(repo, run.UserID, run.ID, state.PlaceholderTaskID)
		if err != nil {
			return err
		}
		if err := repo.RefundCloudAgentHoldingOrder(placeholder, "Agent 首步准入失败，占位预留退还"); err != nil {
			return err
		}
		current.Status = "failed"
		current.FailureMessage = kernel.TruncateRunes(message, 1000)
		current.CleanupPending = true
		state.event(run.ID, "run_failed", map[string]any{"text": message, "reason": "first_step_admission_failed"})
		return cloudAgentSave(current, state)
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
func cloudAgentHarnessBodyDigest(parts *cloudAgentHarnessSnapshot) string {
	system, appendSystem := "", ""
	var context []cloudAgentHarnessPart
	if parts != nil {
		if parts.System != nil {
			system = *parts.System
		}
		if parts.AppendSystem != nil {
			appendSystem = *parts.AppendSystem
		}
		context = parts.Context
	}
	hash := sha256.New()
	feed := func(label, text string) {
		hash.Write([]byte(label + ":" + strconv.Itoa(len(text)) + ":"))
		hash.Write([]byte(text))
	}
	feed("system", system)
	for _, entry := range context {
		feed("context:"+entry.Name, entry.Text)
	}
	feed("appendSystem", appendSystem)
	return hex.EncodeToString(hash.Sum(nil))
}
func cloudAgentFreezeFirstStepContract(state *cloudAgentRuntime, harnessHash string, parts *cloudAgentHarnessSnapshot, assembledPrompt string) error {
	if err := cloudAgentVerifyFrozenContract(state); err != nil {
		return err
	}
	if state.Snapshot == nil {
		return errors.New("Agent runtime first-step contract snapshot is missing")
	}
	if strings.TrimSpace(state.Snapshot.HarnessHash) != "" {
		if err := cloudAgentHarnessMatchesSnapshot(state.Snapshot, harnessHash, parts); err != nil {
			return err
		}
		return cloudAgentVerifyAssembledPrompt(state, assembledPrompt)
	}
	hash := strings.TrimSpace(harnessHash)
	if hash == "" {
		return errors.New("Agent runtime prompt contract is missing")
	}
	if parts == nil {
		return errors.New("Agent runtime first-step prompt body is missing")
	}
	if digest := cloudAgentHarnessBodyDigest(parts); digest != hash {
		return errors.New("Agent runtime prompt body does not match its hash")
	}
	state.Snapshot.HarnessHash = hash
	state.Snapshot.Harness = parts
	state.Snapshot.AssembledPromptHash = cloudAgentTextDigest(cloudAgentAssembledPromptIdentity(state, assembledPrompt))
	state.PromptContract = hash
	return nil
}
func cloudAgentVerifyAssembledPrompt(state *cloudAgentRuntime, assembledPrompt string) error {
	if state.Snapshot == nil || strings.TrimSpace(state.Snapshot.AssembledPromptHash) == "" {
		return errors.New("Agent runtime first-step contract snapshot is missing")
	}
	if cloudAgentTextDigest(cloudAgentAssembledPromptIdentity(state, assembledPrompt)) != state.Snapshot.AssembledPromptHash {
		return errors.New("Agent runtime system prompt changed after the first model step")
	}
	return nil
}
func cloudAgentToolSchemaDrift(canonicalTools, requestTools []map[string]any) error {
	authority := make(map[string]string, len(canonicalTools))
	for _, tool := range canonicalTools {
		name, payload := cloudAgentToolSchemaIdentity(tool)
		if name != "" {
			authority[name] = payload
		}
	}
	for _, tool := range requestTools {
		name, payload := cloudAgentToolSchemaIdentity(tool)
		if name == "" {
			continue
		}
		expected, ok := authority[name]
		if !ok {
			continue
		}
		if expected != payload {
			return fmt.Errorf("Agent 工具 %s 的参数结构与 Go 权威定义不一致，请重新发起对话", name)
		}
	}
	return nil
}
func cloudAgentToolSchemaIdentity(tool map[string]any) (string, string) {
	function, _ := tool["function"].(map[string]any)
	if function == nil {
		function = tool
	}
	name, _ := function["name"].(string)
	if strings.TrimSpace(name) == "" {
		return "", ""
	}
	raw, err := json.Marshal(function["parameters"])
	if err != nil {
		return name, "invalid"
	}
	return name, string(raw)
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

func (s *Service) cloudAgentRunEventsForView(userID string, run *model.CloudAgentExecution, state *cloudAgentRuntime, sinceSeq, limit int, fromStart ...bool) []CloudAgentEvent {
	if s == nil || s.AgentSessionEvents == nil {
		return nil
	}
	events, err := sessionevent.Page(s.AgentSessionEvents, userID, run.ID, state.Events, state.EventSeqBase, sinceSeq, limit, cloudAgentRunEventPageLimit, len(fromStart) > 0 && fromStart[0], cloudAgentEventFromRecord, func(event CloudAgentEvent) int { return event.Seq })
	if err != nil {
		return nil
	}
	return events
}
func cloudAgentEventFromRecord(row model.CloudAgentEventRecord) CloudAgentEvent {
	return cloudAgentEventFromSession(sessionevent.FromRecord(row))
}
func (s *Service) cloudAgentRunEventCount(userID string, run *model.CloudAgentExecution, state *cloudAgentRuntime) int {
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
func cloudAgentRestoreJournal(run *model.CloudAgentExecution) ([]CloudAgentEvent, int, error) {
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
func sessionEventValues(events []CloudAgentEvent) ([]sessionevent.Event[json.RawMessage], error) {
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
func cloudAgentEventFromSession(event sessionevent.Event[json.RawMessage]) CloudAgentEvent {
	var payload map[string]any
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return CloudAgentEvent{EventID: event.EventID, RunID: event.RunID, Seq: event.Seq, Type: "unreadable_event", Payload: map[string]any{"text": "该事件记录无法解析，请以服务端画布与任务状态为准"}, CreatedAt: event.CreatedAt}
	}
	return CloudAgentEvent{EventID: event.EventID, RunID: event.RunID, Seq: event.Seq, Type: event.Type, Payload: payload, CreatedAt: event.CreatedAt}
}
func cloudAgentEventsFromSession(events []sessionevent.Event[json.RawMessage]) []CloudAgentEvent {
	if events == nil {
		return nil
	}
	values := make([]CloudAgentEvent, 0, len(events))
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
