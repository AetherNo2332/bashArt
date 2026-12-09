package app

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"log"
	"strings"
	"time"
	agentinterjection "yingce/backend/internal/agent/interjection"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessioncontrol"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/canvascommand/plan"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

func (s *Service) DecideCloudAgentApproval(userID, id, approvalID, decision, reason string, mediaSettings ...*CloudAgentMediaSettings) error {
	defer s.wakeAgentTools()
	for attempt := 0; attempt < cloudAgentInterjectionAttempts; attempt++ {
		err := s.decideCloudAgentApproval(userID, id, approvalID, "", decision, reason, mediaSettings...)
		if !errors.Is(err, repository.ErrCreationConflict) {
			return err
		}
	}
	return cpapp.CreationConflict("审批状态正在更新，请重试")
}
func (s *Service) DecideCloudAgentOpApproval(userID, id, parentID, opID, decision, reason string) error {
	defer s.wakeAgentTools()
	if parentID == "" || !plan.IsOpApprovalID(opID) {
		return kernel.BadAuthRequest("逐项审批必须绑定当前审批卡")
	}
	for attempt := 0; attempt < cloudAgentInterjectionAttempts; attempt++ {
		err := s.decideCloudAgentApproval(userID, id, opID, parentID, decision, reason)
		if !errors.Is(err, repository.ErrCreationConflict) {
			return err
		}
	}
	return cpapp.CreationConflict("审批状态正在更新，请重试")
}
func (s *Service) decideCloudAgentApproval(userID, id, approvalID, parentID, decision, reason string, mediaSettings ...*CloudAgentMediaSettings) error {
	if err := s.repo.ReleaseExpiredCloudAgentResourceLeases(time.Now().UTC()); err != nil {
		return err
	}
	settings, err := cloudAgentApprovalDecisionArgs(decision, reason, mediaSettings)
	if err != nil {
		return err
	}
	if _, err := s.CloudAgentRun(userID, id); err != nil {
		return err
	}
	run, err := s.repo.CloudAgent(userID, id)
	if err != nil {
		return err
	}
	state, err := cloudAgentDecodeForExecution(run)
	if err != nil {
		return err
	}
	if plan.IsOpApprovalID(approvalID) {
		if state.Approval == nil || parentID == "" || state.Approval.ID != parentID {
			return cpapp.CreationConflict("逐项审批所属卡片已过期")
		}
		return s.decideCanvasOpApproval(userID, id, approvalID, decision, reason, run, &state)
	}
	if previous, ok := state.Decisions[approvalID]; ok {
		if previous == decision && (settings == nil || state.DecisionSettings[approvalID] == cpapp.CreationHash(settings)) {
			return nil
		}
		return cpapp.CreationConflict("该审批已有不同决定")
	}
	if run.Status != "waiting_approval" || state.Approval == nil || state.Approval.ID != approvalID {
		return cpapp.CreationConflict("审批不存在或已过期")
	}
	if decision == "approve" && !cloudAgentCallPermitted(&state, state.Approval.Call) {
		return &kernel.AppError{Status: 409, Code: 409, Reason: kernel.ReasonAgentApprovalNotPermitted, Message: "当前执行权限不允许这次写入；请先切换权限后再批准，或拒绝本次操作"}
	}
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	return s.repo.MutateCloudAgent(userID, id, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		if settings != nil {
			if err := s.updateCloudAgentMediaApproval(repo, run, &state, *settings); err != nil {
				return err
			}
		}
		state.Approval.Decision = decision
		state.Approval.Reason = reason
		state.Decisions[approvalID] = decision
		if settings != nil {
			if state.DecisionSettings == nil {
				state.DecisionSettings = map[string]string{}
			}
			state.DecisionSettings[approvalID] = cpapp.CreationHash(settings)
		}
		if decision == "approve" && state.CanvasPlanState != nil {
			if err := requireCanvasPlanOpsDecided(state.CanvasPlanState); err != nil {
				return err
			}
		}
		if decision == "approve" && state.Approval.Prepared != nil {
			if state.DecisionPreparedHashes == nil {
				state.DecisionPreparedHashes = map[string]string{}
			}
			state.DecisionPreparedHashes[approvalID] = state.Approval.Prepared.Hash
		}
		if decision == "reject" {
			current.Status = "rejected"
			current.FailureMessage = ""
			state.Approval = nil
			state.MediaBatch = nil
			state.event(id, "approval_decided", map[string]any{
				"approvalId": approvalID,
				"decision":   decision,
				"reason":     reason,
				"text":       "已拒绝本次生成，草稿节点仍保留在画布中；未提交任务、未产生扣费。你可以继续编辑后重新申请。",
			})
			if err := repo.ReleaseCloudAgentResourceLeases(userID, approvalID); err != nil {
				return err
			}
			return cloudAgentSave(current, &state)
		}
		current.Status = "running"
		payload := map[string]any{"approvalId": approvalID, "decision": decision, "arguments": json.RawMessage(state.Approval.Call.Function.Arguments), "preview": state.Approval.Preview, "modelName": state.Approval.ModelName}
		if state.Approval.Prepared != nil {
			payload["preparedHash"] = state.Approval.Prepared.Hash
			payload["generationId"] = state.Approval.Prepared.GenerationID
		}
		state.event(id, "approval_decided", payload)
		return cloudAgentSave(current, &state)
	})
}
func (s *Service) CancelCloudAgent(ctx context.Context, userID, id string) error {
	run, err := s.loadCloudAgentForCancel(userID, id)
	if err != nil {
		return err
	}
	run, err = s.pauseAgentMessagesForStop(userID, run)
	if err != nil {
		return err
	}
	id = run.ID
	if run.Status == "completed" || ((run.Status == "failed" || run.Status == "cancelled") && !run.CleanupPending) {
		return nil
	}
	if run.Status != "failed" && run.Status != "cancelled" {
		if err := s.persistCloudAgentCancellation(userID, id, run); err != nil {
			return err
		}
	}
	if err := s.repo.DetachAgentGenerationBatchBySourceRun(userID, id); err != nil {
		log.Printf("[cloud-agent] detach generation batch for cancelled run %s: %v", id, err)
	}
	latest, err := s.repo.CloudAgent(userID, id)
	if err != nil {
		return err
	}
	if err := s.finishCloudAgentCleanup(ctx, latest); err != nil {
		if errors.Is(err, repository.ErrCreationConflict) {
			if current, readErr := s.repo.CloudAgent(userID, id); readErr == nil && current.Status == "cancelled" {
				return nil
			}
		}
		return err
	}
	return nil
}
func (s *Service) decideCanvasOpApproval(userID, id, approvalID, decision, reason string, run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	if decision != "approve" && decision != "reject" {
		return kernel.BadAuthRequest("无效审批决定")
	}
	planState := state.CanvasPlanState
	if planState == nil || run.Status != "waiting_approval" || state.Approval == nil ||
		state.Approval.Call.Function.Name != "canvas" || planState.PlanID != state.Approval.Call.ID {
		return cpapp.CreationConflict("该 op 审批不存在或已过期")
	}
	if decision == "approve" && !cloudAgentCallPermitted(state, state.Approval.Call) {
		return cpapp.CreationConflict("当前执行权限不允许这次写入")
	}
	if previous := planState.DecisionFor(approvalID); previous != "" {
		if previous == decision {
			return nil
		}
		return cpapp.CreationConflict("该 op 已有不同决定")
	}
	found := false
	for _, entry := range planState.Ops {
		if entry.ID == approvalID && entry.Status == plan.StatusPending {
			found = true
			break
		}
	}
	if !found {
		return cpapp.CreationConflict("该 op 审批不存在或已过期")
	}
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	return s.repo.MutateCloudAgent(userID, id, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		state.CanvasPlanState.Decide(approvalID, decision)
		for index := range state.Approval.Preview.Items {
			if state.Approval.Preview.Items[index].OpID == approvalID {
				state.Approval.Preview.Items[index].Decision = decision
			}
		}
		state.event(id, "approval_decided", map[string]any{
			"approvalId":       approvalID,
			"parentApprovalId": state.Approval.ID,
			"opId":             approvalID,
			"decision":         decision,
			"reason":           reason,
			"text":             "已逐项记录该 op 的审批决定",
		})
		return cloudAgentSave(current, state)
	})
}
func requireCanvasPlanOpsDecided(state *plan.PlanState) error {
	for _, entry := range state.Ops {
		if entry.Status == plan.StatusPending && entry.Decision == "" {
			return cpapp.CreationConflict("以下 op 尚未逐项决策：" + entry.ID)
		}
	}
	return nil
}
func cloudAgentApprovalDecisionArgs(decision, reason string, mediaSettings []*CloudAgentMediaSettings) (*CloudAgentMediaSettings, error) {
	var settings *CloudAgentMediaSettings
	if len(mediaSettings) > 1 {
		return nil, kernel.BadAuthRequest("只能提交一组生成参数")
	}
	if len(mediaSettings) == 1 {
		settings = mediaSettings[0]
	}
	if settings != nil && decision != "approve" {
		return nil, kernel.BadAuthRequest("仅批准生成时可修改生成参数")
	}
	if decision != "approve" && decision != "reject" {
		return nil, kernel.BadAuthRequest("无效审批决定")
	}
	if len(reason) > 2000 {
		return nil, kernel.BadAuthRequest("审批理由过长")
	}
	return settings, nil
}
func (s *Service) persistCloudAgentCancellation(userID, id string, run *model.CloudAgentExecution) error {
	state, decodeErr := cloudAgentDecode(run)
	err := s.repo.MutateCloudAgent(userID, id, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		firstCancellation := current.Status != "cancelled"
		current.Status = "cancelled"
		current.CleanupPending = true
		if decodeErr == nil {
			current.CanvasID, current.ActiveTaskID, current.MediaTaskID = state.Request.CanvasID, state.ActiveTaskID, cloudAgentPendingGenerationIndexID(&state)
			if firstCancellation {
				state.event(id, "run_cancelled", map[string]any{"source": "user_request", "activeTaskId": state.ActiveTaskID, "mediaTaskId": state.MediaTaskID, "text": "用户取消接口已接收请求，正在取消关联任务"})
				if saveErr := cloudAgentSave(current, &state); saveErr != nil {
					log.Printf("[cloud-agent] cancellation event unavailable for run %s: checkpoint rejected", id)
				}
			}
		} else {
			log.Printf("[cloud-agent] cancellation event unavailable for run %s: invalid transcript", id)
		}
		return nil
	})
	if err != nil {
		if !errors.Is(err, repository.ErrCreationConflict) {
			return err
		}
		current, readErr := s.repo.CloudAgent(userID, id)
		if readErr != nil {
			return readErr
		}
		if current.Status != "cancelled" {
			return err
		}
	}
	return nil
}
func (s *Service) loadCloudAgentForCancel(userID, id string) (*model.CloudAgentExecution, error) {
	run, err := s.repo.CloudAgent(userID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		task, taskErr := s.repo.TaskForUser(userID, id)
		if errors.Is(taskErr, gorm.ErrRecordNotFound) {
			return nil, kernel.NotFound("Agent 运行不存在")
		}
		if taskErr != nil {
			return nil, taskErr
		}
		if task.Operation != cloudAgentOperation {
			return nil, kernel.NotFound("Agent 运行不存在")
		}
		if _, err = s.CloudAgentRun(userID, id); err != nil {
			return nil, err
		}
		run, err = s.repo.CloudAgent(userID, id)
	}
	return run, err
}
func (s *Service) cloudAgentParentCanBeSuperseded(userID, parentID string) bool {
	execution, err := s.repo.CloudAgent(userID, parentID)
	if err != nil {
		return false
	}
	state, err := cloudAgentDecode(execution)
	if err != nil {
		return false
	}
	if validateCloudAgentExecutionPolicy(&state) == nil {
		return false
	}
	if strings.TrimSpace(state.ActiveTaskID) == "" {
		return true
	}
	task, err := s.repo.TaskForUser(userID, state.ActiveTaskID)
	if err != nil {
		return true
	}
	return !model.TaskStatusActive(task.Status)
}

