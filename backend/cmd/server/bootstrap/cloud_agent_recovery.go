package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/agent/runlife"
	agentRuntime "yingce/backend/internal/agent/runtime"
	agentscheduler "yingce/backend/internal/agent/scheduler"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/platform"
	taskmod "yingce/backend/internal/task"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/commands"
)

// DrainPendingPiAgentCleanups 补做"已进入终态、但收尾还没跑"的运行清理。
//
// 为什么需要它：HTTP 取消会自己调 finishCloudAgentCleanup，而看门狗（租约停滞、从未领取）
// 只写终态并置 CleanupPending。没有这个排空入口，被判停的运行就永远不清：子任务不取消、
// 资源租约不释放、占位预留不退 —— 账上会留着一笔谁也不会再动的冻结额度。
func (s *Host) DrainPendingPiAgentCleanups() (int, error) {
	return runlife.DrainCleanups(runlife.Drain[model.CloudAgentExecution]{Pending: s.repo.PendingCloudAgentCleanups, Finish: func(ctx context.Context, run model.CloudAgentExecution) error {
		return s.finishCloudAgentCleanup(ctx, &run)
	}, Conflict: func(err error) bool { return errors.Is(err, repository.ErrCreationConflict) }, Log: func(run model.CloudAgentExecution, err error) {
		log.Printf("agent cleanup drain: run=%s %v", run.ID, err)
	}})
}

// CleanupPending is the durable hand-off between orchestration and task/canvas
// cleanup. HTTP cancellation and the background scheduler use the same path.
func (s *Host) finishCloudAgentCleanup(ctx context.Context, run *model.CloudAgentExecution) error {
	if !run.CleanupPending || !cloudAgentRunTerminal(run.Status) {
		return nil
	}
	state, decodeErr := cloudAgentDecode(run)
	activeID, mediaID, canvasID := run.ActiveTaskID, run.MediaTaskID, run.CanvasID
	if decodeErr == nil {
		activeID, mediaID, canvasID = state.ActiveTaskID, state.MediaTaskID, state.Request.CanvasID
		if !cloudAgentLegacyBlockingMedia(&state) {
			mediaID = ""
		}
	}
	view := runlife.CleanupView{Pending: run.CleanupPending, Status: run.Status, Decoded: decodeErr == nil, Interrupted: state.ContextCompaction != nil, Batch: state.MediaBatch != nil, LegacyCall: state.CallIndex < len(state.Calls), ActiveID: activeID, MediaID: mediaID, ScopeID: canvasID}
	return runlife.FinishCleanup(ctx, run, view, runlife.Cleanup[*model.CloudAgentExecution]{
		Idle: func(row *model.CloudAgentExecution, id string) { s.publishCloudAgentIdle(row.UserID, row.ID, id) },
		FinalizeInterrupted: func(row *model.CloudAgentExecution) error {
			return s.finalizeCloudAgentInterruptedCompaction(row, &state, "本轮在压缩期间结束，已使用服务端保底检查点")
		},
		CheckpointFailure: func(err error) bool { return errors.Is(err, errCloudAgentCheckpoint) },
		Refresh: func(row *model.CloudAgentExecution) (*model.CloudAgentExecution, error) {
			return s.repo.CloudAgent(row.UserID, row.ID)
		},
		CancelTasks: s.cancelCloudAgentCleanupTasks,
		BatchCleanup: func(ctx context.Context, row *model.CloudAgentExecution, seen map[string]bool) (bool, error) {
			return s.cleanupCloudAgentMediaBatch(ctx, row, &state, seen)
		},
		LegacyCleanup: func(row *model.CloudAgentExecution) error {
			return s.executeCloudAgentMediaCall(row, &state, state.Calls[state.CallIndex])
		},
		Commit: func(row *model.CloudAgentExecution, mediaID, canvasID string) error {
			return s.commitCloudAgentCleanup(row, &state, decodeErr == nil, mediaID, canvasID)
		},
	})
}
func (s *Host) commitCloudAgentCleanup(run *model.CloudAgentExecution, state *cloudAgentRuntime, decoded bool, mediaID, canvasID string) error {
	// A damaged/oversized transcript cannot record another tool event. The
	// control-plane CAS and canvas terminal write must still be able to commit.
	var mediaTask *model.Task
	if mediaflow.CleanupNeedsMedia(mediaID, canvasID) {
		var err error
		mediaTask, err = s.repo.TaskForUser(run.UserID, mediaID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			mediaTask = nil
		}
	}
	if mediaTask != nil {
		if err := s.materializeCloudAgentStoryboardTask(mediaTask); err != nil {
			return err
		}
	}
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		return runlife.CommitCleanup(decoded, runlife.CleanupCommitPort{
			WriteMedia: func() (string, error) {
				return mediaflow.CompleteTerminalCleanup(mediaTask != nil, mediaflow.TerminalCleanupPort{
					Write: func() error {
						targetNodeID := ""
						if taskContext := taskmod.ClientContextOf(mediaTask.InputJSON); taskContext != nil {
							targetNodeID = taskContext.NodeID
						}
						if s == nil || s.AgentMediaForStore == nil {
							return mediaflow.ErrUnavailable
						}
						runtime, runtimeErr := s.AgentMediaForStore(repo)
						if runtimeErr != nil {
							return runtimeErr
						}
						_, err := completeCloudAgentMediaNode(runtime, run.UserID, canvasID, targetNodeID, mediaTask)
						return err
					},
					Missing:   func(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) },
					SafeError: cloudAgentSafeToolError,
				})
			},
			PendingGeneration: func() string { return cloudAgentPendingGenerationIndexID(state) },
			Apply: func(decision runlife.CleanupCommitDecision) {
				if decision.FailureMessage != "" {
					current.FailureMessage = decision.FailureMessage
				}
				current.CleanupPending = decision.CleanupPending
				current.ActiveTaskID, current.MediaTaskID = decision.ActiveTaskID, decision.MediaTaskID
			},
			RefundHolding: func(reason string) error { return cloudAgentRefundHoldingReservation(repo, run, reason) },
			ReleaseLeases: func() error { return repo.ReleaseCloudAgentResourceLeasesByRun(run.UserID, run.ID) },
		})
	})
}

