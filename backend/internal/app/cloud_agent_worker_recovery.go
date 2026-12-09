package app

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

type PiWorkerRecoveryRequest struct {
	Revision     int64  `json:"revision"`
	Class        string `json:"class"`
	Operation    string `json:"operation"`
	TaskID       string `json:"taskId,omitempty"`
	CallID       string `json:"callId,omitempty"`
	HTTPStatus   int    `json:"httpStatus,omitempty"`
	RetryAfterMS int64  `json:"retryAfterMs,omitempty"`
}
type PiWorkerRecoveryView struct {
	Status         string     `json:"status"`
	Attempts       int        `json:"attempts"`
	NextRecoveryAt *time.Time `json:"nextRecoveryAt,omitempty"`
}

func workerRecoveryView(run *model.CloudAgentExecution) *PiWorkerRecoveryView {
	return &PiWorkerRecoveryView{run.RecoveryStatus, run.RecoveryAttempts, run.NextRecoveryAt}
}

func recoveryBusinessIdentity(taskID, callID string) string {
	if callID != "" {
		return "call:" + callID
	}
	if taskID != "" {
		return "task:" + taskID
	}
	return "run"
}

// Upgrade valid legacy checkpoints through the existing transcript writer.
// Damaged checkpoints still use the control-only terminal path.
func (s *Service) mutatePiControl(userID, runID string, revision int64, fn func(*model.CloudAgentExecution, *repository.Repository) error) error {
	row, err := s.repo.CloudAgentControlRow(userID, runID)
	if err != nil {
		return err
	}
	_, legacyDecodeErr := cloudAgentDecode(row)
	if row.CheckpointVersion < model.CloudAgentCheckpointVersion && legacyDecodeErr == nil {
		return s.repo.MutateCloudAgent(userID, runID, revision, func(run *model.CloudAgentExecution, repo *repository.Repository) error {
			state, err := cloudAgentDecode(run)
			if err != nil {
				return err
			}
			if err = cloudAgentSave(run, &state); err != nil {
				return err
			}
			return fn(run, repo)
		})
	}
	return s.repo.MutateCloudAgentControl(userID, runID, revision, fn)
}
func appendWorkerEvent(run *model.CloudAgentExecution, kind string, payload map[string]any) error {
	sequence := run.EventCount + 1
	event := CloudAgentEvent{EventID: fmt.Sprintf("%s:%d", run.ID, sequence), RunID: run.ID, Seq: sequence, Type: kind, Payload: payload, CreatedAt: time.Now().UTC()}
	body, err := json.Marshal(event)
	if err != nil {
		return err
	}
	run.Journal = append(run.Journal, model.CloudAgentEventRecord{RunID: run.ID, UserID: run.UserID, Sequence: sequence, EventJSON: string(body), CreatedAt: event.CreatedAt})
	run.EventCount = sequence
	return nil
}
func failWorkerRecovery(run *model.CloudAgentExecution, reason, message string) error {
	run.Status = "failed"
	run.CleanupPending = true
	run.FailureMessage = message
	run.RecoveryStatus = "exhausted"
	run.NextRecoveryAt = nil
	if reason == "pi_worker_result_unknown" {
		run.RecoveryStatus = "needs_review"
	}
	if err := appendWorkerEvent(run, "worker_recovery_exhausted", map[string]any{"reason": reason, "attempts": run.RecoveryAttempts}); err != nil {
		return err
	}
	return appendWorkerEvent(run, "run_failed", map[string]any{"text": message, "reason": reason})
}

