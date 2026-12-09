package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/provider/text"
)

// CheckpointValidation contains only the checkpoint facts used by structural validation.
type CheckpointValidation struct {
	Step, Generations, VideoSeconds, ImageInspectCalls, ReadToolCalls int
	CallLimits                                                        CallLimits
	ImageInspectCounts, ImageInspectionReads, ToolReadReplays         map[string]int
	Budget                                                            RequestBudget
	CallIndex                                                         int
	Calls                                                             []ValidationCall
	ToolRepairs                                                       map[string]ValidationRepair
	ToolAttemptLimit                                                  int
	HistoryIncludesCurrent                                            bool
	CanonicalMessages, TextHistory                                    int
	TaskIDs                                                           []string
	ActiveTaskID, MediaTaskID                                         string
	PendingGenerations                                                []ValidationPendingTask
	DecisionsPresent, EventsPresent                                   bool
	EventSeqBase, EventWindowLimit, EventPayloadLimit                 int
	Events                                                            []ValidationEvent
	Approval                                                          *ValidationApproval
}
type ValidationCall struct {
	ID       string
	Function struct{ Name, Arguments string }
}
type ValidationRepair struct {
	Attempt int
	GroupID string
}
type ValidationPendingTask struct{ TaskID string }
type ValidationEvent struct {
	RunID, EventID, Type          string
	Seq                           int
	PayloadPresent, CreatedAtZero bool
}
type ValidationApproval struct {
	ID, Decision string
	Call         ValidationCall
}
type ValidationExecution struct{ ID, Engine string }
type PolicyValidation struct {
	SystemPolicyID                                                          string
	SystemPolicyVersion                                                     int
	SystemPolicyHash                                                        string
	MediaPolicyID                                                           string
	MediaPolicyVersion                                                      int
	MediaPolicyHash                                                         string
	CapabilitySetVersion, CapabilitySetHash, ReasoningMode, CompilerVersion string
}

func validValidationReasoningMode(mode string) bool {
	return text.IsLevel(mode) || mode == text.IntentAuto || mode == text.IntentDeep
}

func ValidateCloudAgentRuntimeCounters(_ *ValidationExecution, state *CheckpointValidation) error {
	if state.Step < 0 || state.Generations < 0 || state.VideoSeconds < 0 {
		return errors.New("Agent runtime budget or step is invalid")
	}
	if state.ImageInspectCalls < 0 {
		return errors.New("Agent runtime image inspection budget is invalid")
	}
	if state.ReadToolCalls < 0 {
		return errors.New("Agent runtime read tool budget is invalid")
	}
	limits := state.CallLimits
	if limits.ToolCallsPerStep < 0 || limits.ToolCallsPerStep > MaxRuntimeAgentToolCallsPerStep ||
		limits.ReadCallsPerRun < 0 || limits.ReadCallsPerRun > MaxRuntimeAgentReadCallsPerRun ||
		limits.StepsPerRun < 0 || limits.StepsPerRun > MaxRuntimeAgentStepsPerRun {
		return errors.New("Agent runtime call limits are invalid")
	}
	return ValidateCloudAgentRuntimeHistoryCounts(state)
}

func ValidateCloudAgentRuntimeHistoryCounts(state *CheckpointValidation) error {
	for nodeID, count := range state.ImageInspectCounts {
		if strings.TrimSpace(nodeID) == "" || count < 0 {
			return errors.New("Agent runtime image inspection counts are invalid")
		}
	}
	for key, count := range state.ImageInspectionReads {
		if strings.TrimSpace(key) == "" || count < 0 {
			return errors.New("Agent runtime image inspection read history is invalid")
		}
	}
	for key, count := range state.ToolReadReplays {
		if strings.TrimSpace(key) == "" || count < 0 {
			return errors.New("Agent runtime read replay history is invalid")
		}
	}
	if (state.Budget.MaxGenerationTasks > 0 && state.Generations > state.Budget.MaxGenerationTasks) || (state.Budget.MaxVideoSeconds > 0 && state.VideoSeconds > state.Budget.MaxVideoSeconds) {
		return errors.New("Agent runtime generation budget is invalid")
	}
	return nil
}

