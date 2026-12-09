package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/agent/sessiontask"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/mediaversions"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

const cloudAgentCompactionRatio = 0.85
const cloudAgentRequestHardLimitBytes = 192 << 10
const cloudAgentStepOperation = "cloud_agent_step"
const cloudAgentStepMaxOutputTokens = platform.DefaultRuntimeAgentStepOutputTokens
const cloudAgentStepBoostFallbackTokens = 32_768

type cloudAgentTokenAnchor struct {
	TaskID              string `json:"taskId"`
	Step                int    `json:"step"`
	InputTokens         int64  `json:"inputTokens"`
	CachedTokens        int64  `json:"cachedTokens"`
	OutputTokens        int64  `json:"outputTokens"`
	EstimatedTokens     int    `json:"estimatedTokens"`
	SourceBytes         int    `json:"sourceBytes"`
	Accepted            bool   `json:"accepted"`
	RejectReason        string `json:"rejectReason,omitempty"`
	Signature           string `json:"signature,omitempty"`
	Model               string `json:"model,omitempty"`
	ChannelID           string `json:"channelId,omitempty"`
	ContextWindowTokens int    `json:"contextWindowTokens,omitempty"`
}

func cloudAgentInheritedTokenAnchor(parent *cloudAgentRuntime, request CloudAgentRequest) *cloudAgentTokenAnchor {
	if parent == nil || parent.TokenAnchor == nil || !parent.TokenAnchor.Accepted || parent.TokenAnchor.InputTokens <= 0 {
		return nil
	}
	previous := parent.Request
	if previous.Model != request.Model || previous.ChannelID != request.ChannelID || previous.ChannelModelKey != request.ChannelModelKey || previous.LogicalModelID != request.LogicalModelID {
		return nil
	}
	anchor := *parent.TokenAnchor
	anchor.Step = 0
	return &anchor
}
func cloudAgentRequestSignature(state *cloudAgentRuntime, canonical canonicalAgentRequest, channelID, model string) string {
	if state == nil {
		return ""
	}
	tools, _ := json.Marshal(canonical.Tools)
	return cpapp.CreationHash(strings.Join([]string{
		state.Request.Model, state.Request.ChannelID, state.Request.ChannelModelKey, state.Request.LogicalModelID,
		channelID, model, canonical.SystemPrompt, string(tools),
	}, "\u0000"))
}
func cloudAgentStepSignature(state *cloudAgentRuntime) string {
	if state == nil {
		return ""
	}
	return cloudAgentRequestSignature(state, state.Canonical, "", "")
}
func cloudAgentAnchorWindowTokens(budget cloudAgentContextBudget) int {
	if !budget.Configured {
		return 0
	}
	return budget.ContextWindowTokens
}
func cloudAgentExpireTokenAnchor(runID string, state *cloudAgentRuntime) {
	if state == nil {
		return
	}
	if state.LastStepModel == "" && state.LastStepChannelID == "" {
		cloudAgentExpireTokenAnchorForSelection(runID, state)
		return
	}
	signature := state.LastStepSignature
	if signature == "" {
		signature = cloudAgentStepSignature(state)
	}
	model, channelID := state.LastStepModel, state.LastStepChannelID
	if model == "" {
		model = state.Request.Model
	}
	if channelID == "" {
		channelID = state.Request.ChannelID
	}
	cloudAgentExpireTokenAnchorForRequest(runID, state, state.LastStepWindowTokens, signature, model, channelID)
}
func cloudAgentExpireTokenAnchorForSelection(runID string, state *cloudAgentRuntime) {
	if state == nil || state.TokenAnchor == nil {
		return
	}
	model, channelID := kernel.FirstNonEmpty(state.Request.ChannelModelKey, state.Request.Model), state.Request.ChannelID
	if state.Request.LogicalModelID != "" || channelID == "" {
		model, channelID = state.TokenAnchor.Model, state.TokenAnchor.ChannelID
	}
	cloudAgentExpireTokenAnchorForRequest(runID, state, 0, "", model, channelID)
}
func cloudAgentExpireTokenAnchorForRequest(runID string, state *cloudAgentRuntime, _ int, _ string, model, channelID string) {
	if state == nil || state.TokenAnchor == nil || !state.TokenAnchor.Accepted {
		return
	}
	anchor := state.TokenAnchor
	switch {
	case anchor.Model != "" && model != "" && anchor.Model != model:
		anchor.RejectReason = "模型已变化，锚点作废"
		state.event(runID, "context_transition", map[string]any{"kind": "model_changed", "reason": "anchor_signature_changed", "text": anchor.RejectReason})
	case anchor.ChannelID != "" && channelID != "" && anchor.ChannelID != channelID:
		anchor.RejectReason = "供应线路已变化，锚点作废"
		state.event(runID, "context_transition", map[string]any{"kind": "route_changed", "reason": "anchor_signature_changed", "text": anchor.RejectReason})
	default:
		return
	}
	anchor.Accepted = false
}
func (s *Service) recordCloudAgentTokenAnchor(userID string, state *cloudAgentRuntime) {
	if s == nil {
		return
	}
	s.recordCloudAgentTokenAnchorWithRepository(s.repo, userID, state)
}
func (s *Service) recordCloudAgentTokenAnchorWithRepository(repo *repository.Repository, userID string, state *cloudAgentRuntime) {
	if s == nil || state == nil {
		return
	}
	if repo != nil && state.LastStepTaskID != "" && state.LastStepOperation == cloudAgentStepOperation {
		if task, err := repo.TaskForUser(userID, state.LastStepTaskID); err == nil && task.Status == model.TaskStatusSucceeded {
			var input struct {
				Config map[string]any `json:"config"`
			}
			if json.Unmarshal([]byte(task.InputJSON), &input) == nil {
				state.LastStepModel = kernel.FirstNonEmpty(stringValue(input.Config["model"]), state.LastStepModel)
				state.LastStepChannelID = kernel.FirstNonEmpty(stringValue(input.Config["channelId"]), state.LastStepChannelID)
			}
		}
	}
	cloudAgentExpireTokenAnchor(state.RuntimeRunID, state)
	if repo == nil || state.LastStepTaskID == "" {
		return
	}
	if state.LastStepOperation != cloudAgentStepOperation {
		return
	}
	if state.TokenAnchor != nil && state.TokenAnchor.TaskID == state.LastStepTaskID {
		return
	}
	log, ok, err := repo.APICallLogUsageForTask(userID, state.LastStepTaskID)
	if err != nil || !ok {
		return
	}
	state.LastStepModel = kernel.FirstNonEmpty(log.Model, state.LastStepModel)
	state.LastStepChannelID = kernel.FirstNonEmpty(log.ChannelID, state.LastStepChannelID)
	anchor := &cloudAgentTokenAnchor{
		TaskID: state.LastStepTaskID, Step: state.Step, InputTokens: log.InputTokens,
		CachedTokens: log.CachedTokens, OutputTokens: log.OutputTokens,
		EstimatedTokens: state.LastStepEstimate, SourceBytes: state.LastStepSourceBytes,
		Signature: state.LastStepSignature, Model: state.LastStepModel, ChannelID: state.LastStepChannelID,
		ContextWindowTokens: state.LastStepWindowTokens,
		Accepted:            true,
	}
	state.TokenAnchor = anchor
	pressure := cloudAgentContextPressure{EstimatedInputTokens: state.LastStepEstimate}
	if state.LastStepPressure != nil {
		pressure = *state.LastStepPressure
	}
	payload := cloudAgentContextPressurePayload(pressure, state)
	payload["phase"], payload["requestId"], payload["step"] = "after_request", anchor.TaskID, anchor.Step
	payload["providerMeasurementScope"] = "completed_request"
	state.event(state.RuntimeRunID, "context_pressure", payload)
}