func (s *Service) PiWorkerRecovery(userID, runID, owner string, input PiWorkerRecoveryRequest) (*PiWorkerRecoveryView, error) {
	if err := validatePiWorkerRecoveryRequest(input); err != nil {
		return nil, err
	}
	worker, epoch, hasEpoch, err := parsePiAgentLeaseOwner(owner)
	if err != nil || !hasEpoch {
		return nil, kernel.AgentLeaseLost("恢复上报必须携带租约 epoch")
	}
	run, err := s.repo.CloudAgentControlRow(userID, runID)
	if err != nil {
		return nil, err
	}
	session, err := s.repo.CloudAgentPiLease(userID, kernel.FirstNonEmpty(run.ConversationID, run.ID))
	if err != nil || session.LeaseEpoch != epoch || run.LeaseOwner != worker || run.Engine != "pi" {
		return nil, kernel.AgentLeaseLost("恢复上报租约已失效")
	}
	identity := strings.Join([]string{input.Operation, input.TaskID, input.CallID}, ":")
	if run.RecoveryLastEpoch == epoch && run.RecoveryOperationID == identity && run.RecoveryClass == input.Class {
		return workerRecoveryView(run), nil
	}
	if cloudAgentRunTerminal(run.Status) {
		return workerRecoveryView(run), nil
	}
	if _, err = s.piAgentLeaseRow(userID, runID, owner, false); err != nil {
		return nil, err
	}
	if run.Revision != input.Revision {
		return nil, kernel.NewAppError(409, "恢复上报 revision 已变化，请重新读取")
	}
	if err := s.piWorkerRecoveryStepMatches(userID, runID, run, input); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	err = s.mutatePiControl(userID, runID, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		return piRecordWorkerRecovery(current, repo, input, worker, epoch, identity, now)
	})
	if err != nil {
		return nil, err
	}
	run, err = s.repo.CloudAgentControlRow(userID, runID)
	if err != nil {
		return nil, err
	}
	return workerRecoveryView(run), nil
}

func validatePiWorkerRecoveryRequest(input PiWorkerRecoveryRequest) error {
	switch input.Class {
	case "network", "http_5xx", "timeout", "rate_limited", "conflict", "result_unknown":
	default:
		return kernel.BadAuthRequest("未知 worker 恢复分类")
	}
	switch input.Operation {
	case "snapshot", "control", "checkpoint", "model", "tool", "phase", "renew", "compaction":
	default:
		return kernel.BadAuthRequest("未知 worker 恢复操作")
	}
	if input.Revision < 1 || input.RetryAfterMS < 0 || input.RetryAfterMS > 24*60*60*1000 || len(input.TaskID) > 80 || len(input.CallID) > 160 {
		return kernel.BadAuthRequest("无效 worker 恢复参数")
	}
	return nil
}

// piWorkerRecoveryStepMatches checks that a reported task or call belongs to
// the run's current step before any recovery is recorded.
func (s *Service) piWorkerRecoveryStepMatches(userID, runID string, run *model.CloudAgentExecution, input PiWorkerRecoveryRequest) error {
	if input.TaskID != "" && input.TaskID != run.ActiveTaskID {
		hydrated, readErr := s.repo.CloudAgent(userID, runID)
		if readErr != nil {
			return readErr
		}
		state, decodeErr := cloudAgentDecode(hydrated)
		if decodeErr != nil || input.TaskID != state.LastStepTaskID {
			return kernel.BadAuthRequest("恢复任务与本轮步骤不匹配")
		}
	}
	if input.CallID != "" {
		hydrated, readErr := s.repo.CloudAgent(userID, runID)
		if readErr != nil {
			return readErr
		}
		state, decodeErr := cloudAgentDecode(hydrated)
		if decodeErr != nil || state.CallIndex >= len(state.Calls) || state.Calls[state.CallIndex].ID != input.CallID {
			return kernel.BadAuthRequest("恢复调用与本轮步骤不匹配")
		}
	}
	return nil
}

// piRecordWorkerRecovery runs inside the control transaction: it counts the
// attempt per business operation, then fails the run or schedules a retry.
func piRecordWorkerRecovery(current *model.CloudAgentExecution, repo *repository.Repository, input PiWorkerRecoveryRequest, worker string, epoch int64, identity string, now time.Time) error {
	if current.LeaseOwner != worker {
		return kernel.AgentLeaseLost("恢复上报租约已失效")
	}
	budgets := map[string]int{}
	if current.RecoveryOperationBudgets != "" {
		if err := json.Unmarshal([]byte(current.RecoveryOperationBudgets), &budgets); err != nil {
			return err
		}
	}
	if budgets == nil {
		budgets = map[string]int{}
	}
	business := recoveryBusinessIdentity(input.TaskID, input.CallID)
	// Preserve counters recorded before the per-operation ledger was added.
	if previous := recoveryBusinessIdentity(current.RecoveryTaskID, current.RecoveryCallID); current.RecoveryOperationID != "" && budgets[previous] < current.RecoveryOperationAttempts {
		budgets[previous] = current.RecoveryOperationAttempts
	}
	budgets[business]++
	body, err := json.Marshal(budgets)
	if err != nil {
		return err
	}
	current.RecoveryOperationBudgets = string(body)
	current.RecoveryAttempts++
	current.RecoveryOperationAttempts = budgets[business]
	current.RecoveryLastEpoch = epoch
	current.RecoveryOperationID = identity
	current.RecoveryTaskID = input.TaskID
	current.RecoveryCallID = input.CallID
	current.RecoveryClass = input.Class
	current.LastErrorReason = input.Class
	if current.RecoveryStartedAt == nil {
		current.RecoveryStartedAt = &now
	}
	if input.Class == "result_unknown" {
		return failWorkerRecovery(current, "pi_worker_result_unknown", "本轮操作结果无法确认，已停止，请核对原任务结果后重试")
	}
	if current.WorkerRecoveryExhausted(now) {
		return failWorkerRecovery(current, "pi_worker_recovery_exhausted", "Pi worker 恢复次数或时间已耗尽，本轮已停止，请重试")
	}
	return piScheduleWorkerRecovery(current, repo, input, worker, epoch, now)
}

