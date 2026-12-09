package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"os"
	"strings"
	"time"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/agent/conversation"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/agentprofiles"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	projectagent "yingce/backend/internal/project/agentadapter"
	providertext "yingce/backend/internal/provider/text"
	taskmod "yingce/backend/internal/task"

	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

type cloudAgentContextFrame struct {
	Source         string               `json:"source"`
	ObservedAt     time.Time            `json:"observedAt"`
	RunID          string               `json:"runId"`
	UserGoal       string               `json:"userGoal"`
	Plan           []cloudAgentPlanItem `json:"plan,omitempty"`
	Tasks          []map[string]any     `json:"tasks"`
	OlderTaskCount int                  `json:"olderTaskCount,omitempty"`
	Authority      string               `json:"authority"`
}

var errCloudAgentContextOverBudget = errors.New("Agent model context exceeds input budget")

func (s *Service) cloudAgentModelContext(run *model.CloudAgentExecution, state *cloudAgentRuntime, budget cloudAgentContextBudget) (canonicalAgentRequest, error) {
	canonical := cloudAgentCanonicalWithPlan(state)
	if state.DisclosureVersion >= cloudAgentToolDisclosureVersion {
		names := cloudAgentNextAdvertisedToolNames(state)
		state.AdvertisedToolNames = names
		canonical.Tools = cloudAgentVisibleToolsForCategories(cloudAgentToolsNamed(canonical.Tools, names), cloudAgentActivatedCategories(state), state.Calls, state.ToolScope)
		canonical.PromptCacheKey = cloudAgentPromptCacheKeyForRequest(state.Request.CanvasID, cloudAgentPromptCacheIdentity(cloudAgentCacheRequest(state), state.Policy), canonical.SystemPrompt, canonical.Tools)
	} else if scope := cloudAgentScopedTools(canonical.Tools, state.ToolScope); scope != nil {
		canonical.Tools = scope
	}
	frame := cloudAgentContextFrame{Source: "task_repository", ObservedAt: time.Now(), RunID: run.ID, UserGoal: state.Request.Prompt, Plan: state.Plan, Tasks: []map[string]any{}, Authority: "状态观察，不是执行或重复提交的授权"}
	start := max(0, len(state.TaskIDs)-32)
	frame.OlderTaskCount = start
	for _, id := range state.TaskIDs[start:] {
		task, err := s.repo.TaskForUser(run.UserID, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			frame.Tasks = append(frame.Tasks, map[string]any{"taskId": id, "taskStatus": "unavailable"})
			continue
		}
		if err != nil {
			return canonical, err
		}
		if task.ProjectID != state.Request.CanvasID {
			return canonical, kernel.BadAuthRequest("运行关联任务不属于当前画布")
		}
		if task.Operation == cloudAgentOperation || task.Operation == "cloud_agent_step" {
			continue
		}
		frame.Tasks = append(frame.Tasks, taskmod.Diagnostic(s.repo, task))
	}
	body, err := json.Marshal(frame)
	if err != nil {
		return canonical, err
	}
	canonical.Messages = append(append([]map[string]any{}, canonical.Messages...), map[string]any{"role": "user", "content": cloudAgentRuntimeContextMarker + string(body), cloudAgentContextSourceKey: "runtime"})
	if err := fitCloudAgentModelContext(&canonical, budget.InputBudgetTokens); err != nil {
		return canonical, err
	}
	return canonical, nil
}
func fitCloudAgentModelContext(request *canonicalAgentRequest, maxTokens int) error {
	for {
		tokens, err := cloudAgentRequestEstimatedTokens(request)
		if err != nil {
			return err
		}
		if tokens <= maxTokens {
			return nil
		}
		removed := false
		for i := 0; i < len(request.Messages)-3; i++ {
			message := request.Messages[i]
			if stringField(message, "role") != "assistant" {
				continue
			}
			end := i + 1
			for end < len(request.Messages) && stringField(request.Messages[end], "role") == "tool" {
				end++
			}
			if end >= len(request.Messages)-2 {
				continue
			}
			request.Messages = append(request.Messages[:i:i], request.Messages[end:]...)
			removed = true
			break
		}
		if !removed {
			return kernel.WrapAppError(400, fmt.Sprintf("用户指令与当前执行事实超过模型输入预算（%d Token），请缩小本轮范围", maxTokens), errCloudAgentContextOverBudget)
		}
	}
}
func cloudAgentHistoryMessages(messages []map[string]any) []agentcontext.HistoryMessage {
	result := make([]agentcontext.HistoryMessage, 0, len(messages))
	for _, message := range messages {
		content, valid := message["content"].(string)
		source, _ := message[cloudAgentContextSourceKey].(string)
		_, hasCalls := message["tool_calls"]
		result = append(result, agentcontext.HistoryMessage{Role: stringField(message, "role"), Content: content,
			ContentValid: valid, Source: source, Transient: isTransientAgentContextSource(source), HasToolCalls: hasCalls})
	}
	return result
}
func cloudAgentCompleteTurnTail(messages []map[string]any, pairs int) []providerTextMessage {
	return agentcontext.CompleteTurnTail(cloudAgentHistoryMessages(messages), pairs)
}
func cloudAgentRecentConversation(messages []map[string]any, pairs int) []providerTextMessage {
	return cloudAgentCompleteTurnTail(messages, pairs)
}
func cloudAgentRetainedTurnCount(retained []providerTextMessage) int {
	return agentcontext.RetainedTurnCount(retained)
}
func cloudAgentCheckpointHistory(checkpoint agentcontext.Checkpoint, recent []providerTextMessage) ([]providerTextMessage, error) {
	return agentcontext.CheckpointHistory(checkpoint, recent)
}
func cloudAgentLegacyHistory(messages []map[string]any, currentPrompt string) []providerTextMessage {
	return agentcontext.LegacyHistory(cloudAgentHistoryMessages(messages), currentPrompt)
}