func (s *Host) cleanupCloudAgentMediaBatch(ctx context.Context, run *model.CloudAgentExecution, state *cloudAgentRuntime, seen map[string]bool) (bool, error) {
	raw, err := json.Marshal(state)
	if err != nil {
		return false, err
	}
	return mediaflow.CleanupBatch(ctx, raw, run.Status, seen, mediaflow.BatchCleanupPort{
		Read: func(id string) (mediaflow.CleanupTask, error) {
			task, err := s.repo.TaskForUser(run.UserID, id)
			if err != nil {
				return mediaflow.CleanupTask{}, err
			}
			return mediaflow.CleanupTask{Active: model.TaskStatusActive(task.Status), Terminal: cloudAgentTaskTerminal(task.Status)}, nil
		},
		Missing: func(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) },
		Cancel: func(ctx context.Context, id, source string) error {
			return s.cancelCloudAgentCleanupTask(ctx, run.UserID, id, source)
		},
		Start: func() { s.startCloudAgentMediaBatchRunner(run.UserID, run.ID) },
	})
}
func (s *Host) cancelCloudAgentCleanupTask(ctx context.Context, userID, id, source string) error {
	intent := model.TaskCancellationParentFailed
	if source == "parent_cancelled" {
		intent = model.TaskCancellationParentCancelled
	}
	_, err := s.TaskApplication.CancelTaskWithIntent(ctx, userID, id, model.TaskCancellationIntent{Source: intent})
	return err
}