type cloudAgentStepLimits struct {
	CallLimits   cloudAgentCallLimits
	OutputTokens int
	Timeout      time.Duration
}

func (s *Service) cloudAgentStepLimits() (cloudAgentStepLimits, error) {
	policy, err := s.Platform().RuntimeConcurrencySetting()
	if err != nil {
		return cloudAgentStepLimits{}, err
	}
	limits := cloudAgentStepLimits{OutputTokens: policy.AgentStepMaxOutputTokens, CallLimits: cloudAgentCallLimitsForPolicy(policy)}
	if policy.AgentStepTimeoutSeconds > 0 {
		limits.Timeout = time.Duration(policy.AgentStepTimeoutSeconds) * time.Second
	} else {
		limits.Timeout = time.Duration(policy.TextTimeoutMinutes) * time.Minute
	}
	return limits, nil
}
func cloudAgentStepOutputBudget(limits cloudAgentStepLimits, boosted bool) int {
	if !boosted {
		return limits.OutputTokens
	}
	if limits.OutputTokens <= 0 {
		return cloudAgentStepBoostFallbackTokens
	}
	return min(limits.OutputTokens, platform.MaxRuntimeAgentStepOutputTokens)
}

const (
	cloudAgentGenerationSource          = "generation"
	cloudAgentLegacyGenerationsWaitKind = "generations"
	cloudAgentMaxPendingGenerations     = 16
	cloudAgentGenerationNoticeMaxEvents = 8
)