func ValidateCloudAgentRuntimeCursor(_ *ValidationExecution, state *CheckpointValidation, validateEnvironment func() error) error {
	// Checkpoint structure uses the absolute policy bound. A lowered live limit
	// must not make a previously admitted batch impossible to decode or replay.
	if state.CallIndex < 0 || state.CallIndex > len(state.Calls) || len(state.Calls) > MaxRuntimeAgentToolCallsPerStep {
		return errors.New("Agent runtime call cursor is invalid")
	}
	for toolName, repair := range state.ToolRepairs {
		if toolName == "" || utf8.RuneCountInString(toolName) > 80 || repair.Attempt < 1 || repair.Attempt > state.ToolAttemptLimit || repair.GroupID == "" {
			return errors.New("Agent runtime tool repair state is invalid")
		}
		if err := ValidateIdentifier(repair.GroupID, "工具纠错组 ID", 240); err != nil {
			return err
		}
	}
	if err := validateEnvironment(); err != nil {
		return err
	}
	if state.HistoryIncludesCurrent && state.CanonicalMessages < state.TextHistory {
		return errors.New("Agent compacted history exceeds canonical transcript")
	}
	return nil
}

func ValidateCloudAgentRuntimeTaskHistory(_ *ValidationExecution, state *CheckpointValidation, awaitingFirstStep bool, firstStepWaitError func() error) error {
	if len(state.TaskIDs) == 0 {
		// 只有"等首个模型步"的运行允许空任务历史：建 run 只创建占位任务（不进 TaskIDs），
		// 真实首步任务在首个 PiModelStep 里才落库。其他任何阶段的空历史都是坏状态。
		if err := firstStepWaitError(); err != nil {
			return err
		}
	} else if awaitingFirstStep {
		// 相位表示"首步合同尚未冻结"，不表示"没有任何任务历史"：压缩摘要等内部
		// 任务可以先落库并占用 ActiveTaskID —— 它们不是本轮的一步。真正禁止的是
		// **步进**已经推进，那意味着占位预留与任务历史已经对不上账。
		if state.Step != 0 || state.CallIndex != 0 || len(state.Calls) != 0 {
			return errors.New("Agent runtime first-step wait has advanced work")
		}
	}
	seenTasks := make(map[string]struct{}, len(state.TaskIDs))
	for _, taskID := range state.TaskIDs {
		if err := ValidateIdentifier(taskID, "任务 ID", 80); err != nil {
			return err
		}
		if _, exists := seenTasks[taskID]; exists {
			return errors.New("Agent runtime task history contains duplicates")
		}
		seenTasks[taskID] = struct{}{}
	}
	if state.ActiveTaskID != "" && !CloudAgentContainsString(state.TaskIDs, state.ActiveTaskID) {
		return errors.New("Agent runtime active task is not in task history")
	}
	if state.MediaTaskID != "" && !CloudAgentContainsString(state.TaskIDs, state.MediaTaskID) {
		return errors.New("Agent runtime media task is not in task history")
	}
	for _, item := range state.PendingGenerations {
		if !CloudAgentContainsString(state.TaskIDs, item.TaskID) {
			return errors.New("Agent runtime pending generation is not in task history")
		}
	}
	return nil
}