func (s *Host) cancelCloudAgentCleanupTasks(ctx context.Context, run *model.CloudAgentExecution, activeID, mediaID string) (map[string]bool, error) {
	return runlife.CancelCleanupTasks(ctx, run.Status, []string{run.ID, activeID, mediaID}, runlife.CleanupTasks{
		Read: func(id string) (runlife.CleanupTask, error) {
			task, err := s.repo.TaskForUser(run.UserID, id)
			if err != nil {
				return runlife.CleanupTask{}, err
			}
			return runlife.CleanupTask{ID: task.ID, Cancellable: task.Status == model.TaskStatusQueued || task.Status == model.TaskStatusRunning, Terminal: cloudAgentTaskTerminal(task.Status)}, nil
		}, Missing: func(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) },
		Cancel: func(ctx context.Context, id, source string) error {
			intent := model.TaskCancellationParentFailed
			if source == "parent_cancelled" {
				intent = model.TaskCancellationParentCancelled
			}
			_, err := s.TaskApplication.CancelTaskWithIntent(ctx, run.UserID, id, model.TaskCancellationIntent{Source: intent})
			return err
		},
	})
}

// Media runtime lifecycle adapters share the original recovery and cancellation authority.
func (s *Host) StartAgentMediaRunner(userID, runID string, execute func(context.Context) error) error {
	if s == nil || runID == "" || execute == nil {
		return mediaflow.ErrUnavailable
	}
	key := "batch:" + runID
	ctx, cancel := context.WithCancel(context.Background())
	s.mediaBatchMu.Lock()
	if s.mediaBatchClosed {
		s.mediaBatchMu.Unlock()
		cancel()
		// A control verb may commit its state just as the host closes; refusing
		// the runner would turn a successful checkpoint into a failed request.
		return nil
	}
	if s.mediaBatchWaiters == nil {
		s.mediaBatchWaiters = make(map[string]context.CancelFunc)
	}
	if _, exists := s.mediaBatchWaiters[key]; exists {
		s.mediaBatchMu.Unlock()
		cancel()
		return nil
	}
	s.mediaBatchWaiters[key] = cancel
	s.mediaBatchWg.Add(1)
	s.mediaBatchMu.Unlock()
	go func() {
		defer func() {
			cancel()
			s.mediaBatchMu.Lock()
			delete(s.mediaBatchWaiters, key)
			s.mediaBatchMu.Unlock()
			s.mediaBatchWg.Done()
		}()
		if err := execute(ctx); err != nil && !errors.Is(err, context.Canceled) {
			slog.Error("Agent media runner failed", "run", runID, "error", err)
			if run, readErr := s.repo.CloudAgent(userID, runID); readErr == nil {
				message, _ := agentRuntime.UserFailureMessage(runID, err)
				_ = s.terminateCloudAgent(run, message)
			}
		}
	}()
	return nil
}

func (s *Host) VerifyAgentMediaDirectory(run mediaflow.Run) error {
	if s == nil {
		return mediaflow.ErrUnavailable
	}
	row, err := s.repo.CloudAgent(run.UserID, run.RunID)
	if err != nil {
		return err
	}
	state, err := cloudAgentDecode(row)
	if err != nil {
		return err
	}
	if err := s.verifyAgentCapabilityDirectory(&state); err != nil {
		return s.stopIncompatibleAgentDirectory(row, &state, err)
	}
	return nil
}

func (s *Host) TerminateAgentMedia(run mediaflow.Run, message string) error {
	if s == nil {
		return mediaflow.ErrUnavailable
	}
	row, err := s.repo.CloudAgent(run.UserID, run.RunID)
	if err != nil {
		return err
	}
	return s.terminateCloudAgent(row, message)
}

func (s *Host) FinishAgentMediaCleanup(ctx context.Context, run mediaflow.Run) error {
	if s == nil {
		return mediaflow.ErrUnavailable
	}
	row, err := s.repo.CloudAgent(run.UserID, run.RunID)
	if err != nil {
		return err
	}
	return s.finishCloudAgentCleanup(ctx, row)
}