// piScheduleWorkerRecovery picks the backoff (honoring the worker's
// Retry-After) and moves the lease to the next recovery time.
func piScheduleWorkerRecovery(current *model.CloudAgentExecution, repo *repository.Repository, input PiWorkerRecoveryRequest, worker string, epoch int64, now time.Time) error {
	delay := time.Second * time.Duration(1<<min(current.RecoveryAttempts-1, 4))
	delay += time.Duration(rand.Int64N(int64(delay)/4 + 1))
	delay = min(delay, 30*time.Second)
	delay = max(delay, time.Duration(input.RetryAfterMS)*time.Millisecond)
	next := now.Add(delay)
	if !next.Before(current.RecoveryStartedAt.Add(model.AgentWorkerRecoveryWindow)) {
		return failWorkerRecovery(current, "pi_worker_recovery_exhausted", "等待恢复超过本轮恢复期限，已停止，请重试")
	}
	if err := repo.SetPiRecoveryLease(current, worker, epoch, next); err != nil {
		return err
	}
	current.NextRecoveryAt = &next
	current.LeaseExpiresAt = &next
	current.RecoveryStatus = "scheduled"
	current.RuntimePhase = "waiting_resource"
	current.WaitKind = "worker_recovery"
	current.WaitReason = "worker 连接异常，等待恢复"
	return appendWorkerEvent(current, "worker_recovery_scheduled", map[string]any{"text": current.WaitReason, "class": input.Class, "operation": input.Operation, "attempts": current.RecoveryAttempts, "nextRecoveryAt": next})
}

func (s *Service) SweepWorkerRecoveries() (int, error) {
	count := 0
	now := time.Now()
	after := ""
	for {
		runs, err := s.repo.WorkerRecoveryRuns(after, 100)
		if err != nil {
			return count, err
		}
		for _, run := range runs {
			after = run.ID
			if !run.WorkerRecoveryExhausted(now) {
				continue
			}
			protected, err := s.repo.WorkerRecoveryProtectedWait(run)
			if err != nil {
				return count, err
			}
			if protected && run.RecoveryAttempts < model.AgentWorkerRecoveryLimit && run.RecoveryOperationAttempts < model.AgentWorkerRecoveryLimit {
				continue
			}
			err = s.mutatePiControl(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
				if cloudAgentRunTerminal(current.Status) || !current.WorkerRecoveryExhausted(time.Now()) {
					return nil
				}
				return failWorkerRecovery(current, "pi_worker_recovery_exhausted", "Pi worker 长时间未能恢复，本轮已停止，请重试")
			})
			if err == repository.ErrCreationConflict {
				continue
			}
			if err != nil {
				return count, err
			}
			count++
		}
		if len(runs) < 100 {
			break
		}
	}
	return count, nil
}

