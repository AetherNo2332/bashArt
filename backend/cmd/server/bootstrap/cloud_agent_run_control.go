package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"
	"yingce/backend/internal/agent/checkpointpatch"
	agentinterjection "yingce/backend/internal/agent/interjection"
	"yingce/backend/internal/agent/runlife"
	runliestore "yingce/backend/internal/agent/runlife/store"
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
	return runlife.RetryConflict(cloudAgentInterjectionAttempts, func() error {
		return s.decideCloudAgentApproval(userID, id, approvalID, "", decision, reason, mediaSettings...)
	}, func(err error) bool { return errors.Is(err, repository.ErrCreationConflict) }, cpapp.CreationConflict("审批状态正在更新，请重试"))
}
func (s *Host) DecideCloudAgentOpApproval(userID, id, parentID, opID, decision, reason string) error {
	defer s.AgentOperationsRuntime.Wake()
	if parentID == "" || !plan.IsOpApprovalID(opID) {
		return kernel.BadAuthRequest("逐项审批必须绑定当前审批卡")
	}
	return runlife.RetryConflict(cloudAgentInterjectionAttempts, func() error {
		return s.decideCloudAgentApproval(userID, id, opID, parentID, decision, reason)
	}, func(err error) bool { return errors.Is(err, repository.ErrCreationConflict) }, cpapp.CreationConflict("审批状态正在更新，请重试"))
}
func (s *Host) decideCloudAgentApproval(userID, id, approvalID, parentID, decision, reason string, mediaSettings ...*CloudAgentMediaSettings) error {
	var settings *CloudAgentMediaSettings
	return runops.DecideApproval(runops.ApprovalDecisionScope{ApprovalID: approvalID, ParentID: parentID, Decision: decision, Reason: reason}, runops.ApprovalDecisionRun[cloudAgentRuntime]{
		ReleaseExpired: func() error { return s.repo.ReleaseExpiredCloudAgentResourceLeases(time.Now().UTC()) },
		Validate: func() error {
			var err error
			settings, err = runops.DecisionSettings(decision, reason, mediaSettings)
			return err
		},
		EnsureRun:    func() error { _, err := s.CloudAgentRun(userID, id); return err },
		Load:         func() (*model.CloudAgentExecution, error) { return s.repo.CloudAgent(userID, id) },
		Decode:       cloudAgentDecodeForExecution,
		IsOpApproval: plan.IsOpApprovalID,
		ParentApproval: func(state *cloudAgentRuntime) string {
			if state.Approval == nil {
				return ""
			}
			return state.Approval.ID
		},
		DecideOp: func(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
			return s.decideCanvasOpApproval(userID, id, approvalID, decision, reason, run, state)
		},
		Request: func(state *cloudAgentRuntime) runops.DecisionRequest {
			request := runops.DecisionRequest{ApprovalID: approvalID, Decision: decision, Reason: reason, HasSettings: settings != nil, Permitted: state.Approval != nil && cloudAgentCallPermitted(state, state.Approval.Call)}
			if settings != nil {
				request.SettingsHash = cpapp.CreationHash(settings)
			}
			return request
		},
		Commit: func(run *model.CloudAgentExecution, state *cloudAgentRuntime, request runops.DecisionRequest) error {
			s.StorageReservations().Lock()
			defer s.StorageReservations().Unlock()
			return s.repo.MutateCloudAgent(userID, id, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
				runtime, err := s.AgentMediaForStore(repo)
				if err != nil {
					return err
				}
				return runops.ApplyApprovalDecision(request, runops.DecisionCommit{
					Settings: func() error { return s.updateCloudAgentMediaApproval(runtime, run, state, *settings) },
					Read:     func() (json.RawMessage, error) { return json.Marshal(state) },
					Apply:    func(changes []checkpointpatch.Change) error { return cloudAgentApplyCheckpointChanges(state, changes) },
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
					Save: func() error { return cloudAgentSave(current, state) },
				})
			})
		},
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
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	request := runops.OpDecisionRequest{ID: approvalID, Decision: decision, Reason: reason, Permitted: state.Approval != nil && cloudAgentCallPermitted(state, state.Approval.Call)}
	return runops.ApplyOpDecision(runops.OpDecisionPort{
		Raw: raw, Status: run.Status, Request: request,
		Mutate: func(changes []checkpointpatch.Change, event json.RawMessage) error {
			s.StorageReservations().Lock()
			defer s.StorageReservations().Unlock()
			return s.repo.MutateCloudAgent(userID, id, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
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
		},
	})
}
func (s *Host) persistCloudAgentCancellation(userID, id string, run *model.CloudAgentExecution) error {
	return runliestore.PersistCancellation(runliestore.CancelPersist[cloudAgentRuntime]{
		Repo: s.repo, UserID: userID, RunID: id, Run: run,
		Decode: cloudAgentDecode,
		Apply: func(current *model.CloudAgentExecution, state *cloudAgentRuntime) {
			current.CanvasID, current.ActiveTaskID, current.MediaTaskID = state.Request.CanvasID, state.ActiveTaskID, cloudAgentPendingGenerationIndexID(state)
		},
		Event: func(current *model.CloudAgentExecution, state *cloudAgentRuntime) error {
			state.event(id, "run_cancelled", map[string]any{"source": "user_request", "activeTaskId": state.ActiveTaskID, "mediaTaskId": state.MediaTaskID, "text": "用户取消接口已接收请求，正在取消关联任务"})
			return cloudAgentSave(current, state)
		},
		Log:      log.Printf,
		Conflict: func(err error) bool { return errors.Is(err, repository.ErrCreationConflict) },
	})
}
func (s *Host) loadCloudAgentForCancel(userID, id string) (*model.CloudAgentExecution, error) {
	return runliestore.CancelLoader{Repo: s.repo, Operation: cloudAgentOperation, Ensure: func(userID, id string) error {
		_, err := s.CloudAgentRun(userID, id)
		return err
	}}.Load(userID, id)
}
func (s *Host) cloudAgentParentCanBeSuperseded(userID, parentID string) bool {
	return runliestore.ParentSupersede[cloudAgentRuntime]{
		Repo:         s.repo,
		Decode:       cloudAgentDecode,
		PolicyValid:  func(state cloudAgentRuntime) bool { return validateCloudAgentExecutionPolicy(&state) == nil },
		ActiveTaskID: func(state cloudAgentRuntime) string { return state.ActiveTaskID },
		TaskActive:   model.TaskStatusActive,
	}.CanSupersede(userID, parentID)
}

const (
	cloudAgentPermissionSource = "permission"
)

type cloudAgentPermissionChange = sessioncontrol.PermissionChange
type CloudAgentPermissionResult = sessioncontrol.PermissionResult

func cloudAgentValidPermissionMode(mode string) bool { return sessioncontrol.ValidPermission(mode) }
func cloudAgentStartPermissionMode(state *cloudAgentRuntime) string {
	if state == nil {
		return ""
	}
	return sessioncontrol.StartPermission(state.StartPermissionMode, state.Request.PermissionMode)
}
func cloudAgentCacheRequest(state *cloudAgentRuntime) CloudAgentRequest {
	return sessioncontrol.CacheRequest(state.Request, state.StartPermissionMode)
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
	if state == nil {
		return false
	}
	return runlife.DeliverInterjections(state.PendingInterjections, state.InterjectionIDs, drop, reason, runlife.InterjectionApply{
		Message: func(content, source string) {
			state.Canonical.Messages = append(state.Canonical.Messages, map[string]any{"role": "user", "content": content, cloudAgentContextSourceKey: source})
		},
		Event: func(event runlife.InterjectionEvent) {
			payload := map[string]any{"messageId": event.MessageID, "text": event.Text}
			if event.Dropped {
				payload["reason"] = event.Reason
			}
			state.event(runID, event.Kind, payload)
		},
		Recent: func(ids []string) { state.InterjectionIDs = ids },
		Clear:  func() { state.PendingInterjections = nil },
		ResetCompletion: func() {
			state.CompletionNudgeAttempt, state.CompletionNudges, state.CompletionNudgeFingerprint = 0, 0, ""
			state.Canonical.ToolChoice = "auto"
		},
	})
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
