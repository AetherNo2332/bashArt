package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvascommand"
	commandplan "yingce/backend/internal/canvascommand/plan"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type step17CanvasFacadeHooks struct {
	Documents func(*repository.Repository) (canvasapp.AgentDocumentPort, error)
	NodeHosts func(*repository.Repository, string) (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error)
	Media     func(*repository.Repository) (*mediaflow.Runtime, error)
}
type step17CanvasFacade struct {
	repo      *repository.Repository
	scope     runops.FacadeScope
	state     *runops.FacadeState
	documents canvasapp.AgentDocumentPort
	hooks     step17CanvasFacadeHooks
}

func newStep17CanvasFacadeFactory(hooks step17CanvasFacadeHooks) func(*repository.Repository, runops.FacadeScope, *runops.FacadeState) (runops.FacadePorts, error) {
	return func(tx *repository.Repository, scope runops.FacadeScope, state *runops.FacadeState) (runops.FacadePorts, error) {
		if tx == nil || state == nil || hooks.Documents == nil || hooks.NodeHosts == nil || hooks.Media == nil {
			return runops.FacadePorts{}, runops.ErrUnavailable
		}
		documents, err := hooks.Documents(tx)
		if err != nil {
			return runops.FacadePorts{}, err
		}
		if documents == nil {
			return runops.FacadePorts{}, runops.ErrUnavailable
		}
		h := &step17CanvasFacade{tx, scope, state, documents, hooks}
		media, err := hooks.Media(tx)
		if err != nil {
			return runops.FacadePorts{}, err
		}
		generate := &mediaflow.FacadeGeneration{Runtime: media, Scope: scope, State: state, ResolveBatch: h.batch, SimulatedNode: h.simulatedNode, RecordMutation: h.mediaMutation}
		return runops.FacadePorts{Revision: h.revision, Read: h.read, Validate: h.validate, Write: h.write, Preview: h.preview, RecordRevisions: h.revisions, ResolveCreated: h.resolve, Generate: generate}, nil
	}
}
func (h *step17CanvasFacade) runtimeContext() canvasruntime.Context {
	return canvasruntime.Context{UserID: h.scope.UserID, CanvasID: h.scope.CanvasID, RunID: h.scope.RunID, CallID: h.scope.Call.ID, HasCall: h.scope.Call.ID != "", PermissionMode: h.scope.PermissionMode, State: h.state}
}
func (h *step17CanvasFacade) models(tx *repository.Repository, userID string) (*canvasruntime.NodeModels, error) {
	identity, projection, err := h.hooks.NodeHosts(tx, userID)
	if err != nil {
		return nil, err
	}
	if identity == nil || projection == nil {
		return nil, runops.ErrUnavailable
	}
	return canvasruntime.NewNodeModels(identity, projection), nil
}
func (h *step17CanvasFacade) projection(tx *repository.Repository, userID string) *canvasruntime.NodeFieldProjection {
	_, projection, err := h.hooks.NodeHosts(tx, userID)
	if err != nil {
		projection = &runops.NodeProjectionHost{Cause: err}
	}
	if projection == nil {
		projection = &runops.NodeProjectionHost{}
	}
	return canvasruntime.NewNodeFieldProjection(nil, projection)
}
func (h *step17CanvasFacade) revision(userID, canvasID string) (int64, error) {
	row, err := h.repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return 0, err
	}
	return row.Revision, nil
}
func (h *step17CanvasFacade) revisions(raw json.RawMessage, keys []string) (json.RawMessage, error) {
	var ledger *canvasruntime.CanvasReadLedger
	if err := json.Unmarshal(raw, &ledger); err != nil {
		return nil, err
	}
	canvasruntime.CloudAgentRecordLedgerEntityRevisions(h.repo, h.scope.UserID, h.scope.CanvasID, ledger, keys...)
	return json.Marshal(ledger)
}
func (h *step17CanvasFacade) validate(call canvascommand.Call, raw json.RawMessage) error {
	var ledger *canvasruntime.CanvasReadLedger
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &ledger); err != nil {
			return err
		}
	}
	models, err := h.models(h.repo, h.scope.UserID)
	if err != nil {
		return err
	}
	_, err = canvasruntime.PrepareCloudAgentCanvasCommandPlan(h.repo, h.scope.UserID, h.scope.CanvasID, runops.FromFacadeCall(call), &canvasruntime.WriteContext{Ledger: ledger, RequireRead: true, Models: models, NewFieldProjection: h.projection})
	return err
}
func (h *step17CanvasFacade) write(call canvascommand.Call) (json.RawMessage, error) {
	models, err := h.models(h.repo, h.scope.UserID)
	if err != nil {
		return nil, err
	}
	recorder := canvasruntime.CloudAgentCanvasEventRecorder(h.scope.RunID, h.runtimeContext(), canvasruntime.MutationRecorderForRun(h.scope.RunID))
	result, err := canvasruntime.ApplyCloudAgentCanvasCommandWithContext(h.repo, h.scope.UserID, h.scope.CanvasID, runops.FromFacadeCall(call), step17CanvasFacadeWriter{h.hooks.Documents}, &canvasruntime.WriteContext{Models: models, NewFieldProjection: h.projection}, recorder)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}