type cloudAgentPiCompactionSource struct {
	Messages           []map[string]any
	MessageEntryIDs    []string
	FirstKeptEntryID   string
	FirstKeptIndex     int
	ActiveLeafID       string
	SourceDigest       string
	SourceBytes        int
	CompactedTurnCount int
}
type cloudAgentPiCompactionEntry = pi.CompactionEntry

func cloudAgentPiActiveBranch(entries []model.CloudAgentPiEntry, leaf string) ([]cloudAgentPiCompactionEntry, error) {
	rows := make([]pi.EntryRow, 0, len(entries))
	for _, row := range entries {
		rows = append(rows, pi.EntryRow{EntryID: row.EntryID, ParentID: row.ParentID, EntryJSON: row.EntryJSON})
	}
	return pi.ActiveCompactionBranch(rows, leaf)
}
func cloudAgentPiCompactionSourceForBranch(branch []cloudAgentPiCompactionEntry, leaf string, keepTokens int) (cloudAgentPiCompactionSource, error) {
	var source cloudAgentPiCompactionSource
	raw, err := pi.CompactionSourceForBranch(branch, leaf, keepTokens, pi.CompactionRules{KeepPairs: cloudAgentContextKeepPairs, IsTransient: isTransientAgentContextSource})
	if err != nil {
		return source, err
	}
	if err := json.Unmarshal(raw, &source); err != nil {
		return source, err
	}
	return source, nil
}
func cloudAgentPiHasToolCalls(value any) bool {
	switch calls := value.(type) {
	case []any:
		return len(calls) > 0
	case []map[string]any:
		return len(calls) > 0
	default:
		return false
	}
}
func decodePiNativePreparationMetadata(raw json.RawMessage, tokens int) (piNativePreparationMetadata, error) {
	return pi.DecodePreparationMetadata(raw, tokens)
}
func cloudAgentNativeCompactionKeptIndex(prep piNativePreparationMetadata, source *cloudAgentPiCompactionSource, branch []cloudAgentPiCompactionEntry) (int, error) {
	raw, err := json.Marshal(source)
	if err != nil {
		return -1, err
	}
	return pi.NativeCompactionKeptIndex(prep, raw, branch)
}
func cloudAgentNativeCompactionHistoryEnd(prep piNativePreparationMetadata, source *cloudAgentPiCompactionSource, index, start int) (int, error) {
	raw, err := json.Marshal(source)
	if err != nil {
		return -1, err
	}
	return pi.NativeCompactionHistoryEnd(prep, raw, index, start)
}
func cloudAgentNativeCompactionPiMessages(source *cloudAgentPiCompactionSource, branch []cloudAgentPiCompactionEntry, start, end int) ([]json.RawMessage, error) {
	raw, err := json.Marshal(source)
	if err != nil {
		return nil, err
	}
	return pi.NativeCompactionPiMessages(raw, branch, start, end)
}
func cloudAgentNativeCompactionToolPairs(retained []map[string]any) error {
	raw, err := json.Marshal(retained)
	if err != nil {
		return err
	}
	return pi.NativeCompactionToolPairs(raw)
}