const (
	cloudAgentPermissionSource        = "permission"
	cloudAgentPermissionHistoryMemory = 32
)

type cloudAgentPermissionChange = sessioncontrol.PermissionChange
type CloudAgentPermissionResult = sessioncontrol.PermissionResult

func cloudAgentValidPermissionMode(mode string) bool { return sessioncontrol.ValidPermission(mode) }
func cloudAgentPermissionLabel(mode string) string   { return sessioncontrol.PermissionLabel(mode) }
func cloudAgentPermissionNoticeText(from, to string) string {
	return sessioncontrol.NoticeText(from, to)
}
func cloudAgentStartPermissionMode(state *cloudAgentRuntime) string {
	if state == nil {
		return ""
	}
	return sessioncontrol.StartPermission(state.StartPermissionMode, state.Request.PermissionMode)
}
func cloudAgentCacheRequest(state *cloudAgentRuntime) CloudAgentRequest {
	return sessioncontrol.CacheRequest(state.Request, state.StartPermissionMode)
}
func cloudAgentPermissionRequestSeen(state *cloudAgentRuntime, requestID string) bool {
	return sessioncontrol.PermissionRequestSeen(state.PermissionChanges, requestID)
}
func cloudAgentQueuePermissionNotice(state *cloudAgentRuntime, from, to, requestID string) {
	state.PendingInterjections = sessioncontrol.QueuePermissionNotice(state.PendingInterjections, from, to, requestID)
}
func (s *Service) ChangeCloudAgentPermission(userID, id, mode, requestID string) (*CloudAgentPermissionResult, error) {
	if s == nil {
		return nil, sessioncontrol.ErrUnavailable
	}
	return sessioncontrol.ChangePermission(s.AgentSessionControl, userID, id, mode, requestID)
}

