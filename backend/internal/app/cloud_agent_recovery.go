package app

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	agentRuntime "yingce/backend/internal/agent/runtime"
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
func (s *Service) DrainPendingPiAgentCleanups() (int, error) {
	runs, err := s.repo.PendingCloudAgentCleanups(20)
	if err != nil {
		return 0, err
	}
	done := 0
	for index := range runs {
		run := runs[index]
		if err := s.finishCloudAgentCleanup(context.Background(), &run); err != nil {
			// CAS 冲突说明另一方正在收尾这一行，让给它；其余错误记录后继续 ——
			// 一条坏记录不该挡住其他运行的收尾（它们下周还会被再次排空）。
			if errors.Is(err, repository.ErrCreationConflict) {
				continue
			}
			log.Printf("agent cleanup drain: run=%s %v", run.ID, err)
			continue
		}
		done++
	}
	return done, nil
}

// CleanupPending is the durable hand-off between orchestration and task/canvas
// cleanup. HTTP cancellation and the background scheduler use the same path.
func (s *Service) finishCloudAgentCleanup(ctx context.Context, run *model.CloudAgentExecution) error {
	if !run.CleanupPending || !cloudAgentRunTerminal(run.Status) {
		return nil
	}
	state, decodeErr := cloudAgentDecode(run)
	activeID, mediaID, canvasID := run.ActiveTaskID, run.MediaTaskID, run.CanvasID
	if decodeErr == nil {
		activeID, mediaID, canvasID = state.ActiveTaskID, state.MediaTaskID, state.Request.CanvasID
		// 异步生成不随运行结束而取消：它们照常完成，由看门狗回写画布。
		// 只有升级前仍停在生成调用上的旧运行，才按原流程收尾那一个任务。
		if !cloudAgentLegacyBlockingMedia(&state) {
			mediaID = ""
		}
	}
	// Failed/cancelled runs always pass through cleanup: clear their presence.
	s.publishCloudAgentIdle(run.UserID, run.ID, canvasID)
	// 本轮若正停在压缩上（被取消/失败收尾），要在取消子任务之前把保底检查点落盘并清掉压缩态：
	// 终态轮次不会再被调度器推进，否则 ContextCompaction 会永远挂在"正在压缩"、检查点永久丢失。
	// keepTerminal=true：收尾只落检查点与事件，绝不把 failed/cancelled 复活成 completed。
	if decodeErr == nil && state.ContextCompaction != nil {
		if err := s.finalizeCloudAgentInterruptedCompaction(run, &state, "本轮在压缩期间结束，已使用服务端保底检查点"); err != nil && !errors.Is(err, errCloudAgentCheckpoint) {
			return err
		}
		// 收尾那一步要再写一次控制面，必须先重新读：上面的检查点写入推进了 revision。
		refreshed, readErr := s.repo.CloudAgent(run.UserID, run.ID)
		if readErr != nil {
			return readErr
		}
		run = refreshed
	}
	seen, err := s.cancelCloudAgentCleanupTasks(ctx, run, activeID, mediaID)
	if err != nil {
		return err
	}
	if decodeErr == nil && state.MediaBatch != nil {
		waiting, err := s.cleanupCloudAgentMediaBatch(ctx, run, &state, seen)
		if err != nil {
			return err
		}
		if waiting {
			return nil
		}
	}
	if mediaID != "" && decodeErr == nil && state.CallIndex < len(state.Calls) {
		err := s.executeCloudAgentMediaCall(run, &state, state.Calls[state.CallIndex])
		if err != nil && !errors.Is(err, errCloudAgentCheckpoint) {
			return err
		}
		if err == nil {
			var readErr error
			run, readErr = s.repo.CloudAgent(run.UserID, run.ID)
			if readErr != nil {
				return readErr
			}
			mediaID = ""
		}
	}
	// A damaged/oversized transcript cannot record another tool event. The
	// control-plane CAS and canvas terminal write must still be able to commit.
	var mediaTask *model.Task
	var policy platform.RuntimePolicySetting
	if mediaID != "" && canvasID != "" {
		var err error
		mediaTask, err = s.repo.TaskForUser(run.UserID, mediaID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			mediaTask = nil
		}
		policy, err = s.Platform().RuntimePolicy()
		if err != nil {
			return err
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
		if mediaTask != nil {
			targetNodeID := ""
			if taskContext := taskmod.ClientContextOf(mediaTask.InputJSON); taskContext != nil {
				targetNodeID = taskContext.NodeID
			}
			if _, err := completeCloudAgentMediaNode(repo, run.UserID, canvasID, targetNodeID, mediaTask, policy, s); err != nil {
				var appErr *kernel.AppError
				if !errors.Is(err, gorm.ErrRecordNotFound) && !(errors.As(err, &appErr) && (appErr.Status == 400 || appErr.Status == 409)) {
					return err
				}
				current.FailureMessage = cloudAgentSafeToolError(err) + "；任务记录保留在任务中心"
			}
		}
		current.CleanupPending = false
		// 仍在进行的异步生成保留索引，看门狗据此在运行结束后继续回写。
		current.ActiveTaskID, current.MediaTaskID = "", ""
		if decodeErr == nil {
			current.MediaTaskID = cloudAgentPendingGenerationIndexID(&state)
		}
		// 占位预留与"清理完成"必须同一个事务提交：先清 CleanupPending 再退款，崩在中间就再也没有
		// 任何一方会回来退这笔钱。这里刻意不依赖解码后的状态 —— 收尾可能拿不到可解码的
		// StateJSON，而"解码失败"绝不能等价于"不用退钱"（见 cloudAgentRefundHoldingReservation）。
		if err := cloudAgentRefundHoldingReservation(repo, run, "Agent 本轮结束，首步占位预留退还"); err != nil {
			return err
		}
		if err := repo.ReleaseCloudAgentResourceLeasesByRun(run.UserID, run.ID); err != nil {
			return err
		}
		return nil
	})
}