// Approval adapters expose only this call's facts and checkpoint codec. All
// admission, preview, request routing and rollback decisions live in owners.
func (s *Service) requestCloudAgentWriteApproval(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	if s == nil || run == nil || state == nil || s.AgentMedia == nil || s.AgentApprovalTransaction == nil || s.AgentApprovalCanvasForStore == nil {
		return runops.ErrUnavailable
	}
	return runops.RequestWriteApproval(call, state.Request.PermissionMode == "auto", runops.ApprovalRequestPort[mediaflow.WriteAdmission]{
		Policy:      func() error { _, err := s.Platform().RuntimePolicy(); return err },
		Unavailable: func() error { return s.terminateCloudAgent(run, "Agent 运行策略不可用，本轮已停止") },
		Admit: func() (mediaflow.WriteAdmission, error) {
			snapshot, err := cloudAgentMediaOperationSnapshot(run, state)
			if err != nil {
				return mediaflow.WriteAdmission{}, err
			}
			return s.AgentMedia.AdmitWrite(snapshot, call)
		},
		MediaFailure: func(err error) error { return s.cloudAgentMediaError(run, state, "admission", false, false, err) },
		Auto: func(media mediaflow.WriteAdmission) error {
			return s.cloudAgentAutoApprovalBinding(run, state, call, media)
		},
		Checkpoint: func(media mediaflow.WriteAdmission, isMedia bool) error {
			return s.AgentApprovalTransaction(runops.ApprovalRun{UserID: run.UserID, RunID: run.ID, Revision: run.Revision}, func(current *model.CloudAgentExecution, tx *repository.Repository) error {
				return s.cloudAgentApprovalBinding(current, tx, run, state, call, media, isMedia)
			})
		},
	})
}

func (s *Service) cloudAgentApprovalBinding(current *model.CloudAgentExecution, tx *repository.Repository, run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, media mediaflow.WriteAdmission, isMedia bool) error {
	ledger, err := json.Marshal(state.CanvasRead)
	if err != nil {
		return err
	}
	canvas, err := s.AgentApprovalCanvasForStore(tx, canvasruntime.WritePreviewScope{UserID: run.UserID, CanvasID: state.Request.CanvasID, RunID: run.ID, Isolated: state.Context != nil, Ledger: ledger})
	if err != nil {
		return err
	}
	return runops.CheckpointApproval(runops.ApprovalBinding{Canvas: canvas,
		Media: func(c cloudAgentCall) (runops.ApprovalPreparation, error) {
			draft, err := s.cloudAgentApprovalDraft(tx, run, state, c, media)
			return draft.Preparation, err
		},
		State: runops.ApprovalStatePort{
			Checkpoint: func() (json.RawMessage, error) { return json.Marshal(state) },
			Apply:      func(changes []checkpointpatch.Change) error { return cloudAgentApplyCheckpointChanges(state, changes) },
			CanvasOperations: func(c cloudAgentCall) (cloudAgentApprovalPreview, error) {
				policy, err := s.Platform().RuntimePolicy()
				if err != nil {
					return cloudAgentApprovalPreview{}, err
				}
				if err := s.prepareCanvasOpApproval(run, current, state, c, policy, tx); err != nil {
					return cloudAgentApprovalPreview{}, err
				}
				return state.Approval.Preview, nil
			},
			Requested: func(raw json.RawMessage) error {
				var payload map[string]any
				if err := json.Unmarshal(raw, &payload); err != nil {
					return err
				}
				current.Status = "waiting_approval"
				state.event(run.ID, "approval_requested", payload)
				return nil
			},
			Save: func() error { return cloudAgentSave(current, state) },
			Failure: func(c cloudAgentCall, cause error) error {
				return cloudAgentApprovalFailureBinding(current, run, state, c, cause)
			},
		},
	}, run.ID, call, isMedia)
}

func (s *Service) cloudAgentApprovalDraft(tx *repository.Repository, run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, admission mediaflow.WriteAdmission) (mediaflow.WriteDraft, error) {
	if s == nil || tx == nil || !tx.InTransaction() || run == nil || state == nil || s.AgentMediaDraftForStore == nil {
		return mediaflow.WriteDraft{}, runops.ErrUnavailable
	}
	snapshot, err := cloudAgentMediaOperationSnapshot(run, state)
	if err != nil {
		return mediaflow.WriteDraft{}, err
	}
	draft, err := s.AgentMediaDraftForStore(tx, snapshot, call, admission, cloudAgentCanvasEventRecorder(run.ID, state))
	if err != nil {
		return mediaflow.WriteDraft{}, err
	}
	if state.ServerSnapshotHashes == nil {
		state.ServerSnapshotHashes = map[string]string{}
	}
	state.ServerSnapshotHashes["mediasnapshothash"] = draft.SnapshotHash
	return draft, nil
}

func cloudAgentApprovalFailureBinding(current, run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, cause error) error {
	return runops.FailApprovalPreview(cause, runops.ApprovalFailurePort{
		Argument: func() error {
			cloudAgentRecordToolResult(current, state, call, nil, cause)
			return cloudAgentSave(current, state)
		},
		Stale: func() error {
			cloudAgentToolResult(run.ID, state, call, nil, cause)
			return cloudAgentSave(current, state)
		},
		Admission: func() error { return failCloudAgentAdmission(current, state, run.ID, cause) },
	})
}