const cloudAgentContinuationEventLimit = 1000
const cloudAgentContinuationChangeLimit = 12
const cloudAgentContinuationKind = conversation.HandoffKind
const cloudAgentContinuationNodeIDRunes = 64
const cloudAgentContinuationFrameBytes = conversation.HandoffFrameBytes

type cloudAgentContinuationChange = conversation.HandoffChange
type cloudAgentContinuationFrame = conversation.HandoffFrame

func cloudAgentIsDeliveredInterjection(message map[string]any, state *cloudAgentRuntime) bool {
	if state == nil {
		return false
	}
	events := make([]conversation.DeliveredInterjection, 0)
	for _, event := range state.Events {
		if event.Type == "user_interjection_delivered" {
			events = append(events, conversation.DeliveredInterjection{MessageID: stringValue(event.Payload["messageId"]), Text: stringValue(event.Payload["text"])})
		}
	}
	return conversation.IsDeliveredInterjection(stringField(message, "role"), stringField(message, cloudAgentContextSourceKey), stringField(message, "content"), events, state.InterjectionIDs)
}
func cloudAgentEncodeContinuationFrame(frame cloudAgentContinuationFrame) string {
	return conversation.EncodeHandoffFrame(frame)
}
func cloudAgentContinuationChanges(run *CloudAgentRun) ([]cloudAgentContinuationChange, int) {
	if run == nil {
		return nil, 0
	}
	events := make([]canvasruntime.HandoffEvent, 0, len(run.Events))
	for _, event := range run.Events {
		if event.Type != "canvas_updated" {
			continue
		}
		actions := make([]canvasruntime.HandoffAction, 0)
		for _, action := range creationMaps(event.Payload["actions"]) {
			actions = append(actions, canvasruntime.HandoffAction{NodeID: stringValue(action["nodeId"]), TargetNodeID: stringValue(action["targetNodeId"]), Title: stringValue(action["title"]), TargetTitle: stringValue(action["targetTitle"])})
		}
		events = append(events, canvasruntime.HandoffEvent{Type: event.Type, Operation: stringValue(event.Payload["operation"]), Actions: actions})
	}
	changes, omitted := canvasruntime.ContinuationChanges(events)
	return changes, omitted
}
func cloudAgentContinuationReply(task *model.Task, run *CloudAgentRun) (string, string, error) {
	text := ""
	if task != nil && task.Status == model.TaskStatusSucceeded {
		text = providertext.TaskResultText(task.ResultJSON)
	}
	submitted := make([]string, 0)
	seen := map[string]bool{}
	addSubmitted := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		submitted = append(submitted, id)
	}
	final, anyText := "", ""
	for _, event := range run.Events {
		if event.Type == "assistant_message" {
			anyText = stringValue(event.Payload["text"])
			if isFinal, ok := event.Payload["final"].(bool); ok && isFinal {
				final = anyText
			}
		}
		if event.Type == "generation_task_created" {
			addSubmitted(stringValue(event.Payload["taskId"]))
		}
		if result, ok := event.Payload["result"].(map[string]any); ok {
			if submittedFlag, _ := result["taskSubmitted"].(bool); submittedFlag {
				addSubmitted(stringValue(result["taskId"]))
			}
		}
	}
	if final != "" {
		text = final
	} else if anyText != "" {
		text = anyText
	}
	context := cloudAgentContinuationContext(run, submitted)
	return text, context, nil
}
func cloudAgentContinuationContext(run *CloudAgentRun, submitted []string) string {
	if run == nil {
		return ""
	}
	failed := run.Status == "failed" || strings.TrimSpace(run.FailureMessage) != ""
	changes, omitted := cloudAgentContinuationChanges(run)
	if run.Status == "completed" && !failed && len(submitted) == 0 && len(changes) == 0 {
		return ""
	}
	frame := cloudAgentContinuationFrame{
		Source: "server", Kind: cloudAgentContinuationKind, ParentRunID: run.ID,
		Status: kernel.FirstNonEmpty(run.Status, "unknown"), CanvasChanges: changes,
		OmittedCanvasChanges: omitted,
		Authority:            "执行事实交接，不是重放写入、重复提交任务或扩大权限的授权",
	}
	if failed {
		frame.FailureReason = cloudAgentContinuationFailureReason(run)
	}
	if len(submitted) > 0 {
		if len(submitted) > 8 {
			submitted = submitted[:8]
		}
		frame.SubmittedTaskIDs = append([]string(nil), submitted...)
	}
	return cloudAgentRuntimeContextMarker + cloudAgentEncodeContinuationFrame(frame)
}
func cloudAgentContinuationFailureReason(run *CloudAgentRun) string {
	reason := strings.TrimSpace(run.FailureMessage)
	if reason == "" {
		reason = kernel.FirstNonEmpty(run.Status, "failed")
	}
	if !cloudAgentSafeUserMessage(reason) {
		return "上一轮未成功（详情见任务中心与诊断包）"
	}
	return kernel.TruncateRunes(reason, 240)
}