const (
	cloudAgentInterjectionMaxRunes = agentinterjection.MaxRunes
	cloudAgentInterjectionIDMemory = agentinterjection.IDMemory
	cloudAgentInterjectionAttempts = 4
)

type cloudAgentInterjection = agentinterjection.Item

func cloudAgentInterjectionContent(item cloudAgentInterjection) string {
	return sessioncontrol.InterjectionContent(item)
}
func cloudAgentInterjectionSource(item cloudAgentInterjection) string {
	return sessioncontrol.InterjectionSource(item)
}
func cloudAgentAcceptsInterjection(status string) bool {
	return agentinterjection.Accepting(status)
}
func cloudAgentInterjectionConflict(reason kernel.ErrorReason, message string) error {
	return &kernel.AppError{Status: 409, Code: 409, Reason: reason, Message: message, Retryable: reason == kernel.ReasonAgentRunStateBusy}
}
func cloudAgentInterjectionSeen(state *cloudAgentRuntime, messageID string) bool {
	if state == nil {
		return false
	}
	return agentinterjection.Seen(state.PendingInterjections, state.InterjectionIDs, messageID)
}
func cloudAgentRememberInterjectionID(state *cloudAgentRuntime, messageID string) {
	if state == nil {
		return
	}
	state.InterjectionIDs = agentinterjection.Remember(state.InterjectionIDs, messageID)
}
func (s *Service) InterjectCloudAgent(userID, id, messageID, text string) (int, error) {
	if s == nil {
		return 0, sessioncontrol.ErrUnavailable
	}
	return sessioncontrol.Interject(s.AgentSessionControl, userID, id, messageID, text)
}
func cloudAgentDrainInterjections(runID string, state *cloudAgentRuntime) bool {
	return cloudAgentApplyInterjectionDelivery(runID, state, false, "")
}
func cloudAgentDropInterjections(runID, reason string, state *cloudAgentRuntime) bool {
	return cloudAgentApplyInterjectionDelivery(runID, state, true, reason)
}
func cloudAgentStepBudgetExhausted(state *cloudAgentRuntime) bool {
	if state == nil {
		return true
	}
	return sessioncontrol.StepBudgetExhausted(agentruntime.CallLimits(state.callLimits()), state.Request, state.Step)
}
func cloudAgentApplyInterjectionDelivery(runID string, state *cloudAgentRuntime, drop bool, reason string) bool {
	if state == nil || len(state.PendingInterjections) == 0 {
		return false
	}
	delivery := sessioncontrol.Deliver(state.PendingInterjections, state.InterjectionIDs, drop, reason)
	for index, event := range delivery.Events {
		if !drop {
			message := delivery.Messages[index]
			state.Canonical.Messages = append(state.Canonical.Messages, map[string]any{"role": "user", "content": message.Content, cloudAgentContextSourceKey: message.Source})
		}
		payload := map[string]any{"messageId": event.MessageID, "text": event.Text}
		if event.Dropped {
			payload["reason"] = event.Reason
		}
		state.event(runID, event.Kind, payload)
	}
	state.InterjectionIDs = delivery.RecentIDs
	state.PendingInterjections = nil
	if delivery.ResetCompletion {
		state.CompletionNudgeAttempt, state.CompletionNudges, state.CompletionNudgeFingerprint = 0, 0, ""
		state.Canonical.ToolChoice = "auto"
	}
	return true
}