func ValidateCloudAgentRuntimeEvents(run *ValidationExecution, state *CheckpointValidation, encodePayload func(index int) (json.RawMessage, error)) error {
	if !state.DecisionsPresent || !state.EventsPresent {
		return errors.New("Agent runtime maps are missing")
	}
	if state.EventSeqBase < 0 {
		return errors.New("Agent runtime event watermark is invalid")
	}
	// 内存里只有"最近一窗 + 本次转移新产生的部分"，超过健全上限说明窗口没有按
	// CloudAgentJournalWindow 载入（或序号基准算错），此时不能继续推进。
	if len(state.Events) > state.EventWindowLimit {
		return errors.New("Agent runtime event window is too large")
	}
	for index, event := range state.Events {
		if event.RunID != run.ID || event.Seq != state.EventSeqBase+index+1 || event.EventID == "" || event.Type == "" || !event.PayloadPresent || event.CreatedAtZero {
			return errors.New("Agent runtime event history is invalid")
		}
		if err := ValidateIdentifier(event.EventID, "事件 ID", 240); err != nil {
			return err
		}
		raw, err := encodePayload(index)
		if err != nil || len(raw) > state.EventPayloadLimit {
			return errors.New("Agent runtime event payload is too large")
		}
	}
	return nil
}

func ValidateCloudAgentRuntimeCalls(run *ValidationExecution, state *CheckpointValidation, rejectedArguments func(index int) bool) error {
	for index, call := range state.Calls {
		if err := ValidateIdentifier(call.ID, "工具调用 ID", 160); err != nil || call.Function.Name == "" || utf8.RuneCountInString(call.Function.Name) > 80 || !utf8.ValidString(call.Function.Name) {
			return errors.New("Agent runtime tool call is invalid")
		}
		if len(call.Function.Arguments) > 32000 {
			return errors.New("Agent runtime tool arguments are too large")
		}
		if err := agenttool.DecodeJSONObject(call.Function.Arguments, &map[string]any{}); err != nil && (run.Engine != "pi" || !rejectedArguments(index)) {
			return errors.New("Agent runtime tool arguments are invalid")
		}
	}
	return nil
}

func ValidateCloudAgentRuntimeApproval(_ *ValidationExecution, state *CheckpointValidation) error {
	if state.Approval != nil {
		if err := ValidateIdentifier(state.Approval.ID, "审批 ID", 200); err != nil || state.CallIndex >= len(state.Calls) {
			return errors.New("Agent runtime approval is invalid")
		}
		current := state.Calls[state.CallIndex]
		if state.Approval.Call.ID != current.ID || state.Approval.Call.Function.Name != current.Function.Name || state.Approval.Call.Function.Arguments != current.Function.Arguments {
			return errors.New("Agent runtime approval does not match current call")
		}
		if state.Approval.Decision != "" && state.Approval.Decision != "approve" && state.Approval.Decision != "reject" {
			return errors.New("Agent runtime approval decision is invalid")
		}
	}
	if state.CallIndex == len(state.Calls) && state.Approval != nil {
		return errors.New("Agent runtime has approval without a pending call")
	}
	return nil
}

func ValidateCloudAgentPolicySnapshotStructure(snapshot PolicyValidation) error {
	for _, field := range []struct {
		name  string
		value string
	}{
		{"policy compiler", snapshot.CompilerVersion},
		{"system policy ID", snapshot.SystemPolicyID},
		{"media policy ID", snapshot.MediaPolicyID},
		{"capability set version", snapshot.CapabilitySetVersion},
	} {
		if strings.TrimSpace(field.value) == "" || !utf8.ValidString(field.value) || utf8.RuneCountInString(field.value) > 120 {
			return fmt.Errorf("Agent runtime %s is invalid", field.name)
		}
	}
	if snapshot.SystemPolicyVersion <= 0 || snapshot.MediaPolicyVersion <= 0 {
		return errors.New("Agent runtime policy version is invalid")
	}
	if !validValidationReasoningMode(snapshot.ReasoningMode) {
		return errors.New("Agent runtime reasoning mode is invalid")
	}
	for _, field := range []struct {
		name  string
		value string
	}{
		{"system policy hash", snapshot.SystemPolicyHash},
		{"media policy hash", snapshot.MediaPolicyHash},
		{"capability set hash", snapshot.CapabilitySetHash},
	} {
		if !CloudAgentSHA256(field.value) {
			return fmt.Errorf("Agent runtime %s is invalid", field.name)
		}
	}
	return nil
}

func CloudAgentSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

func CloudAgentContainsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