type cloudAgentPendingGeneration struct {
	TaskID      string    `json:"taskId"`
	BatchID     string    `json:"batchId,omitempty"`
	NodeID      string    `json:"nodeId"`
	CallID      string    `json:"callId"`
	Mode        string    `json:"mode,omitempty"`
	Title       string    `json:"title,omitempty"`
	SubmittedAt time.Time `json:"submittedAt"`
}
type cloudAgentGenerationOutcome struct {
	TaskID      string `json:"taskId"`
	NodeID      string `json:"nodeId"`
	Mode        string `json:"mode,omitempty"`
	Title       string `json:"title,omitempty"`
	Status      string `json:"status"`
	Summary     string `json:"summary"`
	Error       string `json:"error,omitempty"`
	SplitResult any    `json:"splitResult,omitempty"`
	VersionID   string `json:"versionId,omitempty"`
	Adopted     *bool  `json:"adopted,omitempty"`
}

func cloudAgentGenerationTerminal(status model.TaskStatus) bool {
	return status != model.TaskStatusQueued && status != model.TaskStatusRunning
}
func cloudAgentPendingGenerationIndex(state *cloudAgentRuntime, taskID string) int {
	for index, item := range state.PendingGenerations {
		if item.TaskID == taskID {
			return index
		}
	}
	return -1
}
func cloudAgentGenerationSubmittedReceipt(item cloudAgentPendingGeneration, pending, batchTasks int) (json.RawMessage, error) {
	raw, err := json.Marshal(item)
	if err != nil {
		return nil, err
	}
	return mediaflow.SubmittedReceipt(raw, pending, batchTasks)
}
func cloudAgentEnsureGenerationBatch(repo *repository.Repository, run *model.CloudAgentExecution, state *cloudAgentRuntime, taskID, nodeID, mode, title string) (*model.AgentGenerationBatch, error) {
	batch, _, err := repo.EnsureAgentGenerationBatchTask(model.AgentGenerationBatch{
		ID: kernel.NewID(), UserID: run.UserID, CanvasID: state.Request.CanvasID,
		ConversationID: kernel.FirstNonEmpty(run.ConversationID, run.ID), SourceRunID: run.ID,
	}, model.AgentGenerationBatchTask{TaskID: taskID, UserID: run.UserID, NodeID: nodeID, Mode: mode, Title: title})
	return batch, err
}
func (s *Service) repairLegacyGenerationWait(run *model.CloudAgentExecution) (*model.CloudAgentExecution, error) {
	if run == nil || run.WaitKind != cloudAgentLegacyGenerationsWaitKind {
		return run, nil
	}
	var repaired *model.CloudAgentExecution
	err := s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		state, err := cloudAgentDecode(current)
		if err != nil {
			return err
		}
		current.RuntimePhase, current.WaitKind, current.WaitID, current.WaitReason = "running", "", "", ""
		if state.CallIndex >= 0 && state.CallIndex < len(state.Calls) && state.Calls[state.CallIndex].Function.Name == "wait_generations" {
			call := state.Calls[state.CallIndex]
			cloudAgentToolResult(current.ID, &state, call, map[string]any{
				"removed": true, "pending": len(state.PendingGenerations), "results": []any{},
				"next": "wait_generations 已移除；生成任务仍在后台执行并回写画布。请根据当前事实调用 finish_run 结束本轮；如需生成完成后再继续，请在 finish_run.continuation 中声明 all_generations_terminal。",
			}, nil)
			state.PiToolBatchTaskID = ""
		}
		if err := cloudAgentSave(current, &state); err != nil {
			return err
		}
		repaired = current
		return nil
	})
	if errors.Is(err, repository.ErrCreationConflict) {
		return s.repo.CloudAgent(run.UserID, run.ID)
	}
	return repaired, err
}
func cloudAgentGenerationNoticeText(outcomes []cloudAgentGenerationOutcome, remaining int) (string, error) {
	raw, err := json.Marshal(outcomes)
	if err != nil {
		return "", err
	}
	return mediaflow.GenerationNotice(raw, remaining)
}
func cloudAgentQueueGenerationNotice(state *cloudAgentRuntime, outcomes []cloudAgentGenerationOutcome) error {
	if len(outcomes) == 0 {
		return nil
	}
	merged := outcomes
	kept := state.PendingInterjections[:0]
	for _, item := range state.PendingInterjections {
		if item.Source == cloudAgentGenerationSource {
			var previous []cloudAgentGenerationOutcome
			if json.Unmarshal([]byte(item.PermissionFrom), &previous) == nil {
				merged = append(previous, outcomes...)
			}
			continue
		}
		kept = append(kept, item)
	}
	if len(merged) > cloudAgentGenerationNoticeMaxEvents {
		merged = merged[len(merged)-cloudAgentGenerationNoticeMaxEvents:]
	}
	encoded, err := json.Marshal(merged)
	if err != nil {
		return err
	}
	text, err := cloudAgentGenerationNoticeText(merged, len(state.PendingGenerations))
	if err != nil {
		return err
	}
	state.PendingInterjections = append(kept, cloudAgentInterjection{
		ID: "generation:" + merged[len(merged)-1].TaskID, Text: text,
		Source: cloudAgentGenerationSource, PermissionFrom: string(encoded), CreatedAt: time.Now(),
	})
	return nil
}
func (s *Service) settleCloudAgentPendingGenerations(run *model.CloudAgentExecution) (bool, error) {
	if s == nil || s.AgentMedia == nil {
		return false, mediaflow.ErrUnavailable
	}
	snapshot, err := s.AgentMediaSnapshot(run)
	if err != nil {
		return false, err
	}
	return s.AgentMedia.SettlePending(snapshot)
}
func (s *Service) settleCloudAgentGenerationsAndReload(run *model.CloudAgentExecution) (*model.CloudAgentExecution, error) {
	changed, err := s.settleCloudAgentPendingGenerations(run)
	if errors.Is(err, repository.ErrCreationConflict) {
		return nil, nil
	}
	if err != nil || !changed {
		return nil, err
	}
	return s.repo.CloudAgent(run.UserID, run.ID)
}
func (s *Service) SettlePendingCloudAgentGenerations() (int, error) {
	if s == nil || s.AgentMedia == nil {
		return 0, mediaflow.ErrUnavailable
	}
	return s.AgentMedia.SettleAllPending(20)
}
func cloudAgentCallHasResult(state *cloudAgentRuntime, callID string) bool {
	for index := len(state.Canonical.Messages) - 1; index >= 0; index-- {
		message := state.Canonical.Messages[index]
		if stringField(message, "role") == "tool" && stringField(message, "tool_call_id") == callID {
			return true
		}
	}
	return false
}
func cloudAgentPendingGenerationIndexID(state *cloudAgentRuntime) string {
	if len(state.PendingGenerations) == 0 {
		return ""
	}
	return state.PendingGenerations[0].TaskID
}
func (enqueue *cloudAgentTaskEnqueue) commit(current *model.CloudAgentExecution, repo *repository.Repository, commit func(*repository.Repository, *model.Task, *model.BillingOrder, platform.RuntimePolicySetting, repository.TaskCreateHook, ...*model.PlatformSubmission) error) error {
	if commit == nil {
		return errors.New("task transaction commit is not configured")
	}
	run, state, media, task := enqueue.run, enqueue.state, enqueue.media, enqueue.task
	return sessiontask.Commit(sessiontask.CommitPorts{
		ValidateMedia: func() error {
			_, _, doc, err := repo.CanvasDocumentMap(run.UserID, state.Request.CanvasID)
			if err != nil {
				return err
			}
			return validateCloudAgentPreparedAdmission(repo, run.UserID, enqueue.prepared, task, enqueue.prepare.Order, doc, media.Args)
		},
		Insert:        func() error { return enqueue.insertTask(repo, commit) },
		RegisterMedia: func() error { return enqueue.registerMediaTask(repo) },
		AppendTask:    func() { state.TaskIDs = append(state.TaskIDs, task.ID) },
		RecordMedia:   func() error { return enqueue.recordMediaSubmission(repo) },
		RecordModel:   enqueue.recordModelTask,
		Save:          func() error { return cloudAgentSave(current, state) },
	}, media != nil)
}
func (enqueue *cloudAgentTaskEnqueue) insertTask(repo *repository.Repository, commit func(*repository.Repository, *model.Task, *model.BillingOrder, platform.RuntimePolicySetting, repository.TaskCreateHook, ...*model.PlatformSubmission) error) error {
	run, state, task := enqueue.run, enqueue.state, enqueue.task
	return sessiontask.Insert(sessiontask.InsertPorts{
		Holding: func() error {
			placeholder, err := cloudAgentHoldingTaskFrom(repo, run.UserID, run.ID, state.PlaceholderTaskID)
			if err != nil {
				return err
			}
			return repo.SwapCloudAgentHoldingForFirstStep(task, enqueue.prepare.Order, placeholder.BillingOrderID, enqueue.policy.Task.ActiveTaskLimit)
		},
		Advance: func() { state.Phase = "" },
		Ordinary: func() error {
			if commit == nil {
				return errors.New("task transaction commit is not configured")
			}
			return commit(repo, task, enqueue.prepare.Order, enqueue.policy, nil)
		},
	}, cloudAgentAwaitingFirstStep(state), enqueue.req.Operation, cloudAgentStepOperation)
}
func (enqueue *cloudAgentTaskEnqueue) registerMediaTask(repo *repository.Repository) error {
	run, state, media, task, prepared := enqueue.run, enqueue.state, enqueue.media, enqueue.task, enqueue.prepared
	if enqueue.documentsForStore == nil || enqueue.RegisterStoryboard == nil {
		return sessiontask.ErrUnavailable
	}
	ids := []string{}
	if prepared != nil {
		for id := range prepared.ResourceSignatures {
			ids = append(ids, id)
		}
	}
	return canvasruntime.RegisterSessionTask(canvasruntime.Registration{Prepared: prepared != nil, ApprovalID: enqueue.approvalID, ResourceIDs: ids}, canvasruntime.RegistrationPorts{
		ReadBefore: func() (json.RawMessage, error) {
			documents, err := enqueue.documentsForStore(repo)
			if err != nil {
				return nil, err
			}
			_, raw, err := canvasapp.ReadAgentDocument(context.Background(), documents, run.UserID, state.Request.CanvasID)
			return raw, err
		},
		Register: func() error { return enqueue.RegisterStoryboard(repo, run, state.Request.CanvasID, media, task) },
		Emit: func(before json.RawMessage) error {
			return emitCloudAgentCanvasChange(repo, run.ID, state, cloudAgentMutationInput{UserID: run.UserID, CanvasID: state.Request.CanvasID, BeforeJSON: string(before), Operation: "generate_media_submit"})
		},
		Transfer: func() error {
			return repo.TransferCloudAgentResourceLeases(run.UserID, enqueue.approvalID, "task:"+task.ID, task.ID, prepared.Quote.ExpiresAt)
		},
		Attach: func(ids []string) error {
			return repo.UpsertCloudAgentResourceLeases(run.UserID, run.ID, "task:"+task.ID, ids, prepared.Quote.ExpiresAt)
		},
		ClearPrepared: func() { state.AutoPreparedMedia = nil; state.AutoPreparedCallHash = "" },
	})
}
func (enqueue *cloudAgentTaskEnqueue) recordMediaSubmission(repo *repository.Repository) error {
	run, state, media, task := enqueue.run, enqueue.state, enqueue.media, enqueue.task
	valid := state.CallIndex >= 0 && state.CallIndex < len(state.Calls)
	var call cloudAgentCall
	if valid {
		call = state.Calls[state.CallIndex]
	}
	toPending := func(p sessiontask.Pending) cloudAgentPendingGeneration {
		return cloudAgentPendingGeneration{TaskID: p.TaskID, BatchID: p.BatchID, NodeID: p.NodeID, CallID: p.CallID, Mode: p.Mode, Title: p.Title, SubmittedAt: p.SubmittedAt}
	}
	return sessiontask.RecordMedia(sessiontask.MediaState{LastTaskID: &state.MediaTaskID, Generations: &state.Generations, VideoSeconds: &state.VideoSeconds}, sessiontask.MediaRecord{
		TaskID: task.ID, NodeID: media.Args.NodeID, Mode: media.Args.Mode, Title: media.Args.Title, CanvasID: state.Request.CanvasID,
		ReferenceNodeIDs: media.Args.ReferenceNodeIDs, Duration: media.Args.Duration, ToolName: call.Function.Name, CallID: call.ID, HasCall: valid}, sessiontask.MediaPorts{
		Event: func(f sessiontask.MediaRecord) {
			state.event(run.ID, "generation_task_created", map[string]any{"toolName": f.ToolName, "taskId": f.TaskID, "nodeId": f.NodeID, "title": f.Title, "mode": f.Mode, "canvasId": f.CanvasID, "referenceNodeIds": f.ReferenceNodeIDs, "text": "媒体节点与引用连线已创建，生成任务已提交"})
		},
		Batch: func() (string, int, error) {
			batch, err := cloudAgentEnsureGenerationBatch(repo, run, state, task.ID, media.Args.NodeID, media.Args.Mode, media.Args.Title)
			if err != nil {
				return "", 0, err
			}
			return batch.ID, batch.ExpectedTasks, nil
		},
		Append: func(p sessiontask.Pending) int {
			state.PendingGenerations = append(state.PendingGenerations, toPending(p))
			return len(state.PendingGenerations)
		},
		Receipt: func(p sessiontask.Pending, count, expected int) error {
			raw, err := cloudAgentGenerationSubmittedReceipt(toPending(p), count, expected)
			if err != nil {
				return err
			}
			var result map[string]any
			if err := json.Unmarshal(raw, &result); err != nil {
				return err
			}
			cloudAgentToolResult(run.ID, state, call, result, nil)
			return nil
		},
	})
}
func (enqueue *cloudAgentTaskEnqueue) recordModelTask() error {
	state := enqueue.state
	view := sessiontask.ModelState{ActiveTaskID: &state.ActiveTaskID, ActiveTextDraft: &state.ActiveTextDraft, LastStepTaskID: &state.LastStepTaskID, LastStepOperation: &state.LastStepOperation, Step: &state.Step}
	var nativeCall cloudAgentPiNativeCall
	nativeKey := ""
	if state.ContextCompaction != nil {
		view.CompactionStatus = &state.ContextCompaction.Status
		if state.ContextCompaction.PiOperationID != "" && state.ContextCompaction.PiNative != nil {
			nativeKey = state.ContextCompaction.PiNative.ActiveCall
			if nativeKey != "" {
				nativeCall = state.ContextCompaction.PiNative.Calls[nativeKey]
				view.NativeCallTaskID = &nativeCall.TaskID
			}
		}
	}
	err := sessiontask.RecordModel(view, sessiontask.ModelRecord{TaskID: enqueue.task.ID, Operation: enqueue.req.Operation, Pressure: enqueue.contextPressure != nil}, enqueue.recordContextPressure)
	if err == nil && view.NativeCallTaskID != nil && enqueue.req.Operation == cloudAgentContextCompactionOperation {
		state.ContextCompaction.PiNative.Calls[nativeKey] = nativeCall
	}
	return err
}