func agentMediaLibrary(s *Service, tx *repository.Repository) (runops.MediaLibrary, error) {
	if s == nil || tx == nil || s.AgentCanvasMediaLibraryForStore == nil {
		return nil, runops.ErrUnavailable
	}
	owner, err := s.AgentCanvasMediaLibraryForStore(tx)
	if err != nil {
		return nil, err
	}
	if owner == nil {
		return nil, runops.ErrUnavailable
	}
	return owner, nil
}
func (s *Service) applyCloudAgentAssetBinding(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, _ platform.RuntimePolicySetting, recorder cloudAgentMutationRecorder, isolated ...bool) (any, error) {
	owner, err := agentMediaLibrary(s, repo)
	if err != nil {
		return nil, err
	}
	result, err := owner.BindAsset(userID, canvasID, call, len(isolated) > 0 && isolated[0])
	return agentMediaLibraryResult(repo, result, err, recorder)
}
func applyCloudAgentCharacterCreate(s *Service, repo *repository.Repository, userID, canvasID string, call cloudAgentCall, _ platform.RuntimePolicySetting, recorders ...cloudAgentMutationRecorder) (any, error) {
	owner, err := agentMediaLibrary(s, repo)
	if err != nil {
		return nil, err
	}
	result, err := owner.CreateCharacter(userID, canvasID, call)
	var recorder cloudAgentMutationRecorder
	if len(recorders) > 0 {
		recorder = recorders[0]
	}
	return agentMediaLibraryResult(repo, result, err, recorder)
}
func agentMediaLibraryResult(repo *repository.Repository, result runops.MediaLibraryWrite, err error, recorder cloudAgentMutationRecorder) (any, error) {
	if err != nil {
		return nil, err
	}
	for _, event := range result.Mutations {
		if recorder != nil {
			if err := recorder(repo, event); err != nil {
				return nil, err
			}
		}
	}
	return canvasRuleResult(result.Result, nil)
}
func (s *Service) applyCloudAgentDirectorMutation(repo *repository.Repository, userID, canvasID, runID string, call cloudAgentCall, _ platform.RuntimePolicySetting, recorder cloudAgentMutationRecorder) (*cloudAgentDirectorPlan, any, error) {
	owner, err := agentDirectorCanvas(s, repo)
	if err != nil {
		return nil, nil, err
	}
	plan, raw, events, err := owner.Apply(userID, canvasID, runID, call)
	if err != nil {
		return nil, nil, err
	}
	for _, event := range events {
		if recorder != nil {
			if err := recorder(repo, event); err != nil {
				return nil, nil, err
			}
		}
	}
	value, err := canvasRuleResult(raw, nil)
	return plan, value, err
}

