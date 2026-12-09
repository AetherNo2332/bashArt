package app

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"
	agentruntime "yingce/backend/internal/agent/runtime"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"

	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const cloudAgentMaxEmptyOutputNudges = 2

// cloudAgentMaxEmptyOutputEscalations 是"空输出升级重试"次数：催办没用时改为关思考 + 放大预算。
const cloudAgentMaxEmptyOutputEscalations = 1

// cloudAgentEmptyModelOutput 判断模型任务是不是「上游成功、但正文与工具调用都为空」。
// 开思考时偶发只流 reasoning、可见正文和工具调用都空，解析层会归为「没有返回内容」。
func cloudAgentEmptyModelOutput(task *model.Task) bool {
	if task == nil || task.Status == model.TaskStatusSucceeded {
		return false
	}
	return strings.Contains(task.Error, "没有返回内容")
}

// cloudAgentMaxStreamStallRetries 是中转断流后的重试次数：再断一次就如实失败，不无限重发收费请求。
const cloudAgentMaxStreamStallRetries = 1

// cloudAgentStreamStalled 判断模型步是不是被中转在流中途掐断：中转以 200 开流，模型在生成长工具参数时
// 长时间没有输出，中转超过空闲时限后在流内回一条错误。请求已发出且无工具调用落地，重发同一步是安全的。
func cloudAgentStreamStalled(task *model.Task) bool {
	if task == nil || task.Status == model.TaskStatusSucceeded {
		return false
	}
	raw := strings.ToLower(task.Error)
	return strings.Contains(raw, "upstream stalled") || strings.Contains(raw, "no response data within")
}

func (s *Service) correctCloudAgentEmptyOutput(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		state.EmptyOutputNudged++
		state.Canonical.Messages = append(state.Canonical.Messages, cloudAgentRuntimeMessage(cloudAgentRuntimeContext{Kind: cloudAgentContextEmptyOutput}))
		state.ActiveTaskID = ""
		state.Calls = nil
		state.CallIndex = 0
		return cloudAgentSave(current, state)
	})
}

// correctCloudAgentEmptyOutputEscalation 是空输出的兜底：催办无效时关掉上游思考并放大输出预算，
// 重新发同一步（不追加催办消息，避免模型误以为出现了新任务）。
func (s *Service) correctCloudAgentEmptyOutputEscalation(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		state.EmptyOutputEscalated++
		state.ForceThinkingOff = true
		state.BoostStepOutputBudget = true
		state.ActiveTaskID = ""
		state.Calls = nil
		state.CallIndex = 0
		state.event(run.ID, "model_failure_recovered", map[string]any{
			"reason": "empty_output_escalated",
			"text":   "上游连续返回空内容；已关闭思考并放大输出预算重试同一步",
		})
		return cloudAgentSave(current, state)
	})
}

const (
	cloudAgentCompletionNudgeLimit    = agentruntime.CompletionNudgeLimit
	cloudAgentCompletionNudgeCeiling  = agentruntime.CompletionNudgeCeiling
	cloudAgentCompletionBlockedReason = agentruntime.CompletionBlockedReason
	cloudAgentCompletionTruncatedKind = agentruntime.CompletionTruncatedKind
)

type cloudAgentCompletionBlocker = agentruntime.CompletionBlocker
type cloudAgentCompletionBlock = agentruntime.CompletionBlock
type cloudAgentFinishRunContinuation struct {
	When        string `json:"when"`
	Instruction string `json:"instruction"`
}