// Project only owned storyboard fields; keep canonical runtime objects live.
func cloudAgentApplyStoryboardCommit(current *model.CloudAgentExecution, state *cloudAgentRuntime, commit runops.StoryboardCommit) error {
	var payload map[string]any
	if len(commit.Event) > 0 {
		if err := json.Unmarshal(commit.Event, &payload); err != nil {
			return err
		}
	}
	var result any
	if commit.HasReceipt && len(commit.Result) > 0 {
		if commit.SplitReceipt {
			var receipt runops.SplitReceipt
			if err := json.Unmarshal(commit.Result, &receipt); err != nil {
				return err
			}
			result = map[string]any{"status": receipt.Status, "taskSubmitted": receipt.TaskSubmitted, "taskId": receipt.TaskID, "nodeId": receipt.NodeID, "action": receipt.Action, "partial": receipt.Partial, "rowIds": receipt.RowIDs, "pendingGenerations": receipt.Pending, "generationBatchId": receipt.BatchID, "batchTaskCount": receipt.BatchTasks, "modelFallback": receipt.Fallback, "next": receipt.Next}
		} else if err := json.Unmarshal(commit.Result, &result); err != nil {
			return err
		}
	}
	if err := cloudAgentApplyCheckpointChanges(state, commit.Changes); err != nil {
		return err
	}
	if commit.WaitingApproval {
		current.Status = "waiting_approval"
	}
	if commit.EventKind != "" {
		state.event(current.ID, commit.EventKind, payload)
	}
	if commit.HasReceipt {
		cloudAgentRecordToolResult(current, state, commit.Call, result, commit.Cause)
	}
	return cloudAgentSave(current, state)
}
func (s *Host) cloudAgentStoryboardOperation(run *model.CloudAgentExecution, state *cloudAgentRuntime) (runops.StoryboardExecution, error) {
	if s == nil || run == nil || state == nil || s.AgentStoryboard == nil {
		return nil, runops.ErrUnavailable
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	return s.AgentStoryboard(run, raw, runops.StoryboardBridge{
		Read: func(call cloudAgentCall) (json.RawMessage, error) {
			result, err := cloudAgentReadToolCached(s.repo, run.UserID, state, call, s)
			if err != nil {
				return nil, err
			}
			return json.Marshal(result)
		},
		Commit: func(current *model.CloudAgentExecution, commit runops.StoryboardCommit) error {
			return cloudAgentApplyStoryboardCommit(current, state, commit)
		},
		Recorder: cloudAgentCanvasEventRecorder(run.ID, state),
	})
}
func (s *Host) executeCloudAgentStoryboard(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	op, err := s.cloudAgentStoryboardOperation(run, state)
	if err != nil {
		return err
	}
	return runops.ExecuteStoryboard(op, runops.StoryboardMode{ReadOnly: state.Request.ReadOnlyProfile, RequestApproval: state.Request.PermissionMode == "request_approval", HasApproval: state.Approval != nil}, call)
}
func (s *Host) recordStoryboardResult(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, result any, cause error) error {
	op, err := s.cloudAgentStoryboardOperation(run, state)
	if err != nil {
		return err
	}
	var raw json.RawMessage
	if result != nil {
		raw, err = json.Marshal(result)
		if err != nil {
			return err
		}
	}
	return op.Record(call, raw, cause)
}
func cloudAgentResolveWorkflowIDs(userID, runID string, state *cloudAgentRuntime, call cloudAgentCall) (cloudAgentCall, error) {
	if state == nil {
		return call, runops.ErrUnavailable
	}
	return runops.ResolveWorkflowIDs(userID, runID, runops.WorkflowFacts{CanvasID: state.Request.CanvasID, Step: state.Step, LastStepTaskID: state.LastStepTaskID}, call)
}
func cloudAgentMediaCallArguments(args cloudAgentMediaArgs) ([]byte, error) {
	next, err := cloudAgentMediaDomainArgs(args)
	if err != nil {
		return nil, err
	}
	return mediaflow.StoryboardMediaCallArguments(next)
}
func (s *Host) registerCloudAgentStoryboardTask(tx *repository.Repository, run *model.CloudAgentExecution, canvasID string, plan *cloudAgentMediaPlan, task *model.Task) error {
	if s == nil || s.AgentStoryboardTasks == nil {
		return mediaflow.ErrUnavailable
	}
	host, err := s.AgentStoryboardTasks(tx)
	if err != nil {
		return err
	}
	if !mediaflow.StoryboardTasksAvailable(host) {
		return mediaflow.ErrUnavailable
	}
	next, err := cloudAgentMediaDomainPlan(plan)
	if err != nil {
		return err
	}
	return host.Register(run, canvasID, next, task)
}
func (s *Host) materializeCloudAgentStoryboardTask(task *model.Task) error {
	if s == nil || s.AgentStoryboardTasks == nil {
		return mediaflow.ErrUnavailable
	}
	host, err := s.AgentStoryboardTasks(s.repo)
	if err != nil {
		return err
	}
	if !mediaflow.StoryboardTasksAvailable(host) {
		return mediaflow.ErrUnavailable
	}
	return host.Materialize(task)
}

// Shared checkpoint/wire adapters; domain decisions execute through injected owners.
type canvasDocumentWriter struct {
	policy  platform.RuntimePolicySetting
	service *Host
}

type canvasRuntimeState struct {
	state *cloudAgentRuntime
}

func (host canvasRuntimeState) SnapshotHashes() map[string]string {
	return host.state.ServerSnapshotHashes
}

func canvasRuntimeContext(userID string, state *cloudAgentRuntime) canvasruntime.Context {
	ctx := canvasruntime.Context{UserID: userID}
	if state == nil {
		return ctx
	}
	ctx.CanvasID, ctx.RunID = state.Request.CanvasID, state.RuntimeRunID
	ctx.PermissionMode, ctx.State = state.Request.PermissionMode, canvasRuntimeState{state: state}
	ctx.HasCall = state.CallIndex >= 0 && state.CallIndex < len(state.Calls)
	if ctx.HasCall {
		ctx.CallID = state.Calls[state.CallIndex].ID
	}
	return ctx
}

func canvasRuntimeEventRecorder(runID string, state *cloudAgentRuntime) canvasruntime.MutationRecorder {
	ctx := canvasRuntimeContext("", state)
	ctx.RunID = runID
	return canvasruntime.CloudAgentCanvasEventRecorder(runID, ctx, canvasruntime.MutationRecorderForRun(runID))
}

func (s *Host) RecordAgentMediaCanvasMutation(tx *repository.Repository, run *model.CloudAgentExecution, input canvasruntime.Mutation) error {
	if s == nil || tx == nil || run == nil || !tx.InTransaction() {
		return runops.ErrUnavailable
	}
	if input.RunID != run.ID || input.UserID != run.UserID || input.CanvasID != run.CanvasID {
		return runops.ErrUnavailable
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return err
	}
	if err = canvasRuntimeEventRecorder(run.ID, &state)(tx, input); err != nil {
		return err
	}
	return cloudAgentSave(run, &state)
}

func (s *Host) RecordAgentMediaCompletion(tx *repository.Repository, run *model.CloudAgentExecution, taskID, before string) error {
	if s == nil || tx == nil || run == nil || !tx.InTransaction() {
		return runops.ErrUnavailable
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return err
	}
	ctx := canvasRuntimeContext(run.UserID, &state)
	ctx.RunID = run.ID
	if err = canvasruntime.EmitMediaCompletion(tx, run, ctx, taskID, before); err != nil {
		return err
	}
	return cloudAgentSave(run, &state)
}

func (s *Host) ResolveAgentCanvasNodeSelection(tx *repository.Repository, userID, token string) (runops.NodeSelection, error) {
	if s == nil || tx == nil {
		return runops.NodeSelection{}, runops.ErrUnavailable
	}
	runtime, err := s.AgentMediaForStore(tx)
	if err != nil {
		return runops.NodeSelection{}, err
	}
	selection, err := s.resolveCloudAgentSelectionID(userID, token, runtime)
	return runops.NodeSelection{LogicalModelID: selection.LogicalModelID, ChannelModelID: selection.ChannelModelID, ChannelID: selection.ChannelID, ModelKey: selection.ChannelModelKey}, err
}

func (s *Host) IssueAgentCanvasNodeSelection(userID, id string) (string, error) {
	if s == nil {
		return "", runops.ErrUnavailable
	}
	return s.issueCloudAgentSelectionID(userID, cloudAgentSelection{ChannelModelID: id})
}

func cloudAgentCanvasEventRecorder(runID string, state *cloudAgentRuntime) canvasruntime.MutationRecorder {
	return canvasRuntimeEventRecorder(runID, state)
}

func emitCloudAgentCanvasChange(repo *repository.Repository, runID string, state *cloudAgentRuntime, input canvasruntime.Mutation) error {
	return canvasruntime.EmitCloudAgentCanvasChange(repo, runID, canvasRuntimeContext(input.UserID, state), input)
}

func emitCloudAgentCanvasDocuments(runID string, state *cloudAgentRuntime, input canvasruntime.Mutation, before, after map[string]any, revision int64) error {
	return canvasruntime.EmitCloudAgentCanvasDocuments(runID, canvasRuntimeContext(input.UserID, state), input, before, after, revision)
}

func emitCloudAgentCanvasChangeSet(runID string, state *cloudAgentRuntime, input canvasruntime.Mutation, before, after map[string]any, revision int64, changes commands.ChangeSet, extras map[string]any) error {
	return canvasruntime.EmitCloudAgentCanvasChangeSet(runID, canvasRuntimeContext(input.UserID, state), input, before, after, revision, changes, extras)
}

func (writer canvasDocumentWriter) SaveDocument(tx *repository.Repository, row *model.CanvasProject, raw json.RawMessage) error {
	return saveCanvasAgentPort(writer.service, tx, row, nil, raw, true)
}
func (host canvasRuntimeState) Event(runID, kind string, payload json.RawMessage) {
	var fields map[string]any
	if err := json.Unmarshal(payload, &fields); err != nil {
		panic(err)
	}
	host.state.event(runID, kind, fields)
}

var _ canvasruntime.DocumentWriter = canvasDocumentWriter{}
var _ canvasruntime.State = canvasRuntimeState{}

func cloudAgentFallbackCheckpoint(state *cloudAgentRuntime) agentcontext.Checkpoint {
	facts := agentcontext.FallbackFacts{Messages: cloudAgentHistoryMessages(state.Canonical.Messages), UserPrompt: state.CreativeAnchor.UserPrompt, CurrentPrompt: state.Request.Prompt, PermissionMode: state.Request.PermissionMode, MaxCredits: state.Request.Budget.MaxCredits}
	var pendingTurns *int
	if state.ContextCompaction != nil {
		pendingTurns = &state.ContextCompaction.TurnCount
	}
	for key, value := range state.Decisions {
		facts.Decisions = append(facts.Decisions, agentcontext.DecisionFact{Key: key, Value: value})
	}
	events := make([]agentcontext.EventFact, 0, len(state.Events))
	for _, event := range state.Events {
		events = append(events, agentcontext.EventFact{Type: event.Type, Seq: int64(event.Seq), Payload: contextMetricJSON(event.Payload)})
	}
	checkpoint, err := agentcontext.FallbackFromEvents(facts, events, pendingTurns)
	if err != nil {
		panic(err)
	}
	return checkpoint
}

var cloudAgentBoundCheckpoint = agentcontext.BoundCheckpoint

func (s *Host) persistCloudAgentContextCheckpoint(run *model.CloudAgentExecution, state *cloudAgentRuntime, checkpoint agentcontext.Checkpoint, mode, reason string) error {
	return s.writeCloudAgentContextCheckpoint(run, state, checkpoint, mode, reason, false)
}
func (s *Host) finalizeCloudAgentInterruptedCompaction(run *model.CloudAgentExecution, state *cloudAgentRuntime, reason string) error {
	if run == nil || state == nil || state.ContextCompaction == nil {
		return nil
	}
	checkpoint := cloudAgentFallbackCheckpoint(state)
	return s.writeCloudAgentContextCheckpoint(run, state, checkpoint, "fallback", reason, true)
}
func (s *Host) writeCloudAgentContextCheckpoint(run *model.CloudAgentExecution, state *cloudAgentRuntime, checkpoint agentcontext.Checkpoint, mode, reason string, keepTerminal bool) error {
	checkpoint = cloudAgentBoundCheckpoint(checkpoint)
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return applyCloudAgentContextCheckpoint(run.ID, current, state, checkpoint, mode, reason, keepTerminal)
	})
}
func applyCloudAgentContextCheckpoint(runID string, current *model.CloudAgentExecution, state *cloudAgentRuntime, checkpoint agentcontext.Checkpoint, mode, reason string, keepTerminal bool) error {
	facts := agentcontext.CheckpointTransitionFacts{Checkpoint: checkpoint, Mode: mode, CurrentStatus: current.Status, KeepTerminal: keepTerminal}
	if pending := state.ContextCompaction; pending != nil {
		facts.Pending = true
		facts.Resume = pending.Resume
		facts.PiOperationID = pending.PiOperationID
		facts.FirstKeptIndex = pending.PiFirstKeptIndex
	}
	projection, err := agentcontext.ProjectCheckpoint(agentcontext.CheckpointProjectionFacts{
		Transition: facts, Messages: mediaDecode[[]json.RawMessage](contextMetricJSON(state.Canonical.Messages), nil), Reason: reason,
	})
	if err != nil {
		return fmt.Errorf("%w: %v", errCloudAgentCheckpoint, err)
	}
	transition := projection.Transition
	checkpoint = transition.Checkpoint
	state.ContextCheckpoint = &checkpoint
	state.TextHistory = projection.TextHistory
	state.HistoryIncludesCurrent = projection.HistoryIncludesCurrent
	original := state.Canonical.Messages
	state.Canonical.Messages = make([]map[string]any, len(projection.Messages))
	for index, message := range projection.Messages {
		if transition.NativeTail && index >= 2 {
			break
		}
		state.Canonical.Messages[index] = contextMetricResult(message, nil)
	}
	if transition.NativeTail {
		state.Canonical.Messages = append(state.Canonical.Messages[:2:2], original[transition.TailIndex:]...)
	}
	state.SkillReads = nil
	state.ActiveTaskID, state.ActiveTextDraft = "", ""
	state.ContextCompaction = nil
	state.ContextCompactionCount += transition.CountIncrement
	current.Status = transition.Status
	state.TokenAnchor = nil
	for _, event := range projection.Events {
		state.event(runID, event.Type, contextMetricResult(event.Payload, nil))
	}
	return cloudAgentSave(current, state)
}