func (s *Service) cloudAgentAutoApprovalBinding(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, media mediaflow.WriteAdmission) error {
	return runops.SubmitAutoMedia(runops.AutoMediaPort{Reuse: media.Plan.Prepared != nil,
		Prepare: func() error {
			return s.AgentApprovalTransaction(runops.ApprovalRun{UserID: run.UserID, RunID: run.ID, Revision: run.Revision}, func(current *model.CloudAgentExecution, tx *repository.Repository) error {
				draft, err := s.cloudAgentApprovalDraft(tx, run, state, call, media)
				if err != nil {
					return err
				}
				media.Plan = draft.Plan
				var prepared cloudAgentPreparedMedia
				if err := json.Unmarshal(draft.Preparation.Prepared, &prepared); err != nil {
					return err
				}
				state.Calls[state.CallIndex] = draft.Preparation.Call
				state.AutoPreparedMedia = &prepared
				state.AutoPreparedCallHash = cloudAgentApprovalCallHash(draft.Preparation.Call)
				return cloudAgentSave(current, state)
			})
		},
		Enqueue: func() error {
			latest, err := s.repo.CloudAgent(run.UserID, run.ID)
			if err != nil {
				return err
			}
			fresh, err := cloudAgentDecode(latest)
			if err != nil {
				return err
			}
			request, plan, err := s.cloudAgentMediaLegacyPreparation(media.Request, media.Plan)
			if err != nil {
				return err
			}
			if media.Plan.Prepared != nil {
				var prepared cloudAgentPreparedMedia
				raw, err := json.Marshal(media.Plan.Prepared)
				if err != nil {
					return err
				}
				if err := json.Unmarshal(raw, &prepared); err != nil {
					return err
				}
				plan.Prepared = &prepared
			}
			return s.enqueueCloudAgentTask(latest, &fresh, request, plan)
		},
		Rollback: func(cause error) error {
			latest, err := s.repo.CloudAgent(run.UserID, run.ID)
			if err != nil || latest.Revision != run.Revision {
				return cause
			}
			fresh, err := cloudAgentDecode(latest)
			if err != nil {
				return err
			}
			return s.cloudAgentMediaError(latest, &fresh, "admission", false, false, cause)
		},
	})
}

// Shared checkpoint and wire conversion; rules and IO execute in their owners.

type canvasRuleWriter struct {
	policy  platform.RuntimePolicySetting
	service *Service
}

func (w canvasRuleWriter) SaveDocument(tx *repository.Repository, row *model.CanvasProject, raw json.RawMessage) error {
	return saveCanvasAgentPort(w.service, tx, row, nil, raw, true)
}
func saveCanvasAgentPort(s *Service, tx *repository.Repository, row *model.CanvasProject, before, desired json.RawMessage, reconcile bool) error {
	if s == nil || tx == nil || row == nil || s.AgentCanvasDocumentPortForStore == nil || !tx.InTransaction() {
		return runops.ErrUnavailable
	}
	port, err := s.AgentCanvasDocumentPortForStore(tx)
	if err != nil {
		return err
	}
	return runops.SaveCanvasDocument(port, row, before, desired, reconcile)
}
func (s *Service) applyCloudAgentCanvasWithContext(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, writeCtx *cloudAgentCanvasWriteContext, recorder ...cloudAgentMutationRecorder) (any, error) {
	return canvasRuleResult(canvasruntime.ApplyCanvasWithContext(repo, userID, canvasID, call, canvasRuleWriter{policy: policy, service: s}, writeCtx, recorder...))
}
func (s *Service) applyCloudAgentBatchTableMutation(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) (any, error) {
	return canvasRuleResult(canvasruntime.ApplyBatchTableMutation(repo, userID, canvasID, call, canvasRuleWriter{policy: policy, service: s}, recorder...))
}
func (s *Service) applyCloudAgentArrangeNodes(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) (any, error) {
	return canvasRuleResult(canvasruntime.ApplyArrangeNodes(repo, userID, canvasID, call, canvasRuleWriter{policy: policy, service: s}, recorder...))
}
func (s *Service) applyCloudAgentBuildBoard(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) (any, error) {
	return canvasRuleResult(canvasruntime.ApplyBuildBoard(repo, userID, canvasID, call, canvasRuleWriter{policy: policy, service: s}, recorder...))
}