func cloudAgentCompletionFacts(state *cloudAgentRuntime) agentruntime.CompletionFacts {
	var facts agentruntime.CompletionFacts
	if state == nil {
		return facts
	}
	facts.PendingImages = state.VisionRequestTail && (len(state.VisionQueue) > 0 || len(state.PendingImageInspections) > 0)
	for _, item := range state.PendingInterjections {
		if item.Source != cloudAgentPermissionSource && item.Source != cloudAgentGenerationSource {
			facts.PendingInterjection = true
			break
		}
	}
	return facts
}
func cloudAgentCompletionBlockers(state *cloudAgentRuntime) []cloudAgentCompletionBlocker {
	if state == nil {
		return nil
	}
	return agentruntime.CompletionBlockers(cloudAgentCompletionFacts(state))
}
func cloudAgentEvaluateCompletion(state *cloudAgentRuntime) cloudAgentCompletionBlock {
	return agentruntime.EvaluateCompletion(cloudAgentCompletionFacts(state))
}
func cloudAgentBlockTruncatedCompletion(block cloudAgentCompletionBlock, stopKind string) cloudAgentCompletionBlock {
	return agentruntime.BlockTruncatedCompletion(block, cloudAgentStopReasonTruncated(stopKind))
}
func cloudAgentCompletionHasBlocker(block cloudAgentCompletionBlock, kind string) bool {
	return agentruntime.CompletionHasBlocker(block, kind)
}
func cloudAgentCompletionFingerprint(blockers []cloudAgentCompletionBlocker) string {
	return agentruntime.CompletionFingerprint(blockers)
}
func cloudAgentCompletionBlockerText(block cloudAgentCompletionBlock) string {
	return agentruntime.CompletionBlockerText(block)
}
func cloudAgentCompletionExhaustedMessage(block cloudAgentCompletionBlock) string {
	return agentruntime.CompletionExhaustedMessage(block)
}
func cloudAgentNoteCompletionBlocked(state *cloudAgentRuntime, fingerprint string) (int, bool) {
	value := agentruntime.CompletionNudgeState{Fingerprint: state.CompletionNudgeFingerprint, Attempt: state.CompletionNudgeAttempt, Total: state.CompletionNudges}
	attempt, exhausted := value.NoteBlocked(fingerprint)
	state.CompletionNudgeFingerprint, state.CompletionNudgeAttempt, state.CompletionNudges = value.Fingerprint, value.Attempt, value.Total
	return attempt, exhausted
}
func cloudAgentCompletionPayload(block cloudAgentCompletionBlock, text string) map[string]any {
	return map[string]any{
		"blockers":    block.Blockers,
		"attempt":     block.Attempt,
		"maxAttempts": block.MaxAttempts,
		"fingerprint": block.Fingerprint,
		"text":        text,
	}
}

func cloudAgentCompletionBlockedNudge(runID string, state *cloudAgentRuntime, block cloudAgentCompletionBlock) {
	text := cloudAgentCompletionBlockerText(block) + "；已将阻塞原因返回 Agent。"
	state.event(runID, "completion_blocked", cloudAgentCompletionPayload(block, text))
	state.Canonical.Messages = append(state.Canonical.Messages, cloudAgentRuntimeMessage(cloudAgentRuntimeContext{
		Kind: cloudAgentContextCompletionBlocked, Detail: cloudAgentCompletionBlockerText(block),
	}))
}

func cloudAgentFinishRunAlreadyRequested(state *cloudAgentRuntime) bool {
	if state == nil {
		return false
	}
	limit := min(state.CallIndex, len(state.Calls))
	for _, call := range state.Calls[:max(0, limit)] {
		if call.Function.Name == "finish_run" {
			return true
		}
	}
	return false
}

func cloudAgentFinishRunArguments(call cloudAgentCall) (string, *cloudAgentFinishRunContinuation, error) {
	var args struct {
		Summary      string                           `json:"summary"`
		Continuation *cloudAgentFinishRunContinuation `json:"continuation"`
	}
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return "", nil, cloudAgentJSONArgumentError(err)
	}
	summary := strings.TrimSpace(args.Summary)
	if summary == "" {
		return "", nil, canvasruntime.NewFieldArgumentError(canvasruntime.NewArgumentError(kernel.BadAuthRequest("finish_run 的 summary 是本轮给用户的最终答复，不能为空")), "summary", "required")
	}
	if len(summary) > cloudAgentMaxOutputBytes {
		return "", nil, canvasruntime.NewFieldArgumentError(canvasruntime.NewArgumentError(kernel.BadAuthRequest("finish_run 的 summary 过长，请精简到 "+fmt.Sprint(cloudAgentMaxOutputBytes)+" 字节以内")), "summary", "too_long")
	}
	var continuation *cloudAgentFinishRunContinuation
	if args.Continuation != nil {
		when := strings.TrimSpace(args.Continuation.When)
		instruction := strings.TrimSpace(args.Continuation.Instruction)
		if when != model.AgentGenerationContinuationAllTerminal {
			return "", nil, cloudAgentFieldError("continuation.when", "invalid_value", "continuation.when 首版只支持 all_generations_terminal")
		}
		if instruction == "" {
			return "", nil, cloudAgentFieldError("continuation.instruction", "required", "continuation.instruction 是下一轮的明确工作指令，不能为空")
		}
		if utf8.RuneCountInString(instruction) > 16000 {
			return "", nil, cloudAgentFieldError("continuation.instruction", "too_long", "continuation.instruction 过长，请精简到 16000 字以内")
		}
		continuation = &cloudAgentFinishRunContinuation{When: when, Instruction: instruction}
	}
	return summary, continuation, nil
}

