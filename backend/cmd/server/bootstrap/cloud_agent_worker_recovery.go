package bootstrap

import (
	"encoding/json"
	"fmt"
	"time"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

type PiWorkerRecoveryRequest = pi.WorkerRecoveryRequest
type PiWorkerRecoveryView = pi.WorkerRecoveryView

var workerRecoveryView = pi.RecoveryView
var recoveryBusinessIdentity = pi.RecoveryBusinessIdentity

// Upgrade valid legacy checkpoints through the existing transcript writer.
// Damaged checkpoints still use the control-only terminal path.
func (s *Host) mutatePiControl(userID, runID string, revision int64, fn func(*model.CloudAgentExecution, *repository.Repository) error) error {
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
	event := cloudAgentEvent{EventID: fmt.Sprintf("%s:%d", run.ID, sequence), RunID: run.ID, Seq: sequence, Type: kind, Payload: payload, CreatedAt: time.Now().UTC()}
	body, err := json.Marshal(event)
	if err != nil {
		return err
	}
	run.Journal = append(run.Journal, model.CloudAgentEventRecord{RunID: run.ID, UserID: run.UserID, Sequence: sequence, EventJSON: string(body), CreatedAt: event.CreatedAt})
	run.EventCount = sequence
	return nil
}

type piRecoveryHost struct{ service *Host }
type piRecoveryTransaction struct{ repo *repository.Repository }

func (h piRecoveryHost) ReadControl(userID, runID string) (*model.CloudAgentExecution, error) {
	return h.service.repo.CloudAgentControlRow(userID, runID)
}
func (h piRecoveryHost) SessionLease(userID, id string) (*model.CloudAgentPiSession, error) {
	return h.service.repo.CloudAgentPiLease(userID, id)
}
func (h piRecoveryHost) VerifyLease(userID, runID, owner string) error {
	_, err := h.service.piAgentLeaseRow(userID, runID, owner, false)
	return err
}
func (h piRecoveryHost) VerifyStep(run *model.CloudAgentExecution, input PiWorkerRecoveryRequest) error {
	return h.service.piWorkerRecoveryStepMatches(run.UserID, run.ID, run, input)
}
func (h piRecoveryHost) Mutate(userID, runID string, revision int64, apply func(*model.CloudAgentExecution, pi.RecoveryTransaction) error) error {
	return h.service.mutatePiControl(userID, runID, revision, func(row *model.CloudAgentExecution, tx *repository.Repository) error {
		return apply(row, piRecoveryTransaction{tx})
	})
}
func (tx piRecoveryTransaction) SetLease(row *model.CloudAgentExecution, worker string, epoch int64, next time.Time) error {
	return tx.repo.SetPiRecoveryLease(row, worker, epoch, next)
}
func (tx piRecoveryTransaction) Event(row *model.CloudAgentExecution, kind string, raw json.RawMessage) error {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	return appendWorkerEvent(row, kind, payload)
}
func failWorkerRecovery(run *model.CloudAgentExecution, reason, message string) error {
	return pi.FailWorkerRecovery(piRecoveryTransaction{}, run, reason, message)
}
func (s *Host) PiWorkerRecovery(userID, runID, owner string, input PiWorkerRecoveryRequest) (*PiWorkerRecoveryView, error) {
	return pi.WorkerRecovery(piRecoveryHost{s}, userID, runID, owner, input)
}

var validatePiWorkerRecoveryRequest = pi.ValidateWorkerRecovery

// piWorkerRecoveryStepMatches checks that a reported task or call belongs to
// the run's current step before any recovery is recorded.
func (s *Host) piWorkerRecoveryStepMatches(userID, runID string, run *model.CloudAgentExecution, input PiWorkerRecoveryRequest) error {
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

func piRecordWorkerRecovery(current *model.CloudAgentExecution, repo *repository.Repository, input PiWorkerRecoveryRequest, worker string, epoch int64, identity string, now time.Time) error {
	return pi.RecordWorkerRecovery(current, piRecoveryTransaction{repo}, input, worker, epoch, identity, now)
}
func piScheduleWorkerRecovery(current *model.CloudAgentExecution, repo *repository.Repository, input PiWorkerRecoveryRequest, worker string, epoch int64, now time.Time) error {
	return pi.ScheduleWorkerRecovery(current, piRecoveryTransaction{repo}, input, worker, epoch, now)
}

type piRecoverySweepHost struct{ service *Host }

func (h piRecoverySweepHost) Runs(after string, limit int) ([]model.CloudAgentExecution, error) {
	return h.service.repo.WorkerRecoveryRuns(after, limit)
}
func (h piRecoverySweepHost) Protected(run model.CloudAgentExecution) (bool, error) {
	return h.service.repo.WorkerRecoveryProtectedWait(run)
}
func (h piRecoverySweepHost) Mutate(run model.CloudAgentExecution, apply func(*model.CloudAgentExecution) error) error {
	return h.service.mutatePiControl(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error { return apply(current) })
}
func (h piRecoverySweepHost) Fail(run *model.CloudAgentExecution, reason, message string) error {
	return failWorkerRecovery(run, reason, message)
}
func (h piRecoverySweepHost) Conflict(err error) bool { return err == repository.ErrCreationConflict }
func (s *Host) SweepWorkerRecoveries() (int, error) {
	return pi.SweepRecoveries(piRecoverySweepHost{s})
}

// Approval adapters expose only this call's facts and checkpoint codec. All
// admission, preview, request routing and rollback decisions live in owners.
func (s *Host) requestCloudAgentWriteApproval(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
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

func (s *Host) cloudAgentApprovalBinding(current *model.CloudAgentExecution, tx *repository.Repository, run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, media mediaflow.WriteAdmission, isMedia bool) error {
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
			CanvasOperations: func(c cloudAgentCall) (agentadapter.MutationPreview, error) {
				policy, err := s.Platform().RuntimePolicy()
				if err != nil {
					return agentadapter.MutationPreview{}, err
				}
				if err := s.prepareCanvasOpApproval(run, current, state, c, policy, tx); err != nil {
					return agentadapter.MutationPreview{}, err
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

func (s *Host) cloudAgentApprovalDraft(tx *repository.Repository, run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, admission mediaflow.WriteAdmission) (mediaflow.WriteDraft, error) {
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

func (s *Host) cloudAgentAutoApprovalBinding(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, media mediaflow.WriteAdmission) error {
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
				state.AutoPreparedCallHash = canvasruntime.ApprovalCallHash(draft.Preparation.Call)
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
	service *Host
}

func (w canvasRuleWriter) SaveDocument(tx *repository.Repository, row *model.CanvasProject, raw json.RawMessage) error {
	return saveCanvasAgentPort(w.service, tx, row, nil, raw, true)
}
func saveCanvasAgentPort(s *Host, tx *repository.Repository, row *model.CanvasProject, before, desired json.RawMessage, reconcile bool) error {
	if s == nil || tx == nil || row == nil || s.AgentCanvasDocumentPortForStore == nil || !tx.InTransaction() {
		return runops.ErrUnavailable
	}
	port, err := s.AgentCanvasDocumentPortForStore(tx)
	if err != nil {
		return err
	}
	return runops.SaveCanvasDocument(port, row, before, desired, reconcile)
}
func (s *Host) applyCloudAgentCanvasWithContext(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, writeCtx *cloudAgentCanvasWriteContext, recorder ...canvasruntime.MutationRecorder) (any, error) {
	return canvasRuleResult(canvasruntime.ApplyCanvasWithContext(repo, userID, canvasID, call, canvasRuleWriter{policy: policy, service: s}, writeCtx, recorder...))
}
func (s *Host) applyCloudAgentBatchTableMutation(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder ...canvasruntime.MutationRecorder) (any, error) {
	return canvasRuleResult(canvasruntime.ApplyBatchTableMutation(repo, userID, canvasID, call, canvasRuleWriter{policy: policy, service: s}, recorder...))
}
func (s *Host) applyCloudAgentArrangeNodes(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder ...canvasruntime.MutationRecorder) (any, error) {
	return canvasRuleLegacyArrangeResult(canvasruntime.ApplyArrangeNodes(repo, userID, canvasID, call, canvasRuleWriter{policy: policy, service: s}, recorder...))
}
func (s *Host) applyCloudAgentBuildBoard(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder ...canvasruntime.MutationRecorder) (any, error) {
	return canvasRuleResult(canvasruntime.ApplyBuildBoard(repo, userID, canvasID, call, canvasRuleWriter{policy: policy, service: s}, recorder...))
}
