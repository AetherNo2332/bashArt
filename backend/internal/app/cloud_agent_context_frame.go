package app

import (
	"strings"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/agent/conversation"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	providertext "yingce/backend/internal/provider/text"

	"encoding/json"
	"errors"
	"fmt"
	"time"
	taskmod "yingce/backend/internal/task"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// ContextFrame is a fresh projection of durable task facts, never authorization.
// The transcript can evict read bodies without making task state depend on memory.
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
	// This is a view window, not loss of task history. All task identities remain
	// durable and can be fetched through task_get and the conversation journal.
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
		// Evict complete old assistant/tool turns only. User instructions and the
		// fresh authoritative frame survive; partial tool pairs are never sent.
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
	// task 为 nil 表示上一轮是 P1.5 之后的新形态（没有根任务，只有执行记录）；
	// 上一轮的答复本来就以事件里的最终 assistant 正文为准，这里跳过任务结果即可。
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
	// 上一轮的"答复"以**最终答复**为准（final=true 的 assistant 消息）：工作项 A 之后
	// 模型边做边说的过程说明也会落 assistant_message（final=false），拿最后一条当答复会
	// 把中间稿交给下一轮。没有最终答复（失败/被拦下）时退回最后一条正文，保持既有口径。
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