func cloudAgentReadResultInContext(state *cloudAgentRuntime, result json.RawMessage) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentReadResultInContext(view, result)
}
func cloudAgentUnadvertisedToolAdmission(state *cloudAgentRuntime, name string) (string, string) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentUnadvertisedToolAdmission(view, name)
}

// cloudAgentStepTimeoutError 是一次画布 Agent 模型调用被单步墙钟掐断时写进任务错误的标记。
// 秒级超时与文本任务超时使用同一标记，运行期据此终止整轮 Agent。
const cloudAgentStepTimeoutError = agentRuntime.StepTimeoutMessage

func (s *Host) AgentTaskModelOperation(task *model.Task) bool {
	return cloudAgentModelOperation(task)
}
func (s *Host) AgentTaskTimeoutMessage() string { return cloudAgentStepTimeoutError }

// cloudAgentModelOperation 判断任务是不是"画布 Agent 的一次模型调用"：根任务（第一步）、
// 后续每一步、以及上下文压缩调用都属于同一类，都要按单步口径计时（压缩调用同样可能
// 卡在长时间无输出上，不能没有墙钟）。
func cloudAgentModelOperation(task *model.Task) bool {
	return task != nil && agentRuntime.ModelOperation(task.Operation)
}
func cloudAgentStepTimedOut(task *model.Task) bool {
	return task != nil && agentRuntime.StepTimedOut(cloudAgentFailureFacts(task))
}

