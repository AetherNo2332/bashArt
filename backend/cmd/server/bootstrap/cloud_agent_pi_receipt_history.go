package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/agent/pi"
	agentprewarm "yingce/backend/internal/agent/prewarm"
	agentruntime "yingce/backend/internal/agent/runtime"
	agentscheduler "yingce/backend/internal/agent/scheduler"
	"yingce/backend/internal/agent/sessiontools"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/canvascommand/execute"
	"yingce/backend/internal/canvascommand/plan"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/observability"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

type PiHistoricalToolReceipt = pi.HistoricalToolReceipt

func piCheckpointAssistantEntryID(input PiMessageCheckpoint) string {
	return pi.CheckpointAssistantEntryID(input)
}

type piHistoricalFinishEnvelope struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Message struct {
		Role      string `json:"role"`
		Timestamp int64  `json:"timestamp"`
		Content   []struct {
			Type      string          `json:"type"`
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"content"`
	} `json:"message"`
}

func (s *Host) piHistoricalFinishReceipts(current *model.CloudAgentExecution, entries []PiAgentSessionEntry) ([]PiHistoricalToolReceipt, error) {
	return pi.RecoverHistoricalFinishReceipts(current.ID, entries, piHistoricalFinishHost{service: s, current: current, states: map[string]*cloudAgentRuntime{}})
}

type piHistoricalFinishHost struct {
	service *Host
	current *model.CloudAgentExecution
	states  map[string]*cloudAgentRuntime
}

func (h piHistoricalFinishHost) HistoricalFinish(runID string) (*pi.HistoricalFinishState, error) {
	previous, err := h.service.piHistoricalRunState(h.current, runID, h.states)
	if err != nil || previous == nil {
		return nil, err
	}
	view := &pi.HistoricalFinishState{AssistantEntryID: previous.PiToolBatchAssistantEntryID}
	for _, call := range previous.Calls {
		item := pi.HistoricalFinishCall{ID: call.ID, Name: call.Function.Name, Arguments: call.Function.Arguments}
		if receipt := piToolReceipt(previous, previous.PiToolBatchTaskID, call.ID); receipt != nil {
			item.Receipt = &pi.HistoricalToolReceipt{Result: receipt.Result, IsError: receipt.IsError}
		}
		view.Calls = append(view.Calls, item)
	}
	return view, nil
}
func cloudAgentFinishArgumentsEquivalent(callArguments string, recorded json.RawMessage) bool {
	return pi.FinishArgumentsEquivalent(callArguments, recorded)
}
func (s *Host) piHistoricalRunState(current *model.CloudAgentExecution, runID string, states map[string]*cloudAgentRuntime) (*cloudAgentRuntime, error) {
	if previous, loaded := states[runID]; loaded {
		return previous, nil
	}
	row, err := s.repo.CloudAgent(current.UserID, runID)
	if err != nil {
		if s.repo.IsMissing(err) {
			states[runID] = nil
			return nil, nil
		}
		return nil, err
	}
	if row.Engine != "pi" || !cloudAgentRunTerminal(row.Status) || kernel.FirstNonEmpty(row.ConversationID, row.ID) != kernel.FirstNonEmpty(current.ConversationID, current.ID) {
		states[runID] = nil
		return nil, nil
	}
	decoded, err := cloudAgentDecode(row)
	if err != nil {
		return nil, err
	}
	states[runID] = &decoded
	return &decoded, nil
}
func piMissingHistoricalFinishCalls(entries []PiAgentSessionEntry) map[string]bool {
	return pi.MissingHistoricalFinishCalls(entries)
}

type PiRuntimePhaseRequest = agentscheduler.RuntimePhaseRequest

func (s *Host) cloudAgentAppendOperationEvent(userID, runID, kind string, payload map[string]any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	s.AgentOperationsRuntime.AppendOperationEvent(userID, runID, kind, raw)
}
func (s *Host) PiControl(userID, runID, owner string) (json.RawMessage, error) {
	if s == nil {
		return nil, agentscheduler.ErrUnavailable
	}
	control, err := s.AgentOperationsRuntime.PiControl(userID, runID, owner)
	if err != nil {
		return nil, err
	}
	if control.PendingInterjections == nil {
		return json.Marshal(struct {
			Status string `json:"status"`
		}{Status: control.Status})
	}
	return json.Marshal(struct {
		Status                   string                      `json:"status"`
		PendingInterjections     []PiPendingInterjection     `json:"pendingInterjections"`
		PendingContextCompaction *PiPendingContextCompaction `json:"pendingContextCompaction"`
	}{control.Status, control.PendingInterjections, control.PendingContextCompaction})
}
func (s *Host) PiToolAdvanceAsync(userID, runID, owner, taskID, callID string) (*PiToolReceipt, error) {
	v, err := s.AgentOperationsRuntime.PiToolAdvanceAsync(userID, runID, owner, taskID, callID)
	return agentOperationReceiptFromOwner(v), err
}
func agentOperationReceiptToOwner(v *PiToolReceipt) *agentscheduler.ToolReceipt {
	if v == nil {
		return nil
	}
	return &agentscheduler.ToolReceipt{Suspended: v.Suspended, OperationID: v.OperationID, CallID: v.CallID, Pending: v.Pending, Result: v.Result, IsError: v.IsError, Terminated: v.Terminated}
}
func agentOperationReceiptFromOwner(v *agentscheduler.ToolReceipt) *PiToolReceipt {
	if v == nil {
		return nil
	}
	return &PiToolReceipt{Suspended: v.Suspended, OperationID: v.OperationID, CallID: v.CallID, Pending: v.Pending, Result: v.Result, IsError: v.IsError, Terminated: v.Terminated}
}
func agentOperationView(state *cloudAgentRuntime, taskID, callID string) agentscheduler.OperationView {
	calls := make([]agentscheduler.OperationCall, 0, len(state.Calls))
	for _, call := range state.Calls {
		calls = append(calls, agentscheduler.OperationCall{ID: call.ID, Name: call.Function.Name})
	}
	return agentscheduler.OperationView{BatchTaskID: state.PiToolBatchTaskID, CallIndex: state.CallIndex, Calls: calls, Receipt: agentOperationReceiptToOwner(piToolReceipt(state, taskID, callID))}
}
func (s *Host) AgentOperationView(run *model.CloudAgentExecution, taskID, callID string) (agentscheduler.OperationView, error) {
	state, err := cloudAgentDecode(run)
	if err != nil {
		return agentscheduler.OperationView{}, err
	}
	return agentOperationView(&state, taskID, callID), nil
}
func (s *Host) AgentOperationAdvance(userID, runID, owner, taskID, callID string) (*agentscheduler.ToolReceipt, error) {
	v, err := s.PiToolAdvance(userID, runID, owner, taskID, callID)
	return agentOperationReceiptToOwner(v), err
}
func (s *Host) AgentOperationAppendEvent(userID, runID, kind string, raw json.RawMessage) error {
	run, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		return err
	}
	return s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		state, err := cloudAgentDecode(current)
		if err != nil {
			return err
		}
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			return err
		}
		state.event(runID, kind, payload)
		return cloudAgentSave(current, &state)
	})
}
func (s *Host) recordCloudAgentToolReceipt(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, result any, toolErr error) error {
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		cloudAgentRecordToolResult(current, state, call, result, toolErr)
		return cloudAgentSave(current, state)
	})
}

type cloudAgentToolOutcome struct {
	result          any
	toolErr         error
	finished        bool
	err             error
	canvasPlanState *plan.PlanState
}

func cloudAgentToolFinished(err error) cloudAgentToolOutcome {
	return cloudAgentToolOutcome{finished: true, err: err}
}
func (s *Host) settleCloudAgentToolResult(tc *cloudAgentToolCheckpoint, current *model.CloudAgentExecution, outcome cloudAgentToolOutcome) error {
	run, state, call := tc.run, tc.state, tc.call
	result, toolErr := outcome.result, outcome.toolErr
	var loop *cloudAgentReadLoopError
	readLoop := errors.As(toolErr, &loop)
	return sessiontools.Settle(sessiontools.Settlement{Name: call.Function.Name, ToolError: toolErr,
		Write: cloudAgentWriteCall(call), ReadLoop: readLoop, BusinessError: toolErr == nil || cloudAgentToolErrorIsBusiness(toolErr), BatchPending: cloudAgentGenerateBatchPending(state, call)}, sessiontools.SettlementPorts{
		Observe:    func() { s.observeCloudAgentDispatchedTool(run, state, call, toolErr) },
		Invalidate: func() { cloudAgentInvalidateReadCache(state) },
		ReadLoop: func() error {
			cloudAgentRecordToolResult(current, state, call, result, toolErr)
			current.Status = "failed"
			current.FailureMessage = kernel.TruncateRunes(loop.Error(), 1000)
			cloudAgentDropInterjections(run.ID, "本轮已结束："+kernel.TruncateRunes(current.FailureMessage, 120), state)
			state.event(run.ID, "run_failed", map[string]any{"text": current.FailureMessage, "reason": loop.Reason(), "toolName": call.Function.Name, "readCount": loop.Count})
			return saveCloudAgentToolCheckpoint(current, state, outcome)
		},
		PlanUpdated: func() {
			state.event(run.ID, "plan_updated", map[string]any{"items": state.Plan, "pendingTitles": cloudAgentPendingPlanItems(state.Plan)})
		},
		AskUser: func() error {
			payload, _ := result.(map[string]any)
			state.event(run.ID, "user_question", payload)
			cloudAgentRecordToolResult(current, state, call, result, nil)
			skipRemainingCloudAgentCalls(run.ID, state)
			current.Status = "completed"
			return saveCloudAgentToolCheckpoint(current, state, outcome)
		},
		Finish:  func() (bool, error) { return s.settleCloudAgentFinishRun(tc, current, result) },
		Receipt: func() { cloudAgentRecordToolResult(current, state, call, result, toolErr) },
		Save:    func() error { return saveCloudAgentToolCheckpoint(current, state, outcome) },
	})
}
func (s *Host) observeCloudAgentDispatchedTool(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, err error) {
	status, reason := observability.StatusCompleted, ""
	if err != nil {
		status = observability.StatusFailed
		reason = err.Error()
	}
	s.RecordObservability(observability.Event{TaskID: run.ActiveTaskID, RunID: run.ID, TraceID: cloudAgentRuntimeTraceID(state), Kind: observability.KindTool, ToolType: call.Function.Name, Status: status, StartedAt: time.Now().UTC(), EndedAt: time.Now().UTC(), Reason: reason})
}
func cloudAgentGenerateBatchPending(state *cloudAgentRuntime, call cloudAgentCall) bool {
	return state != nil && call.Function.Name == "canvas" && state.MediaBatch.Active() && state.MediaBatch.CallID == call.ID
}
func saveCloudAgentToolCheckpoint(current *model.CloudAgentExecution, state *cloudAgentRuntime, outcome cloudAgentToolOutcome) error {
	if outcome.toolErr == nil && outcome.canvasPlanState != nil {
		state.CanvasPlanState = outcome.canvasPlanState
	}
	return cloudAgentSave(current, state)
}
func (s *Host) settleCloudAgentFinishRun(tc *cloudAgentToolCheckpoint, current *model.CloudAgentExecution, result any) (bool, error) {
	run, state, call := tc.run, tc.state, tc.call
	return sessiontools.Finish(sessiontools.FinishFacts{Accepted: cloudAgentFinishRunAccepted(result), Exhausted: cloudAgentFinishRunExhausted(result), Continuation: tc.finishContinuation != nil && tc.finishBatch != nil}, sessiontools.FinishPorts{
		Arm: func() error {
			raw, err := json.Marshal(state.Request)
			if err != nil {
				return err
			}
			batch, err := tc.repo.ArmAgentGenerationBatch(run.UserID, tc.finishBatch.ID, tc.finishContinuation.When, tc.finishContinuation.Instruction, string(raw))
			if err == nil {
				tc.finishBatch = batch
			}
			return err
		},
		DetachCollecting: func() error {
			if tc.repo == nil {
				return nil
			}
			batch, err := tc.repo.AgentGenerationBatchBySourceRun(run.UserID, run.ID)
			if err == nil && batch.Status == model.AgentGenerationBatchCollecting {
				return tc.repo.DetachAgentGenerationBatch(run.UserID, batch.ID)
			}
			return nil
		},
		Complete: func() error { return cloudAgentCompleteByFinishRun(current, state, run.ID, call, result) },
		Observe: func() {
			s.RecordObservability(observability.Event{TaskID: run.ActiveTaskID, RunID: run.ID, TraceID: cloudAgentRuntimeTraceID(state), Kind: observability.KindTask, Status: observability.StatusCompleted, EndedAt: time.Now().UTC()})
		},
		FailBlocked: func() error {
			block := cloudAgentEvaluateCompletion(state)
			block.Attempt = state.CompletionNudgeAttempt
			cloudAgentRecordToolResult(current, state, call, result, nil)
			return cloudAgentFailBlockedCompletion(current, state, run.ID, block)
		},
		DetachTerminated: func() error { return s.detachTerminatedGenerationBatch(tc.repo, run.UserID, run.ID) },
	})
}

// CLI retains only the shared checkpoint codec and existing tool dispatch seam.
// Session admission, Begin patch policy and persistence are canvas/cmd owned.
type cloudAgentCLICodec struct{ service *Host }
type cloudAgentCLIEnvelope struct {
	Row        *model.CloudAgentExecution      `json:"row"`
	Journal    []model.CloudAgentEventRecord   `json:"journal"`
	Transcript []model.CloudAgentMessageRecord `json:"transcript"`
}

func cloudAgentCLIEnvelopeDecode(raw json.RawMessage) (*model.CloudAgentExecution, error) {
	var envelope cloudAgentCLIEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, err
	}
	if envelope.Row == nil {
		return nil, runops.ErrUnavailable
	}
	envelope.Row.Journal, envelope.Row.Transcript = envelope.Journal, envelope.Transcript
	return envelope.Row, nil
}
func cloudAgentCLIEnvelopeEncode(row *model.CloudAgentExecution) (json.RawMessage, error) {
	return json.Marshal(cloudAgentCLIEnvelope{Row: row, Journal: row.Journal, Transcript: row.Transcript})
}

func (s *Host) AgentCanvasCLIBindings() (runops.CLICodec, canvasruntime.CLIHost, error) {
	if s == nil || s.repo == nil {
		return nil, nil, runops.ErrUnavailable
	}
	return cloudAgentCLICodec{service: s}, canvasCLIHost{}, nil
}

func (c cloudAgentCLICodec) NewCheckpoint(seed runops.CLISeed, initial json.RawMessage) (json.RawMessage, error) {
	if c.service == nil {
		return nil, runops.ErrUnavailable
	}
	row, err := cloudAgentCLIEnvelopeDecode(initial)
	if err != nil {
		return nil, err
	}
	state, err := cloudAgentCLIInitialState(seed)
	if err != nil {
		return nil, err
	}
	if err = cloudAgentSave(row, state); err != nil {
		return nil, err
	}
	return cloudAgentCLIEnvelopeEncode(row)
}
func (c cloudAgentCLICodec) OpenCheckpoint(raw json.RawMessage) (runops.CLIStagedExecution, error) {
	if c.service == nil {
		return nil, runops.ErrUnavailable
	}
	row, err := cloudAgentCLIEnvelopeDecode(raw)
	if err != nil {
		return nil, err
	}
	state, err := cloudAgentDecodeForExecution(row)
	if err != nil {
		return nil, err
	}
	return runops.NewCLIStagedExecution(&cloudAgentCLICheckpoint{service: c.service, run: row, state: &state})
}

type cloudAgentCLICheckpoint struct {
	service *Host
	run     *model.CloudAgentExecution
	state   *cloudAgentRuntime
}

func (h *cloudAgentCLICheckpoint) RunID() string { return h.run.ID }
func (h *cloudAgentCLICheckpoint) Approval() (*runops.CLIApproval, error) {
	raw, err := json.Marshal(h.state)
	if err != nil {
		return nil, err
	}
	return runops.CLIApprovalFromCheckpoint(raw)
}
func (h *cloudAgentCLICheckpoint) Checkpoint() (json.RawMessage, error) { return json.Marshal(h.state) }
func (h *cloudAgentCLICheckpoint) ApplyCheckpoint(changes []checkpointpatch.Change) error {
	return cloudAgentApplyCheckpointChanges(h.state, changes)
}
func (h *cloudAgentCLICheckpoint) SetStatus(status string) { h.run.Status = status }
func (h *cloudAgentCLICheckpoint) InjectToken(call cloudAgentCall) (cloudAgentCall, error) {
	return cloudAgentCallWithServerToken(h.state, call)
}
func (h *cloudAgentCLICheckpoint) RecordTokenError(call cloudAgentCall, err error) error {
	return h.service.recordCloudAgentToolReceipt(h.run, h.state, call, nil, err)
}
func (h *cloudAgentCLICheckpoint) Dispatch(call cloudAgentCall) error {
	return h.service.routeCloudAgentToolCall(h.run, h.state, call, true)
}
func (h *cloudAgentCLICheckpoint) CanonicalContent(id string) string {
	return canvasruntime.CanvasCLICanonicalToolContent(h.state.Canonical.Messages, id)
}
func (h *cloudAgentCLICheckpoint) Export(current json.RawMessage) (json.RawMessage, error) {
	row, err := cloudAgentCLIEnvelopeDecode(current)
	if err != nil {
		return nil, err
	}
	// Dispatch commits canonical receipts through its own row CAS. Close must
	// serialize that current durable checkpoint, never replay an earlier in-memory
	// state over concurrent/interleaved updates. All accepted paths already save.
	currentState, err := cloudAgentDecode(row)
	if err != nil {
		return nil, err
	}
	if err = cloudAgentSave(row, &currentState); err != nil {
		return nil, err
	}
	return cloudAgentCLIEnvelopeEncode(row)
}

func (s *Host) ExecuteCanvasCommand(userID, canvasID, sessionID, command string) (canvas.CLIResult, error) {
	if s == nil || s.AgentCanvasCLI == nil {
		return canvas.CLIResult{}, runops.ErrUnavailable
	}
	return s.AgentCanvasCLI.ExecuteCanvasCommand(userID, canvasID, sessionID, command)
}

func prepareCloudAgentHistory(repo *repository.Repository, userID, canvasID, runID string, call cloudAgentCall) (*canvasruntime.HistoryPlan, error) {
	return canvasruntime.PrepareHistory(repo, userID, canvasID, runID, call)
}
func applyCloudAgentHistory(repo *repository.Repository, userID, canvasID, runID string, state *cloudAgentRuntime, call cloudAgentCall, policy platform.RuntimePolicySetting, services ...*Host) (any, error) {
	return firstService(services...).applyCloudAgentHistory(repo, userID, canvasID, runID, state, call, policy)
}
func (s *Host) applyCloudAgentHistory(repo *repository.Repository, userID, canvasID, runID string, state *cloudAgentRuntime, call cloudAgentCall, policy platform.RuntimePolicySetting) (any, error) {
	return canvasruntime.ApplyHistory(repo, userID, canvasID, runID, call, canvasDocumentWriter{policy: policy, service: s}, func(tx *repository.Repository, input canvasruntime.Mutation) error {
		return emitCloudAgentCanvasChange(tx, runID, state, input)
	})
}

// Canvas-owned wire identities retained for shared checkpoint consumers.
type cloudAgentCanvasReadLedger = canvasruntime.CanvasReadLedger
type cloudAgentCanvasWriteContext = canvasruntime.WriteContext
type cloudAgentProjectionMode = canvasruntime.CloudAgentProjectionMode
type cloudAgentImageInspection = canvasruntime.ImageInspection
type cloudAgentCanvasReadOptions = canvasruntime.CanvasReadOptions

const cloudAgentReadFreshnessVersion = canvasruntime.CloudAgentReadFreshnessVersion
const cloudAgentProjectionIndex = canvasruntime.CloudAgentProjectionIndex
const cloudAgentProjectionPage = canvasruntime.CloudAgentProjectionPage
const cloudAgentProjectionDetail = canvasruntime.CloudAgentProjectionDetail

var canvasShellError = canvasruntime.CanvasShellError
var cloudAgentCanvasReadView = canvasruntime.CloudAgentCanvasReadView
var cloudAgentCanvasHash = canvasruntime.CloudAgentCanvasHash
var cloudAgentCanvasContent = canvasruntime.CloudAgentCanvasContent
var cloudAgentMediaContentHash = canvasruntime.CloudAgentMediaContentHash
var validateCloudAgentReferenceMigration = canvasruntime.ValidateCloudAgentReferenceMigration
var cloudAgentRecordDeliveredRevisions = canvasruntime.CloudAgentRecordDeliveredRevisions
var resolveCloudAgentCanvasCommandApproval = canvasruntime.ResolveCloudAgentCanvasCommandApproval
var prepareCloudAgentCanvasCommandPlan = canvasruntime.PrepareCloudAgentCanvasCommandPlan

var cloudAgentCanvasStatePageSelected = canvasReadAdapter().PageSelected
var cloudAgentCanvasState = canvasReadAdapter().State
var cloudAgentCanvasStateWithRelated = canvasReadAdapter().WithRelated

type CanvasCLIResult = canvas.CLIResult
type CloudAgentPrewarmTool = agentprewarm.Tool
type CloudAgentSkillMountChange = agentprewarm.MountChange
type CloudAgentPrewarmProgram = canvasruntime.CloudAgentPrewarmProgram

const cloudAgentCanvasToolName = "canvas"

var cloudAgentPrewarmProgramAppendCommand = canvasruntime.CloudAgentPrewarmProgramAppendCommand
var validateCloudAgentPrewarmProgram = runops.ValidatePrewarmProgram

// Shared checkpoint/wire adapters; domain decisions execute through injected owners.
func (s *Host) readCanvasCommandFacade(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	session, owned, before, err := s.canvasFacadeSession(userID, state, call, platform.RuntimePolicySetting{}, cloudAgentFacadeStoreFunc(func(scope runops.FacadeScope, owned *runops.FacadeState) (runops.FacadePorts, error) {
		if s.AgentCanvasFacadeForStore == nil {
			return runops.FacadePorts{}, runops.ErrUnavailable
		}
		return s.AgentCanvasFacadeForStore(repo, scope, owned)
	}))
	if err != nil {
		return nil, err
	}
	current, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	raw, effect, err := runops.ReadFacadeOperation(context.Background(), session, owned, before, current, call)
	if err != nil {
		return nil, err
	}
	if err = cloudAgentApplyCheckpointChanges(state, effect.Changes); err != nil {
		return nil, err
	}
	for _, event := range effect.Events {
		state.event(event.RunID, event.Kind, canvasReadPortObject(event.Payload))
	}
	return canvasRuleResult(raw, nil)
}

type canvasFacadeTransactionBinding struct {
	open    func() (*runops.CommandSession, *runops.FacadeState, json.RawMessage, error)
	current func() (json.RawMessage, error)
	stage   func(runops.FacadeEffect) error
}

func (p canvasFacadeTransactionBinding) Session() (*runops.CommandSession, *runops.FacadeState, json.RawMessage, error) {
	return p.open()
}
func (p canvasFacadeTransactionBinding) CurrentCheckpoint() (json.RawMessage, error) {
	return p.current()
}
func (p canvasFacadeTransactionBinding) StageEffects(e runops.FacadeEffect) error { return p.stage(e) }

type canvasFacadeOperationBinding struct {
	transaction func(func(runops.FacadeTransaction) error) error
	publish     func(runops.FacadeEffect) error
}

func (p canvasFacadeOperationBinding) WithTransaction(f func(runops.FacadeTransaction) error) error {
	return p.transaction(f)
}
func (p canvasFacadeOperationBinding) PublishFacadeEffects(e runops.FacadeEffect) error {
	return p.publish(e)
}

func (s *Host) runCanvasCommandFacade(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, repo *repository.Repository, policy platform.RuntimePolicySetting) (any, *plan.PlanState, error) {
	if run == nil || state == nil || repo == nil {
		return nil, nil, runops.ErrUnavailable
	}
	// Only the shared codec stages runtime effects; command rules never receive a runtime copy.
	staged := *state
	staged.Events = append([]cloudAgentEvent(nil), state.Events...)
	view := runops.CommandView{Cursor: state.CanvasPlanState}
	if state.Approval != nil {
		view.ApprovalDecision, view.ApprovalCallHash = state.Approval.Decision, state.Approval.CallHash
	}
	operation := canvasFacadeOperationBinding{
		transaction: func(apply func(runops.FacadeTransaction) error) error {
			return repo.Transaction(func(tx *repository.Repository) error {
				return apply(canvasFacadeTransactionBinding{
					open: func() (*runops.CommandSession, *runops.FacadeState, json.RawMessage, error) {
						return s.canvasFacadeSession(run.UserID, state, call, policy, cloudAgentFacadeStoreFunc(func(scope runops.FacadeScope, owned *runops.FacadeState) (runops.FacadePorts, error) {
							if s.AgentCanvasFacadeForStore == nil {
								return runops.FacadePorts{}, runops.ErrUnavailable
							}
							return s.AgentCanvasFacadeForStore(tx, scope, owned)
						}), run.ID)
					},
					current: func() (json.RawMessage, error) { return json.Marshal(state) },
					stage: func(effect runops.FacadeEffect) error {
						staged = *state
						staged.Events = append([]cloudAgentEvent(nil), state.Events...)
						if err := cloudAgentApplyCheckpointChanges(&staged, effect.Changes); err != nil {
							return err
						}
						for _, event := range effect.Events {
							staged.event(event.RunID, event.Kind, canvasReadPortObject(event.Payload))
						}
						return nil
					},
				})
			})
		},
		publish: func(runops.FacadeEffect) error {
			state.Events, state.CanvasRead, state.MediaBatch, state.ServerSnapshotHashes = staged.Events, staged.CanvasRead, staged.MediaBatch, staged.ServerSnapshotHashes
			return nil
		},
	}
	result, err := runops.ExecuteFacadeOperation(context.Background(), operation, call, view)
	if err != nil {
		return nil, nil, err
	}
	var receipt execute.Receipt
	if err := json.Unmarshal(result.Receipt, &receipt); err != nil {
		return nil, nil, err
	}
	return receipt, result.Cursor, nil
}

var canvasCommandCompileFacade = runops.CompileFacade

var toFacadeCall = runops.ToFacadeCall

var fromFacadeCall = runops.FromFacadeCall

func receiptToApp(receipt execute.Receipt, program *cloudAgentCanvasProgram) (any, []cloudAgentCanvasOpOutcome) {
	raw, outcomes, err := runops.FacadeReceipt(receipt, program)
	if err != nil {
		panic(err)
	}
	var value map[string]any
	if err = json.Unmarshal(raw, &value); err != nil {
		panic(err)
	}
	return value, outcomes
}

type cloudAgentFinishRunContinuation = agentruntime.FinishContinuation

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
	return agentruntime.FinishRunArguments(call.Function.Arguments, cloudAgentMaxOutputBytes)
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
