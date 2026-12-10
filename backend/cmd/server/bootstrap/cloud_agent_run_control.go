package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"log"
	"strings"
	"time"
	"yingce/backend/internal/agent/checkpointpatch"
	agentinterjection "yingce/backend/internal/agent/interjection"
	"yingce/backend/internal/agent/runlife"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessioncontrol"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/canvascommand/plan"
	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
)

func (s *Host) DecideCloudAgentApproval(userID, id, approvalID, decision, reason string, mediaSettings ...*CloudAgentMediaSettings) error {
	defer s.AgentOperationsRuntime.Wake()
	for attempt := 0; attempt < cloudAgentInterjectionAttempts; attempt++ {
		err := s.decideCloudAgentApproval(userID, id, approvalID, "", decision, reason, mediaSettings...)
		if !errors.Is(err, repository.ErrCreationConflict) {
			return err
		}
	}
	return cpapp.CreationConflict("审批状态正在更新，请重试")
}
func (s *Host) DecideCloudAgentOpApproval(userID, id, parentID, opID, decision, reason string) error {
	defer s.AgentOperationsRuntime.Wake()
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
func (s *Host) decideCloudAgentApproval(userID, id, approvalID, parentID, decision, reason string, mediaSettings ...*CloudAgentMediaSettings) error {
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
	request := runops.DecisionRequest{ApprovalID: approvalID, Decision: decision, Reason: reason, HasSettings: settings != nil, Permitted: state.Approval != nil && cloudAgentCallPermitted(&state, state.Approval.Call)}
	if settings != nil {
		request.SettingsHash = cpapp.CreationHash(settings)
	}
	raw, err := json.Marshal(&state)
	if err != nil {
		return err
	}
	replay, err := runops.ValidateApprovalDecision(raw, run.Status, request)
	if err != nil || replay {
		return err
	}
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	return s.repo.MutateCloudAgent(userID, id, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		runtime, err := s.AgentMediaForStore(repo)
		if err != nil {
			return err
		}
		return runops.ApplyApprovalDecision(request, runops.DecisionCommit{
			Settings: func() error { return s.updateCloudAgentMediaApproval(runtime, run, &state, *settings) },
			Read:     func() (json.RawMessage, error) { return json.Marshal(&state) },
			Apply:    func(changes []checkpointpatch.Change) error { return cloudAgentApplyCheckpointChanges(&state, changes) },
			Status: func(status string) {
				current.Status = status
				if status == "rejected" {
					current.FailureMessage = ""
				}
			},
			Release: func(id string) error { return repo.ReleaseCloudAgentResourceLeases(userID, id) },
			Event: func(raw json.RawMessage) error {
				var payload map[string]any
				if err := json.Unmarshal(raw, &payload); err != nil {
					return err
				}
				state.event(id, "approval_decided", payload)
				return nil
			},
			Save: func() error { return cloudAgentSave(current, &state) },
		})
	})
}
func (s *Host) CancelCloudAgent(ctx context.Context, userID, id string) error {
	return runlife.Cancel(ctx, runlife.Cancellation[*model.CloudAgentExecution]{
		Load: func() (*model.CloudAgentExecution, error) { return s.loadCloudAgentForCancel(userID, id) },
		PauseMessages: func(run *model.CloudAgentExecution) (*model.CloudAgentExecution, error) {
			return s.AgentMessageRuntime.PauseForStop(userID, run)
		},
		View: func(run *model.CloudAgentExecution) runlife.StopView {
			return runlife.StopView{ID: run.ID, Status: run.Status, CleanupPending: run.CleanupPending}
		},
		Persist: func(run *model.CloudAgentExecution) error {
			return s.persistCloudAgentCancellation(userID, run.ID, run)
		},
		Detach: func(id string) error { return s.repo.DetachAgentGenerationBatchBySourceRun(userID, id) },
		LogDetach: func(id string, err error) {
			log.Printf("[cloud-agent] detach generation batch for cancelled run %s: %v", id, err)
		},
		Refresh:  func(id string) (*model.CloudAgentExecution, error) { return s.repo.CloudAgent(userID, id) },
		Cleanup:  s.finishCloudAgentCleanup,
		Conflict: func(err error) bool { return errors.Is(err, repository.ErrCreationConflict) },
	})
}
func (s *Host) decideCanvasOpApproval(userID, id, approvalID, decision, reason string, run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	request := runops.OpDecisionRequest{ID: approvalID, Decision: decision, Reason: reason, Permitted: state.Approval != nil && cloudAgentCallPermitted(state, state.Approval.Call)}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	replay, err := runops.ValidateOpDecision(raw, run.Status, request)
	if err != nil || replay {
		return err
	}
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	return s.repo.MutateCloudAgent(userID, id, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		changes, event, err := runops.OpDecisionChanges(raw, request)
		if err != nil {
			return err
		}
		if err := cloudAgentApplyCheckpointChanges(state, changes); err != nil {
			return err
		}
		var payload map[string]any
		if err := json.Unmarshal(event, &payload); err != nil {
			return err
		}
		state.event(id, "approval_decided", payload)
		return cloudAgentSave(current, state)
	})
}
func requireCanvasPlanOpsDecided(state *plan.PlanState) error {
	return runops.RequirePlanDecisions(state)
}
func cloudAgentApprovalDecisionArgs(decision, reason string, mediaSettings []*CloudAgentMediaSettings) (*CloudAgentMediaSettings, error) {
	var settings *CloudAgentMediaSettings
	if len(mediaSettings) == 1 {
		settings = mediaSettings[0]
	}
	if err := runops.ValidateDecisionArguments(decision, reason, len(mediaSettings), settings != nil); err != nil {
		return nil, err
	}
	return settings, nil
}
func (s *Host) persistCloudAgentCancellation(userID, id string, run *model.CloudAgentExecution) error {
	state, decodeErr := cloudAgentDecode(run)
	return runlife.PersistCancellation(func() error {
		return s.repo.MutateCloudAgent(userID, id, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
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
	}, func() (*model.CloudAgentExecution, error) { return s.repo.CloudAgent(userID, id) }, func(current *model.CloudAgentExecution) bool { return current.Status == "cancelled" }, func(err error) bool { return errors.Is(err, repository.ErrCreationConflict) })
}
func (s *Host) loadCloudAgentForCancel(userID, id string) (*model.CloudAgentExecution, error) {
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
func (s *Host) cloudAgentParentCanBeSuperseded(userID, parentID string) bool {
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
func (s *Host) ChangeCloudAgentPermission(userID, id, mode, requestID string) (*CloudAgentPermissionResult, error) {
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
func (s *Host) InterjectCloudAgent(userID, id, messageID, text string) (int, error) {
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
func agentMediaLibrary(s *Host, tx *repository.Repository) (runops.MediaLibrary, error) {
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
func (s *Host) applyCloudAgentAssetBinding(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, _ platform.RuntimePolicySetting, recorder canvasruntime.MutationRecorder, isolated ...bool) (any, error) {
	owner, err := agentMediaLibrary(s, repo)
	if err != nil {
		if errors.Is(err, runops.ErrUnavailable) {
			return nil, projectapp.ErrUnavailable
		}
		return nil, err
	}
	result, err := owner.BindAsset(userID, canvasID, call, len(isolated) > 0 && isolated[0])
	return agentMediaLibraryResult(repo, result, err, recorder)
}
func applyCloudAgentCharacterCreate(s *Host, repo *repository.Repository, userID, canvasID string, call cloudAgentCall, _ platform.RuntimePolicySetting, recorders ...canvasruntime.MutationRecorder) (any, error) {
	owner, err := agentMediaLibrary(s, repo)
	if err != nil {
		if errors.Is(err, runops.ErrUnavailable) {
			return nil, projectapp.ErrUnavailable
		}
		return nil, err
	}
	result, err := owner.CreateCharacter(userID, canvasID, call)
	var recorder canvasruntime.MutationRecorder
	if len(recorders) > 0 {
		recorder = recorders[0]
	}
	return agentMediaLibraryResult(repo, result, err, recorder)
}
func agentMediaLibraryResult(repo *repository.Repository, result runops.MediaLibraryWrite, err error, recorder canvasruntime.MutationRecorder) (any, error) {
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
func (s *Host) applyCloudAgentDirectorMutation(repo *repository.Repository, userID, canvasID, runID string, call cloudAgentCall, _ platform.RuntimePolicySetting, recorder canvasruntime.MutationRecorder) (*canvasruntime.DirectorPlanSnapshot, any, error) {
	if s == nil {
		return nil, nil, fmt.Errorf("director host unavailable: %w", runops.ErrUnavailable)
	}
	if repo == nil {
		return nil, nil, fmt.Errorf("director transaction unavailable: %w", runops.ErrUnavailable)
	}
	if s.AgentCanvasDirectorForStore == nil {
		return nil, nil, fmt.Errorf("director store binding unavailable: %w", runops.ErrUnavailable)
	}
	owner, err := s.AgentCanvasDirectorForStore(repo)
	if err != nil {
		return nil, nil, err
	}
	if owner == nil {
		return nil, nil, fmt.Errorf("director canvas unavailable: %w", runops.ErrUnavailable)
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
func cloudAgentReadMediaAssets(s *Host, repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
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
func cloudAgentReadDirector(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Host) (any, error) {
	if state == nil || canvasruntime.WriteCall(call) {
		return nil, kernel.BadAuthRequest("director 写操作不能走只读通道")
	}
	svc := firstService(services...)
	if svc == nil {
		return nil, fmt.Errorf("director host unavailable: %w", runops.ErrUnavailable)
	}
	if repo == nil {
		return nil, fmt.Errorf("director transaction unavailable: %w", runops.ErrUnavailable)
	}
	if svc.AgentCanvasDirectorForStore == nil {
		return nil, fmt.Errorf("director store binding unavailable: %w", runops.ErrUnavailable)
	}
	owner, err := svc.AgentCanvasDirectorForStore(repo)
	if err != nil {
		return nil, err
	}
	if owner == nil {
		return nil, fmt.Errorf("director canvas unavailable: %w", runops.ErrUnavailable)
	}
	return canvasRuleResult(owner.Read(userID, state.Request.CanvasID, call))
}

// Shared checkpoint/wire adapters; domain decisions execute through injected owners.
func (s *Host) UndoCloudAgentRun(userID, runID, reason string) (*runops.UndoResult, error) {
	if s == nil {
		return nil, runops.ErrUnavailable
	}
	return runops.UndoRunCanvas(s.AgentCanvasUndo, userID, runID, reason)
}
func (s *Host) RecordAgentCanvasUndo(row *model.CloudAgentExecution, event json.RawMessage) error {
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
type cloudAgentPendingDirectorBinding struct{ service *Host }

func (h cloudAgentPendingDirectorBinding) AuthorizeDirectorBinding(userID, canvasID, definitionID string) error {
	if h.service == nil {
		return runops.ErrUnavailable
	}
	_, err := h.service.agentConversationBinding(userID, AgentConversationSelector{Scope: AgentBusinessScope{Type: "canvas", ID: canvasID}, AgentDefinitionID: definitionID})
	return err
}
func (s *Host) PendingCloudAgentDirectorPreviews(userID string) (*CloudAgentPendingDirectorPreviewPage, error) {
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

const (
	defaultCloudAgentContextWindowTokens = agentruntime.DefaultContextWindowTokens
	defaultCloudAgentMaxOutputTokens     = agentruntime.DefaultMaxOutputTokens
)

type cloudAgentContextBudget = agentruntime.ContextBudget

var defaultCloudAgentContextBudget = agentruntime.DefaultBudget
var cloudAgentContextBudgetFor = agentruntime.BudgetFor

func cloudAgentCallLimitsForPolicy(policy platform.RuntimeTaskPolicy) cloudAgentCallLimits {
	return cloudAgentCallLimits{
		ToolCallsPerStep:     policy.AgentMaxToolCallsPerStep,
		ReadCallsPerRun:      policy.AgentMaxReadToolCallsPerRun,
		StepsPerRun:          policy.AgentMaxStepsPerRun,
		MutationCallsPerStep: 1,
	}
}

func cloudAgentMediaOperation(mode string, refs map[string]any) string {
	return cp.DeriveOperation(cp.Capability(mode), "", cp.ReferencesFromTaskInput(refs))
}