// Shared checkpoint and wire conversion; rules and IO execute in their owners.

type cloudAgentCanvasStateReadArgs = runops.CanvasStateReadArgs

var cloudAgentCanvasStateDepth = runops.CanvasStateDepth

func cloudAgentReadCanvasState(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Service) (any, error) {
	var args cloudAgentCanvasStateReadArgs
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	if args.View == "media_versions" {
		return cloudAgentReadMediaVersions(repo, userID, state, args, services...)
	}
	svc := firstService(services...)
	if svc == nil || state == nil || repo == nil || svc.AgentCanvasStateReadForStore == nil {
		return nil, runops.ErrUnavailable
	}
	port, err := svc.AgentCanvasStateReadForStore(repo, userID, state.Request.CanvasID, newCloudAgentNodeModels(svc, repo, userID))
	if err != nil {
		return nil, err
	}
	if nilReadPort(port) {
		return nil, runops.ErrUnavailable
	}
	ledger, err := json.Marshal(state.CanvasRead)
	if err != nil {
		return nil, err
	}
	result, err := runops.ReadCanvasState(port, userID, state.Request.CanvasID, args, ledger)
	if err != nil {
		return nil, err
	}
	var next *canvasruntime.CanvasReadLedger
	if err = json.Unmarshal(result.Ledger, &next); err != nil {
		return nil, err
	}
	body, err := canvasRuleResult(result.Body, nil)
	if err != nil {
		return nil, err
	}
	var wire struct {
		Revision *int64 `json:"canvasRevision"`
	}
	if err = json.Unmarshal(result.Body, &wire); err != nil {
		return nil, err
	}
	if wire.Revision != nil {
		value, ok := body.(map[string]any)
		if !ok || value == nil {
			return nil, runops.ErrUnavailable
		}
		value["canvasRevision"] = *wire.Revision
	}
	state.CanvasRead = next
	return body, nil
}
func cloudAgentReadMediaVersions(repo *repository.Repository, userID string, state *cloudAgentRuntime, args cloudAgentCanvasStateReadArgs, services ...*Service) (any, error) {
	if err := runops.ValidateMediaVersionRead(args); err != nil {
		return nil, err
	}
	if state == nil {
		return nil, runops.ErrUnavailable
	}
	port, err := agentBusinessRead(firstService(services...), repo)
	if err != nil {
		return nil, err
	}
	raw, err := port.ReadMediaVersions(userID, state.RuntimeRunID, state.Request.CanvasID, args)
	if err != nil {
		return nil, err
	}
	var result struct {
		NodeID        string             `json:"nodeId"`
		MediaVersions mediaversions.Page `json:"mediaVersions"`
	}
	if err = json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	return map[string]any{"nodeId": result.NodeID, "mediaVersions": result.MediaVersions}, nil
}