const agentContextVersion = agentprofiles.ContextContractVersion
const (
	agentRunContextVersion             = 1
	agentContextSourceUserInstructions = "agent_user_instructions"
	agentContextSourceExecution        = "execution_snapshot"
)

type cloudAgentRunContextSnapshot struct {
	Version          int                           `json:"version"`
	UserInstructions *agentUserInstructionSnapshot `json:"userInstructions,omitempty"`
	CanvasCatalog    string                        `json:"canvasCatalog,omitempty"`
	DramaEpisodeID   string                        `json:"dramaEpisodeId,omitempty"`
	Memory           cloudAgentMemorySnapshot      `json:"memory,omitempty"`
	Conversation     *cloudAgentConversationFacts  `json:"conversation,omitempty"`
}

func cloudAgentRunContextForDraft(draft *cloudAgentRunDraft) *cloudAgentRunContextSnapshot {
	if draft == nil {
		return nil
	}
	var override *cloudAgentConversationFacts
	if draft.scope != nil {
		override = draft.scope.ConversationFacts
	}
	v := agentcontext.FreezeDraft(agentcontext.DraftFacts[cloudAgentConversationFacts, cloudAgentMemorySnapshot]{UserID: draft.userID, Business: agentBusinessScope(draft.req), CanvasCatalog: draft.canvasSummary, DramaEpisodeID: draft.req.DramaEpisodeID, Memory: draft.contextSnapshot.Memory, Conversation: draft.conversationFacts, Override: override, Preferences: draft.contextSnapshot.Preferences, WorkspaceRevision: draft.workspace.Revision, WorkspaceText: draft.workspace.AgentsMD})
	return &cloudAgentRunContextSnapshot{Version: v.Version, UserInstructions: agentUserInstructionsFromOwner(v.UserInstructions), CanvasCatalog: v.CanvasCatalog, DramaEpisodeID: v.DramaEpisodeID, Memory: v.Memory, Conversation: v.Conversation}
}
func renderCloudAgentExecutionSnapshot(state *cloudAgentRuntime) string {
	if state == nil {
		return ""
	}
	req := state.Request
	var conversation *cloudAgentConversationFacts
	if state.RunContext != nil {
		conversation = state.RunContext.Conversation
	}
	return agentcontext.RenderExecution(agentcontext.ExecutionPayload[cloudAgentConversationFacts]{PermissionMode: req.PermissionMode, ReasoningMode: cloudAgentReasoningMode(req), BusinessType: agentBusinessScope(req).Type, Budget: agentcontext.ExecutionBudget{MaxCredits: req.Budget.MaxCredits, MaxGenerationTasks: req.Budget.MaxGenerationTasks, MaxVideoSeconds: req.Budget.MaxVideoSeconds, MaxSteps: req.Budget.MaxSteps}, DramaEpisodeID: req.DramaEpisodeID, SkillRuntimeMode: state.SkillRuntimeMode, MaxOutputBytes: cloudAgentMaxOutputBytes, Conversation: conversation})
}
func agentUserInstructionsText(canonical canonicalAgentRequest) string {
	for _, message := range canonical.Messages {
		if stringField(message, cloudAgentContextSourceKey) == agentContextSourceUserInstructions {
			return stringField(message, "content")
		}
	}
	return ""
}
func projectCloudAgentRunContext(state *cloudAgentRuntime, canonical canonicalAgentRequest) (canonicalAgentRequest, error) {
	if state == nil || state.RunContext == nil {
		return canonical, nil
	}
	expected := cloudAgentRunContextContents(state)
	if err := agentcontext.VerifyRunContext(agentRunContextMessageFacts(canonical), expected); err != nil {
		return canonical, err
	}
	return assembleCloudAgentRunContext(canonical, expected), nil
}
func cloudAgentRunContextContents(state *cloudAgentRuntime) map[string]string {
	if state == nil || state.RunContext == nil {
		return map[string]string{}
	}
	return agentcontext.RunContents(agentUserInstructionsToOwner(state.RunContext.UserInstructions), state.RunContext.CanvasCatalog, state.RunContext.DramaEpisodeID, state.RunContext.Memory.Text, state.Memory.Text, renderCloudAgentExecutionSnapshot(state))
}