func cloudAgentFinishRun(tc *cloudAgentToolCheckpoint, current *model.CloudAgentExecution, call cloudAgentCall) (any, error) {
	summary, continuation, err := cloudAgentFinishRunArguments(call)
	if err != nil {
		return nil, err
	}
	if continuation != nil {
		if tc.repo == nil || current == nil {
			return nil, cloudAgentFieldError("continuation", "unavailable", "当前运行无法登记生成续接")
		}
		batch, lookupErr := tc.repo.AgentGenerationBatchBySourceRun(current.UserID, current.ID)
		if lookupErr != nil || batch.ExpectedTasks == 0 {
			return nil, cloudAgentFieldError("continuation", "no_generation_batch", "本轮没有成功提交的生成任务，不能登记 all_generations_terminal 续接")
		}
		if batch.Status == model.AgentGenerationBatchDetached {
			return nil, cloudAgentFieldError("continuation", "detached", "本轮生成批次已结束且未登记续接")
		}
		// 续接提示词由后端拼装，必须与运行提示词共用同一长度预算；否则指令合法
		// 但拼装后必然 400，source run 已 completed，内部项只能被停派。
		if limit := generationContinuationInstructionLimit(batch.ExpectedTasks); runeCount(continuation.Instruction) > limit {
			return nil, cloudAgentFieldError("continuation.instruction", "too_long",
				fmt.Sprintf("continuation.instruction 过长：本批次 %d 个任务最多 %d 字（续接提示词与运行提示词共用 %d 字上限）", batch.ExpectedTasks, limit, cloudAgentPromptMaxRunes))
		}
		tc.finishBatch = batch
	}
	tc.finishContinuation = continuation
	state := tc.state
	if cloudAgentFinishRunAlreadyRequested(state) {
		// 同一批里的重复申请：不重复计数、不重复回执原因，只如实告知本次未处理。
		return map[string]any{"phase": "completion", "summary": summary, "completionBlocked": true, "duplicate": true,
			"text": "同一批里前面已经申请过一次收尾，本次未重复处理。"}, nil
	}
	block := cloudAgentEvaluateCompletion(state)
	result := map[string]any{"phase": "completion", "summary": summary, "completionBlocked": !block.Final}
	if block.Final {
		return result, nil
	}
	if block.Interjected {
		// 用户刚插话（软阻塞）：下一步 drain 就会把它送进上下文，既不该催办也不该计额度，
		// 与"纯文本收尾"路径保持同一口径。
		result["blockers"] = block.Blockers
		result["requiredAction"] = "answer_interjection"
		result["text"] = "用户刚发来插话，还没送进上下文；下一步会先按它处理，之后再申请收尾。"
		return result, nil
	}
	attempt, exhausted := cloudAgentNoteCompletionBlocked(state, block.Fingerprint)
	block.Attempt = attempt
	state.event(current.ID, "completion_blocked", cloudAgentCompletionPayload(block,
		cloudAgentCompletionBlockerText(block)+"；已将阻塞原因返回 Agent。"))
	result["blockers"] = block.Blockers
	result["fingerprint"] = block.Fingerprint
	result["attempt"], result["maxAttempts"] = attempt, cloudAgentCompletionNudgeLimit
	result["requiredAction"] = "resolve_blockers"
	result["text"] = cloudAgentCompletionBlockerText(block) + "；处理后再调用 finish_run。"
	if exhausted {
		result["exhausted"] = true
	}
	return result, nil
}

func cloudAgentFinishRunAccepted(result any) bool {
	detail, ok := result.(map[string]any)
	if !ok {
		return false
	}
	return detail["completionBlocked"] != true
}

func cloudAgentFinishRunExhausted(result any) bool {
	detail, ok := result.(map[string]any)
	return ok && detail["exhausted"] == true
}

func cloudAgentFailBlockedCompletion(current *model.CloudAgentExecution, state *cloudAgentRuntime, runID string, block cloudAgentCompletionBlock) error {
	message := cloudAgentCompletionExhaustedMessage(block)
	current.Status = "failed"
	current.FailureMessage = kernel.TruncateRunes(message, 1000)
	cloudAgentDropInterjections(runID, "本轮已结束："+kernel.TruncateRunes(message, 120), state)
	state.event(runID, "run_failed", map[string]any{
		"text": message, "reason": cloudAgentCompletionBlockedReason,
		"blockers": block.Blockers, "attempts": block.Attempt,
	})
	return cloudAgentSave(current, state)
}