// 普通模型步超时终止运行，保留清理标记以收尾子任务与预留额度。
// Pi 原生摘要超时由压缩完成路径提交确定性裁切检查点。
func (s *Host) failCloudAgentStepTimeout(run *model.CloudAgentExecution, state *cloudAgentRuntime, task *model.Task) error {
	text, reason := cloudAgentModelFailure(task)
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		transition := agentRuntime.PlanStepTimeout(task.ID, text, reason)
		decision := transition.Decision
		current.Status, current.FailureMessage, current.CleanupPending = decision.Status, decision.FailureMessage, decision.CleanupPending
		state.PiModelFailureTaskID, state.PiModelFailureNudge = decision.FailureTaskID, decision.FailureNudge
		if transition.ClearApproval {
			state.Approval = nil
		}
		cloudAgentDropInterjections(run.ID, decision.DropInterjectionReason, state)
		state.event(run.ID, transition.Event.Kind, contextMetricResult(transition.Event.Payload, nil))
		return cloudAgentSave(current, state)
	})
}

func (s *Host) recordCloudAgentOperationTimeoutReceipt(op *model.AgentToolOperation) bool {
	return s.AgentOperationsRuntime.RecordTimeout(op)
}

type cloudAgentReceiptExistsError struct {
}

func (e *cloudAgentReceiptExistsError) Error() string {
	return "tool receipt already exists"
}