var agentContentHash = agentcontext.ContentHash
var renderCloudAgentCanvasCatalog = agentcontext.RenderCanvasCatalog
var renderCloudAgentDramaEpisode = agentcontext.RenderDramaEpisode
var classifyAgentContextSource = agentcontext.ClassifySource
var isAgentRunContextProtectedSource = agentcontext.IsRunContextProtectedSource
var isTransientAgentContextSource = agentcontext.IsTransientSource

type agentContextLifecycle = agentcontext.SourceLifecycle

const (
	agentContextLifecycleConversation    = agentcontext.LifecycleConversation
	agentContextLifecycleRunSnapshot     = agentcontext.LifecycleRunSnapshot
	agentContextLifecyclePerStepSnapshot = agentcontext.LifecyclePerStepSnapshot
	agentContextLifecycleHandoff         = agentcontext.LifecycleHandoff
)

var agentRunContextProtectedSources = agentcontext.RunContextProtectedSources

func verifyPiSystemPromptSections(request PiModelStepRequest) error {
	sections := make([]string, 0, len(request.Sections))
	for _, section := range request.Sections {
		sections = append(sections, section.Text)
	}
	return agentcontext.VerifySystemPromptSections(sections, request.Canonical.SystemPrompt)
}
func agentRunContextMessageFacts(canonical canonicalAgentRequest) []agentcontext.RunContextMessage {
	facts := make([]agentcontext.RunContextMessage, 0, len(canonical.Messages))
	for _, message := range canonical.Messages {
		facts = append(facts, agentcontext.RunContextMessage{Source: stringField(message, cloudAgentContextSourceKey), Role: stringField(message, "role"), Content: stringField(message, "content")})
	}
	return facts
}
func assembleCloudAgentRunContext(canonical canonicalAgentRequest, contents map[string]string) canonicalAgentRequest {
	steps := agentcontext.AssembleRunContext(agentRunContextMessageFacts(canonical), contents)
	messages := make([]map[string]any, 0, len(steps))
	for _, step := range steps {
		if step.OriginalIndex >= 0 {
			messages = append(messages, canonical.Messages[step.OriginalIndex])
			continue
		}
		messages = append(messages, map[string]any{"role": "user", "content": step.Content, cloudAgentContextSourceKey: step.Source})
	}
	canonical.Messages = messages
	return canonical
}