func cloudAgentCompleteByFinishRun(current *model.CloudAgentExecution, state *cloudAgentRuntime, runID string, call cloudAgentCall, result any) error {
	summary := cloudAgentToolCallSummary(call)
	if receipt, ok := result.(map[string]any); ok {
		receipt["runId"], receipt["finalMessageId"] = runID, call.ID
		receipt["committed"], receipt["terminalStatus"] = true, "completed"
	}
	cloudAgentRecordToolResult(current, state, call, result, nil)
	// 同批剩下的调用与"纯文本收尾"的路径一样收成回执：本轮已经结束，它们不会被执行。
	skipRemainingCloudAgentCalls(runID, state)
	if summary != "" {
		state.Canonical.Messages = append(state.Canonical.Messages, map[string]any{"role": "assistant", "content": summary})
		state.event(runID, "assistant_message", map[string]any{"messageId": call.ID, "text": summary, "final": true, "via": "finish_run"})
	}
	current.Status = "completed"
	return cloudAgentSave(current, state)
}

func cloudAgentToolCallSummary(call cloudAgentCall) string {
	var args struct {
		Summary string `json:"summary"`
	}
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return ""
	}
	return strings.TrimSpace(args.Summary)
}

type cloudAgentSelection struct {
	ChannelModelID  string `json:"m,omitempty"`
	LogicalModelID  string `json:"-"`
	ChannelID       string `json:"-"`
	ChannelModelKey string `json:"-"`
}

func cloudAgentModelQueryRequired(field, message string) error {
	return mediaflow.ModelQueryRequired(field, message)
}

func (s *Service) issueCloudAgentSelectionID(userID string, selection cloudAgentSelection) (string, error) {
	key, err := s.SettingsEncryptionKey()
	if err != nil {
		return "", err
	}
	return logicalmodel.IssueSelectionToken(userID, selection.ChannelModelID, key)
}

func (s *Service) resolveCloudAgentSelectionID(userID, token string, repos ...*repository.Repository) (cloudAgentSelection, error) {
	runtime, err := s.cloudAgentSelectionRuntime(repos...)
	if err != nil {
		return cloudAgentSelection{}, err
	}
	selection, err := runtime.ResolveSelection(userID, token)
	return cloudAgentSelection(selection), err
}

func (s *Service) cloudAgentSelectionRuntime(repos ...*repository.Repository) (*mediaflow.Runtime, error) {
	if s == nil {
		return nil, mediaflow.ErrUnavailable
	}
	if len(repos) > 0 && repos[0] != nil {
		if s.AgentMediaForStore == nil {
			return nil, mediaflow.ErrUnavailable
		}
		return s.AgentMediaForStore(repos[0])
	}
	if s.AgentMedia == nil {
		return nil, mediaflow.ErrUnavailable
	}
	return s.AgentMedia, nil
}

func (s *Service) ResolveAgentCanvasSplitSelection(userID, token string) (runops.SplitSelection, error) {
	runtime, err := s.cloudAgentSelectionRuntime()
	if err != nil {
		return runops.SplitSelection{}, err
	}
	selection, err := runtime.ResolveSelection(userID, token)
	if err != nil {
		return runops.SplitSelection{}, err
	}
	return runops.SplitSelection{LogicalModelID: selection.LogicalModelID, ChannelID: selection.ChannelID, ModelKey: selection.ChannelModelKey}, nil
}

func (s *Service) resolveCloudAgentSelectionRecord(userID, recordID string, repos ...*repository.Repository) (cloudAgentSelection, error) {
	runtime, err := s.cloudAgentSelectionRuntime(repos...)
	if err != nil {
		return cloudAgentSelection{}, err
	}
	selection, err := runtime.ResolveSelectionRecord(userID, recordID)
	return cloudAgentSelection(selection), err
}

func (s *Service) signCloudAgentSelection(payload string) (string, error) {
	key, err := s.SettingsEncryptionKey()
	if err != nil {
		return "", err
	}
	return logicalmodel.SignSelectionPayload(payload, key), nil
}

var cloudAgentCanvasMediaInputIDs = canvasruntime.CloudAgentCanvasMediaInputIDs

var cloudAgentCanvasTextInputIDs = canvasruntime.CloudAgentCanvasTextInputIDs

var cloudAgentSafeMediaTaskError = canvasruntime.CloudAgentSafeMediaTaskError

var cloudAgentSafeUserMessage = canvasruntime.CloudAgentSafeUserMessage

var cloudAgentModelFailure = canvasruntime.CloudAgentModelFailure