func (h *step17CanvasFacade) preview(call canvascommand.Call, raw json.RawMessage) (canvascommand.Preview, error) {
	var ledger *canvasruntime.CanvasReadLedger
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &ledger); err != nil {
			return canvascommand.Preview{}, err
		}
	}
	models, err := h.models(h.repo, h.scope.UserID)
	if err != nil {
		return canvascommand.Preview{}, err
	}
	_, preview, err := canvasruntime.ResolveCloudAgentCanvasCommandApproval(h.repo, h.scope.UserID, h.scope.CanvasID, runops.FromFacadeCall(call), &canvasruntime.WriteContext{Ledger: ledger, RequireRead: true, Models: models, NewFieldProjection: h.projection})
	if err != nil {
		return canvascommand.Preview{}, err
	}
	out := canvascommand.Preview{Kind: preview.Kind, Title: preview.Title, Description: preview.Description}
	for _, item := range preview.Items {
		out.Items = append(out.Items, canvascommand.PreviewItem{Operation: item.Operation, NodeID: item.NodeID, NodeTitle: item.NodeTitle, Summary: item.Summary, Details: append([]string{}, item.Details...), Fields: append([]string{}, item.Fields...)})
	}
	return out, nil
}
func (h *step17CanvasFacade) resolve(command string) (string, error) {
	return canvasruntime.ResolveCreatedNode(h.repo, h.scope.UserID, h.scope.CanvasID, command)
}
func (h *step17CanvasFacade) batch(call canvasruntime.Call) (canvasruntime.RunBatchArgs, json.RawMessage, error) {
	args, doc, err := canvasruntime.CloudAgentCanvasRunBatchArgs(h.repo, h.scope.UserID, h.scope.CanvasID, call)
	if err != nil {
		return args, nil, err
	}
	raw, err := json.Marshal(doc)
	return args, raw, err
}
func (h *step17CanvasFacade) simulatedNode(call canvasruntime.Call) (string, error) {
	models, err := h.models(h.repo, h.scope.UserID)
	if err != nil {
		return "", err
	}
	plan, err := canvasruntime.PrepareCloudAgentCanvasCommandPlan(h.repo, h.scope.UserID, h.scope.CanvasID, call, &canvasruntime.WriteContext{Models: models, NewFieldProjection: h.projection})
	if err != nil {
		return "", err
	}
	if len(plan.Preview.Items) == 0 || strings.TrimSpace(plan.Preview.Items[0].NodeID) == "" {
		return "", runops.ErrUnavailable
	}
	return plan.Preview.Items[0].NodeID, nil
}
func (h *step17CanvasFacade) mediaMutation(input mediaflow.Mutation) error {
	after, err := h.documents.ReadDocument(context.Background(), input.Before.UserID, input.Before.CanvasID)
	if err != nil {
		return err
	}
	mutation := canvasruntime.Mutation{RunID: input.RunID, UserID: input.Before.UserID, CanvasID: input.Before.CanvasID, StepID: input.CallID, Operation: input.Operation, BeforeRevision: input.Before.Revision, AfterRevision: after.Revision, BeforeJSON: string(input.Before.Raw), HasSubmittedTask: input.TaskID != ""}
	return canvasruntime.CloudAgentCanvasEventRecorder(h.scope.RunID, h.runtimeContext(), canvasruntime.MutationRecorderForRun(h.scope.RunID))(h.repo, mutation)
}