const cloudAgentCompilerVersion = agentcontext.PolicyCompilerVersion
const cloudAgentDefaultReasoning = agentcontext.DefaultReasoning
const cloudAgentWorkspaceSegmentMarker = agentcontext.WorkspaceSegmentMarker

type cloudAgentPolicySnapshot = agentcontext.PolicySnapshot
type cloudAgentContextSegment = agentcontext.PolicySegment

func cloudAgentRecordSystemSegment(policy *cloudAgentPolicySnapshot, key, label, text string) {
	agentcontext.RecordSystemSegment(policy, key, label, text, estimateCloudAgentTokens)
}
func cloudAgentReasoningMode(req CloudAgentRequest) string {
	return agentcontext.ReasoningMode(req.ReasoningMode)
}
func validCloudAgentReasoningMode(mode string) bool { return agentcontext.ValidReasoningMode(mode) }
func cloudAgentReasoningEnabled(mode string) bool   { return agentcontext.ReasoningEnabled(mode) }
func cloudAgentThinkingLevel(mode string, forceOff bool) string {
	return agentcontext.ThinkingLevel(mode, forceOff)
}
func cloudAgentCapabilityGuide() string { return canvasruntime.CapabilityGuide() }
func cloudAgentRecordHarnessSegments(policy *cloudAgentPolicySnapshot, parts *cloudAgentHarnessSnapshot, system string) {
	if policy == nil || parts == nil {
		return
	}
	for _, segment := range agentcontext.HarnessSegments(parts.Context, system) {
		cloudAgentRecordSystemSegment(policy, segment.Key, segment.Label, segment.Text)
	}
}
func agentProfilePromptsEnabled() bool {
	return os.Getenv("CANVAS_AGENT_PROFILE_PROMPTS") == "1"
}
func compileCloudAgentPolicies(req CloudAgentRequest, skills []cloudAgentSkill, canvasSummary string) (string, cloudAgentPolicySnapshot, error) {
	return compileCloudAgentPoliciesForRuntime(req, skills, canvasSummary, cloudAgentSkillRuntimeNative)
}
func compileCloudAgentPoliciesForRuntime(req CloudAgentRequest, skills []cloudAgentSkill, canvasSummary, skillMode string) (string, cloudAgentPolicySnapshot, error) {
	return canvasruntime.CompileSessionPolicies(req, cloudAgentCapabilitySetVersion, cloudAgentCapabilitySetHash(), estimateCloudAgentTokens)
}

// Shared checkpoint/wire adapters; domain decisions execute through injected owners.
func cloudAgentCharacterSourceCandidates(view, doc map[string]any) {
	raw := canvasruntime.MediaCharacterSourceCandidates(mediaJSON(view), mediaJSON(doc))
	var projected struct {
		Representations []map[string]any `json:"representations"`
		ResolvedImage   map[string]any   `json:"resolvedImage"`
	}
	if err := json.Unmarshal(raw, &projected); err != nil {
		panic(err)
	}
	if existing, ok := view["representations"].([]map[string]any); ok {
		for index, item := range existing {
			if index < len(projected.Representations) {
				for key, value := range projected.Representations[index] {
					item[key] = value
				}
			}
		}
	}
	if selected, ok := view["resolvedImage"].(map[string]any); ok {
		for key, value := range projected.ResolvedImage {
			selected[key] = value
		}
	}
}