type CloudAgentMediaSettings struct {
	ImageResolution            string `json:"imageResolution,omitempty"`
	ImageParameters            string `json:"imageParameters,omitempty"`
	DurationSeconds            *int   `json:"durationSeconds,omitempty"`
	VideoGenerateAudio         *bool  `json:"videoGenerateAudio,omitempty"`
	VideoWatermark             *bool  `json:"videoWatermark,omitempty"`
	VideoArkPrivateAssetUpload *bool  `json:"videoArkPrivateAssetUpload,omitempty"`
	LogicalModelID             string `json:"logicalModelId,omitempty"`
	ChannelID                  string `json:"channelId,omitempty"`
	ChannelModelKey            string `json:"channelModelKey,omitempty"`
	Size                       string `json:"size"`
	Quality                    string `json:"quality"`
}

func (s *Service) updateCloudAgentMediaApproval(repo *repository.Repository, run *model.CloudAgentExecution, state *cloudAgentRuntime, settings CloudAgentMediaSettings) error {
	if s == nil || s.AgentMediaForStore == nil {
		return mediaflow.ErrUnavailable
	}
	runtime, err := s.AgentMediaForStore(repo)
	if err != nil {
		return err
	}
	if runtime == nil {
		return mediaflow.ErrUnavailable
	}
	snapshot, err := cloudAgentMediaOperationSnapshot(run, state)
	if err != nil {
		return err
	}
	commit, err := runtime.EditBoundApproval(snapshot, mediaflow.CloudAgentMediaSettings(settings))
	if err != nil {
		return err
	}
	return cloudAgentApplyCheckpointChanges(state, commit.Changes)
}

func validateCloudAgentResolvedMediaOptions(requested, resolved map[string]any) error {
	before, err := json.Marshal(requested)
	if err != nil {
		return err
	}
	after, err := json.Marshal(resolved)
	if err != nil {
		return err
	}
	return mediaflow.ValidateResolvedOptions(before, after)
}

var cloudAgentModelSelectionDescription = cloudAgentToolText("model_selection")

var cloudAgentModelSelectionProvided = logicalmodel.SelectionProvided

func (s *Service) applyCloudAgentProjectDefaultModel(run *model.CloudAgentExecution, state *cloudAgentRuntime, raw string, a *cloudAgentMediaArgs) (bool, error) {
	if s == nil || run == nil || state == nil || a == nil {
		return false, mediaflow.ErrUnavailable
	}
	if cloudAgentModelSelectionProvided(raw) {
		return false, nil
	}
	if s.AgentMedia == nil {
		return false, mediaflow.ErrUnavailable
	}
	args, err := cloudAgentMediaDomainArgs(*a)
	if err != nil {
		return false, err
	}
	args.Mode = strings.ToLower(strings.TrimSpace(args.Mode))
	next, used, err := s.AgentMedia.ProjectDefault(mediaflow.Run{Identity: mediaflow.Identity{UserID: run.UserID, RunID: run.ID}, CanvasID: state.Request.CanvasID}, raw, args)
	if err != nil {
		return false, err
	}
	return used, cloudAgentMediaAdoptDomainArgs(a, next)
}

func (s *Service) cloudAgentMediaModelName(a cloudAgentMediaArgs) (string, error) {
	if s == nil || s.AgentMedia == nil {
		return "", mediaflow.ErrUnavailable
	}
	args, err := cloudAgentMediaDomainArgs(a)
	if err != nil {
		return "", err
	}
	return s.AgentMedia.ModelName(args)
}

func (s *Service) validateCloudAgentModelSelection(userID, raw string, a *cloudAgentMediaArgs, flags ...bool) error {
	if a == nil {
		return mediaflow.ErrUnavailable
	}
	args, err := cloudAgentMediaDomainArgs(*a)
	if err != nil {
		return err
	}
	var runtime *mediaflow.Runtime
	if s != nil {
		runtime = s.AgentMedia
	}
	next, err := runtime.ValidateSelection(userID, raw, args, len(flags) > 0 && flags[0])
	if err != nil {
		return err
	}
	return cloudAgentMediaAdoptDomainArgs(a, next)
}

func validateCloudAgentResolvedSelection(a *cloudAgentMediaArgs) error {
	if a == nil {
		return mediaflow.ErrUnavailable
	}
	args, err := cloudAgentMediaDomainArgs(*a)
	if err != nil {
		return err
	}
	return mediaflow.ValidateResolvedSelection(args)
}

var cloudAgentCanvasComposePrompt = canvasruntime.CloudAgentCanvasComposePrompt