func (s *Host) AgentOperationTimeoutReceipt(op *model.AgentToolOperation) bool {
	if op == nil {
		return false
	}
	run, err := s.repo.CloudAgent(op.UserID, op.RunID)
	if err != nil || !agentscheduler.TimeoutRunEligible(run.Status) {
		return false
	}
	written := false
	_ = s.repo.MutateCloudAgent(op.UserID, op.RunID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		state, err := cloudAgentDecode(current)
		if err != nil {
			return err
		}
		if !agentscheduler.TimeoutCallEligible(agentOperationView(&state, op.TaskID, op.CallID), op) {
			return &cloudAgentReceiptExistsError{}
		}
		cloudAgentRecordToolResult(current, &state, state.Calls[state.CallIndex], nil, kernel.BadAuthRequest("工具执行超时：本次调用未完成，如需继续请重新提交"))
		if err := cloudAgentSave(current, &state); err != nil {
			return err
		}
		written = true
		return nil
	})
	return written
}

type cloudAgentMediaWritebackError struct {
	error
	reason string
}

func (e *cloudAgentMediaWritebackError) Unwrap() error { return e.error }

func completeCloudAgentMediaNode(runtime *mediaflow.Runtime, userID, canvasID, targetNodeID string, task *model.Task) (string, error) {
	if runtime == nil {
		return "", mediaflow.ErrUnavailable
	}
	nodeID, err := runtime.CompleteBoundNode(userID, canvasID, targetNodeID, task)
	if reason := mediaflow.WritebackReason(err); reason != "" {
		return nodeID, &cloudAgentMediaWritebackError{error: err, reason: reason}
	}
	return nodeID, err
}

func recordTaskWritebackDiagnostic(task *model.Task, nodeID, outcome, reason string, cause error) {
	taskmod.RecordWritebackDiagnostic(task, nodeID, outcome, reason, cause, cloudAgentSafeToolError)
}