func (s *Service) canvasFacadeSession(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, policy platform.RuntimePolicySetting, runIDs ...string) (*runops.CommandSession, *runops.FacadeState, json.RawMessage, error) {
	if s == nil || s.AgentCanvasFacadeForStore == nil || repo == nil || state == nil {
		return nil, nil, nil, runops.ErrUnavailable
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, nil, nil, err
	}
	var owned runops.FacadeState
	if err = json.Unmarshal(raw, &owned); err != nil {
		return nil, nil, nil, err
	}
	scope := runops.FacadeScope{UserID: userID, CanvasID: state.Request.CanvasID, RunID: state.RuntimeRunID, PermissionMode: state.Request.PermissionMode, Call: call, Step: state.Step, CallIndex: state.CallIndex, Checkpoint: raw, Policy: policy}
	if len(runIDs) > 0 && runIDs[0] != "" {
		scope.RunID = runIDs[0]
	}
	ports, err := s.AgentCanvasFacadeForStore(repo, scope, &owned)
	if err != nil {
		return nil, nil, nil, err
	}
	return runops.NewCommandSession(scope, &owned, ports), &owned, raw, nil
}

func applyCanvasFacadeEffects(state *cloudAgentRuntime, before json.RawMessage, owned *runops.FacadeState) error {
	changes, err := runops.FacadeChanges(before, owned)
	if err != nil {
		return err
	}
	payloads := make([]map[string]any, len(owned.Events))
	for i, event := range owned.Events {
		if err = json.Unmarshal(event.Payload, &payloads[i]); err != nil {
			return err
		}
	}
	current, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if _, err = checkpointpatch.Apply(current, changes); err != nil {
		return err
	}
	if err = cloudAgentApplyCheckpointChanges(state, changes[1:]); err != nil {
		return err
	}
	for i, event := range owned.Events {
		state.event(event.RunID, event.Kind, payloads[i])
	}
	return nil
}

func (character *cloudAgentCharacter) domain() *projectagent.Character {
	return mediaDecode[*projectagent.Character](json.Marshal(character))
}

// Shared checkpoint and wire conversion; rules and IO execute in their owners.
const cloudAgentDramaReadMaxRunes = runops.DramaReadMaxRunes

type cloudAgentDramaEpisodeReadArgs = runops.DramaReadArgs
type cloudAgentDramaEpisodeReadResult = runops.DramaReadResult

var cloudAgentDramaReadRange = runops.DramaReadRange

func (s *Service) cloudAgentReadDramaEpisode(userID string, state *cloudAgentRuntime, call cloudAgentCall) (cloudAgentDramaEpisodeReadResult, error) {
	if s == nil {
		return cloudAgentDramaEpisodeReadResult{}, runops.ErrUnavailable
	}
	var scope runops.Scope
	if state != nil {
		current := agentBusinessScope(state.Request)
		scope = runops.Scope{Type: current.Type, ID: current.ID}
	}
	return runops.ReadDramaEpisode(s.DramaApplication, userID, scope, call.Function.Arguments)
}
func (s *Service) cloudAgentDramaEpisodeReadPage(userID string, state *cloudAgentRuntime, args cloudAgentDramaEpisodeReadArgs) (cloudAgentDramaEpisodeReadResult, error) {
	if s == nil {
		return cloudAgentDramaEpisodeReadResult{}, runops.ErrUnavailable
	}
	var scope runops.Scope
	if state != nil {
		current := agentBusinessScope(state.Request)
		scope = runops.Scope{Type: current.Type, ID: current.ID}
	}
	return runops.ReadDramaEpisodePage(s.DramaApplication, userID, scope, args)
}