func (s *Service) cleanupCloudAgentMediaBatch(ctx context.Context, run *model.CloudAgentExecution, state *cloudAgentRuntime, seen map[string]bool) (bool, error) {
	// 批次条目与单个媒体任务同一规则：已进入上游的继续生成并回写，其余在途任务取消。
	for _, item := range state.MediaBatch.Items {
		id := item.taskID()
		if item.Status != cloudAgentMediaBatchItemSubmitted || id == "" || seen[id] {
			continue
		}
		seen[id] = true
		task, err := s.repo.TaskForUser(run.UserID, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		if model.TaskStatusActive(task.Status) || cloudAgentTaskTerminal(task.Status) {
			continue
		}
		source := model.TaskCancellationParentFailed
		if run.Status == "cancelled" {
			source = model.TaskCancellationParentCancelled
		}
		if _, err = s.TaskApplication.CancelTaskWithIntent(ctx, run.UserID, id, model.TaskCancellationIntent{Source: source}); err != nil {
			latest, readErr := s.repo.TaskForUser(run.UserID, id)
			if readErr != nil || !cloudAgentTaskTerminal(latest.Status) {
				return false, err
			}
		}
	}
	if state.MediaBatch.inFlight() > 0 || state.MediaBatch.active() {
		// 批次执行器把在途条目的最终状态回写画布后，会再次进入这里完成收尾。
		s.startCloudAgentMediaBatchRunner(run.UserID, run.ID)
		return true, nil
	}
	return false, nil
}

func (s *Service) cancelCloudAgentCleanupTasks(ctx context.Context, run *model.CloudAgentExecution, activeID, mediaID string) (map[string]bool, error) {
	seen := map[string]bool{}
	for _, id := range []string{run.ID, activeID, mediaID} {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		task, err := s.repo.TaskForUser(run.UserID, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if task.Status == model.TaskStatusQueued || task.Status == model.TaskStatusRunning {
			source := model.TaskCancellationParentFailed
			if run.Status == "cancelled" {
				source = model.TaskCancellationParentCancelled
			}
			if _, err = s.TaskApplication.CancelTaskWithIntent(ctx, run.UserID, id, model.TaskCancellationIntent{Source: source}); err != nil {
				// Completion may win the cancellation race. Re-read rather than
				// treating a truthful terminal result as a permanent cleanup error.
				latest, readErr := s.repo.TaskForUser(run.UserID, id)
				if readErr != nil || !cloudAgentTaskTerminal(latest.Status) {
					return nil, err
				}
			}
		}
	}
	return seen, nil
}

// Media runtime lifecycle adapters share the original recovery and cancellation authority.
func (s *Service) StartAgentMediaRunner(userID, runID string, execute func(context.Context) error) error {
	if s == nil || runID == "" || execute == nil {
		return mediaflow.ErrUnavailable
	}
	key := "batch:" + runID
	ctx, cancel := context.WithCancel(context.Background())
	s.mediaBatchMu.Lock()
	if s.mediaBatchClosed {
		s.mediaBatchMu.Unlock()
		cancel()
		return mediaflow.ErrUnavailable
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

func (s *Service) VerifyAgentMediaDirectory(run mediaflow.Run) error {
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

func (s *Service) TerminateAgentMedia(run mediaflow.Run, message string) error {
	if s == nil {
		return mediaflow.ErrUnavailable
	}
	row, err := s.repo.CloudAgent(run.UserID, run.RunID)
	if err != nil {
		return err
	}
	return s.terminateCloudAgent(row, message)
}

func (s *Service) FinishAgentMediaCleanup(ctx context.Context, run mediaflow.Run) error {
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
func (s *Service) cloudAgentStoryboardOperation(run *model.CloudAgentExecution, state *cloudAgentRuntime) (runops.StoryboardExecution, error) {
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
func (s *Service) executeCloudAgentStoryboard(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	op, err := s.cloudAgentStoryboardOperation(run, state)
	if err != nil {
		return err
	}
	return runops.ExecuteStoryboard(op, runops.StoryboardMode{ReadOnly: state.Request.ReadOnlyProfile, RequestApproval: state.Request.PermissionMode == "request_approval", HasApproval: state.Approval != nil}, call)
}
func (s *Service) recordStoryboardResult(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, result any, cause error) error {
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
func (s *Service) registerCloudAgentStoryboardTask(tx *repository.Repository, run *model.CloudAgentExecution, canvasID string, plan *cloudAgentMediaPlan, task *model.Task) error {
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
func (s *Service) materializeCloudAgentStoryboardTask(task *model.Task) error {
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
	service *Service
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

func canvasRuntimeEventRecorder(runID string, state *cloudAgentRuntime) cloudAgentMutationRecorder {
	ctx := canvasRuntimeContext("", state)
	ctx.RunID = runID
	return canvasruntime.CloudAgentCanvasEventRecorder(runID, ctx, cloudAgentMutationRecorderForRun(runID))
}

func (s *Service) RecordAgentMediaCanvasMutation(tx *repository.Repository, run *model.CloudAgentExecution, input canvasruntime.Mutation) error {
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

func (s *Service) RecordAgentMediaCompletion(tx *repository.Repository, run *model.CloudAgentExecution, taskID, before string) error {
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

func (s *Service) ResolveAgentCanvasNodeSelection(tx *repository.Repository, userID, token string) (runops.NodeSelection, error) {
	if s == nil || tx == nil {
		return runops.NodeSelection{}, runops.ErrUnavailable
	}
	selection, err := s.resolveCloudAgentSelectionID(userID, token, tx)
	return runops.NodeSelection{LogicalModelID: selection.LogicalModelID, ChannelModelID: selection.ChannelModelID, ChannelID: selection.ChannelID, ModelKey: selection.ChannelModelKey}, err
}

func (s *Service) IssueAgentCanvasNodeSelection(userID, id string) (string, error) {
	if s == nil {
		return "", runops.ErrUnavailable
	}
	return s.issueCloudAgentSelectionID(userID, cloudAgentSelection{ChannelModelID: id})
}

func cloudAgentCanvasEventRecorder(runID string, state *cloudAgentRuntime) cloudAgentMutationRecorder {
	return canvasRuntimeEventRecorder(runID, state)
}

func emitCloudAgentCanvasChange(repo *repository.Repository, runID string, state *cloudAgentRuntime, input cloudAgentMutationInput) error {
	return canvasruntime.EmitCloudAgentCanvasChange(repo, runID, canvasRuntimeContext(input.UserID, state), input)
}

func emitCloudAgentCanvasDocuments(runID string, state *cloudAgentRuntime, input cloudAgentMutationInput, before, after map[string]any, revision int64) error {
	return canvasruntime.EmitCloudAgentCanvasDocuments(runID, canvasRuntimeContext(input.UserID, state), input, before, after, revision)
}

func emitCloudAgentCanvasChangeSet(runID string, state *cloudAgentRuntime, input cloudAgentMutationInput, before, after map[string]any, revision int64, changes commands.ChangeSet, extras map[string]any) error {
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