func cloudAgentReadMediaAssets(s *Service, repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	owner, err := agentMediaLibrary(s, repo)
	if err != nil {
		return nil, err
	}
	scope := canvasruntime.MediaAssetScope{}
	if state != nil {
		scope.CanvasID = state.Request.CanvasID
		scope.Isolated = state.Context != nil
	}
	return canvasRuleResult(owner.ListAssets(userID, scope, call))
}

func cloudAgentReadDirector(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Service) (any, error) {
	if state == nil || cloudAgentWriteCall(call) {
		return nil, kernel.BadAuthRequest("director 写操作不能走只读通道")
	}
	owner, err := agentDirectorCanvas(firstService(services...), repo)
	if err != nil {
		return nil, err
	}
	return canvasRuleResult(owner.Read(userID, state.Request.CanvasID, call))
}

// Shared checkpoint/wire adapters; domain decisions execute through injected owners.
func (s *Service) UndoCloudAgentRun(userID, runID, reason string) (*CloudAgentUndoResult, error) {
	if s == nil {
		return nil, runops.ErrUnavailable
	}
	return runops.UndoRunCanvas(s.AgentCanvasUndo, userID, runID, reason)
}

func (s *Service) RecordAgentCanvasUndo(row *model.CloudAgentExecution, event json.RawMessage) error {
	if s == nil || row == nil {
		return runops.ErrUnavailable
	}
	state, err := cloudAgentDecode(row)
	if err != nil {
		return err
	}
	var payload map[string]any
	if err = json.Unmarshal(event, &payload); err != nil {
		return err
	}
	state.event(row.ID, "canvas_undone", payload)
	return cloudAgentSave(row, &state)
}

// Shared checkpoint and wire conversion; rules and IO execute in their owners.
type cloudAgentPendingDirectorBinding struct{ service *Service }

func (h cloudAgentPendingDirectorBinding) AuthorizeDirectorBinding(userID, canvasID, definitionID string) error {
	if h.service == nil {
		return runops.ErrUnavailable
	}
	_, err := h.service.agentConversationBinding(userID, AgentConversationSelector{Scope: AgentBusinessScope{Type: "canvas", ID: canvasID}, AgentDefinitionID: definitionID})
	return err
}
func (s *Service) PendingCloudAgentDirectorPreviews(userID string) (*CloudAgentPendingDirectorPreviewPage, error) {
	if s == nil {
		return nil, runops.ErrUnavailable
	}
	page, err := runops.PendingDirectorPreviews(s.AgentCanvasDirectorRuns, cloudAgentPendingDirectorBinding{s}, userID, time.Now())
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(page)
	if err != nil {
		return nil, err
	}
	var result CloudAgentPendingDirectorPreviewPage
	err = json.Unmarshal(raw, &result)
	return &result, err
}