type step17CanvasFacadeWriter struct {
	documents func(*repository.Repository) (canvasapp.AgentDocumentPort, error)
}

func (w step17CanvasFacadeWriter) SaveDocument(tx *repository.Repository, row *model.CanvasProject, raw json.RawMessage) error {
	if tx == nil || row == nil || w.documents == nil {
		return runops.ErrUnavailable
	}
	port, err := w.documents(tx)
	if err != nil {
		return err
	}
	if port == nil {
		return runops.ErrUnavailable
	}
	before, err := port.ReadDocument(context.Background(), row.UserID, row.ID)
	if err != nil {
		return err
	}
	after, err := port.SaveDocument(context.Background(), canvasapp.AgentDocumentWrite{OwnerID: row.UserID, CanvasID: row.ID, ExpectedRevision: row.Revision, Before: before.Document, Desired: raw, ReconcileReferences: true})
	if err != nil {
		return err
	}
	row.Title, row.ProjectID, row.Revision, row.UpdatedAt = after.Title, after.ProjectID, after.Revision, after.UpdatedAt
	return nil
}

type canvasWriteReads struct {
	board, ops, history func(cloudAgentCall) (json.RawMessage, error)
	bind                func(cloudAgentCall, bool) (json.RawMessage, error)
	director            func(cloudAgentCall) (runops.DirectorWriteResult, error)
}

func (p canvasWriteReads) BuildBoard(c cloudAgentCall) (json.RawMessage, error) { return p.board(c) }
func (p canvasWriteReads) Ops(c cloudAgentCall) (json.RawMessage, error)        { return p.ops(c) }
func (p canvasWriteReads) Bind(c cloudAgentCall, bound bool) (json.RawMessage, error) {
	return p.bind(c, bound)
}
func (p canvasWriteReads) History(c cloudAgentCall) (json.RawMessage, error) { return p.history(c) }
func (p canvasWriteReads) Director(c cloudAgentCall) (runops.DirectorWriteResult, error) {
	return p.director(c)
}

type canvasWriteMutations struct {
	arrange, table, character, asset func(cloudAgentCall) (json.RawMessage, error)
	facade                           func(cloudAgentCall) (json.RawMessage, *commandplan.PlanState, error)
}

func (p canvasWriteMutations) Arrange(c cloudAgentCall) (json.RawMessage, error) { return p.arrange(c) }
func (p canvasWriteMutations) Table(c cloudAgentCall) (json.RawMessage, error)   { return p.table(c) }
func (p canvasWriteMutations) Character(c cloudAgentCall) (json.RawMessage, error) {
	return p.character(c)
}
func (p canvasWriteMutations) ShortplayAsset(c cloudAgentCall) (json.RawMessage, error) {
	return p.asset(c)
}
func (p canvasWriteMutations) Facade(c cloudAgentCall) (json.RawMessage, *commandplan.PlanState, error) {
	return p.facade(c)
}

type canvasWritePlanState = commandplan.PlanState

type canvasWriteBinding struct {
	canvasWriteReads
	canvasWriteMutations
}

func canvasWriteJSON(value any, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func runCloudAgentCanvasWriteTool(tc *cloudAgentToolCheckpoint, port canvasWriteBinding) (outcome cloudAgentToolOutcome, ok bool) {
	run, state, call := tc.run, tc.state, tc.call
	result, handled := runops.DispatchCanvasWrite(port, runops.CanvasWriteScope{RunID: run.ID, CanvasID: state.Request.CanvasID, ContextBound: state.Context != nil}, call)
	if !handled {
		return cloudAgentToolOutcome{}, false
	}
	if result.ToolError == nil {
		for _, event := range result.Events {
			state.event(event.RunID, event.Kind, canvasReadPortObject(event.Payload))
		}
	}
	var value any
	if len(result.Result) > 0 {
		if err := json.Unmarshal(result.Result, &value); err != nil {
			return cloudAgentToolOutcome{toolErr: err}, true
		}
	}
	return cloudAgentToolOutcome{result: value, toolErr: result.ToolError, canvasPlanState: result.Cursor}, true
}
