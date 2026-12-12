package mediaflow

import (
	"context"
	"encoding/json"
	"strings"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvascommand"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// FacadeHooks bind the facade to the caller's exact transaction. Documents and
// media are resolved per store; node hosts stay the signed-selection authority.
type FacadeHooks struct {
	Documents func(*repository.Repository) (canvasapp.AgentDocumentPort, error)
	NodeHosts func(*repository.Repository, string) (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error)
	Media     func(*repository.Repository) (*Runtime, error)
}

type facadeHost struct {
	repo      *repository.Repository
	scope     runops.FacadeScope
	state     *runops.FacadeState
	documents canvasapp.AgentDocumentPort
	hooks     FacadeHooks
}

// NewFacadeFactory composes command ports for one checkpoint transaction. Every
// callback closes over the transaction passed by the command service.
func NewFacadeFactory(hooks FacadeHooks) func(*repository.Repository, runops.FacadeScope, *runops.FacadeState) (runops.FacadePorts, error) {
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
		h := &facadeHost{repo: tx, scope: scope, state: state, documents: documents, hooks: hooks}
		media, err := hooks.Media(tx)
		if err != nil {
			return runops.FacadePorts{}, err
		}
		generate := &FacadeGeneration{Runtime: media, Scope: scope, State: state, ResolveBatch: h.batch, SimulatedNode: h.simulatedNode, RecordMutation: h.mediaMutation}
		return runops.FacadePorts{Revision: h.revision, Read: h.read, Validate: h.validate, Write: h.write, Preview: h.preview, RecordRevisions: h.revisions, ResolveCreated: h.resolve, Generate: generate}, nil
	}
}

func (h *facadeHost) runtimeContext() canvasruntime.Context {
	return canvasruntime.Context{UserID: h.scope.UserID, CanvasID: h.scope.CanvasID, RunID: h.scope.RunID, CallID: h.scope.Call.ID, HasCall: h.scope.Call.ID != "", PermissionMode: h.scope.PermissionMode, State: h.state}
}

func (h *facadeHost) models(tx *repository.Repository, userID string) (*canvasruntime.NodeModels, error) {
	identity, projection, err := h.hooks.NodeHosts(tx, userID)
	if err != nil {
		return nil, err
	}
	if identity == nil || projection == nil {
		return nil, runops.ErrUnavailable
	}
	return canvasruntime.NewNodeModels(identity, projection), nil
}

func (h *facadeHost) projection(tx *repository.Repository, userID string) *canvasruntime.NodeFieldProjection {
	_, projection, err := h.hooks.NodeHosts(tx, userID)
	if err != nil {
		projection = &runops.NodeProjectionHost{Cause: err}
	}
	if projection == nil {
		projection = &runops.NodeProjectionHost{}
	}
	return canvasruntime.NewNodeFieldProjection(nil, projection)
}

func (h *facadeHost) revision(userID, canvasID string) (int64, error) {
	row, err := h.repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return 0, err
	}
	return row.Revision, nil
}

func (h *facadeHost) revisions(raw json.RawMessage, keys []string) (json.RawMessage, error) {
	var ledger *canvasruntime.CanvasReadLedger
	if err := json.Unmarshal(raw, &ledger); err != nil {
		return nil, err
	}
	canvasruntime.CloudAgentRecordLedgerEntityRevisions(h.repo, h.scope.UserID, h.scope.CanvasID, ledger, keys...)
	return json.Marshal(ledger)
}

func (h *facadeHost) validate(call canvascommand.Call, raw json.RawMessage) error {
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

func (h *facadeHost) write(call canvascommand.Call) (json.RawMessage, error) {
	models, err := h.models(h.repo, h.scope.UserID)
	if err != nil {
		return nil, err
	}
	recorder := canvasruntime.CloudAgentCanvasEventRecorder(h.scope.RunID, h.runtimeContext(), canvasruntime.MutationRecorderForRun(h.scope.RunID))
	result, err := canvasruntime.ApplyCloudAgentCanvasCommandWithContext(h.repo, h.scope.UserID, h.scope.CanvasID, runops.FromFacadeCall(call), facadeDocumentWriter{h.hooks.Documents}, &canvasruntime.WriteContext{Models: models, NewFieldProjection: h.projection}, recorder)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func (h *facadeHost) preview(call canvascommand.Call, raw json.RawMessage) (canvascommand.Preview, error) {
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

func (h *facadeHost) resolve(command string) (string, error) {
	return canvasruntime.ResolveCreatedNode(h.repo, h.scope.UserID, h.scope.CanvasID, command)
}

func (h *facadeHost) batch(call canvasruntime.Call) (canvasruntime.RunBatchArgs, json.RawMessage, error) {
	args, doc, err := canvasruntime.CloudAgentCanvasRunBatchArgs(h.repo, h.scope.UserID, h.scope.CanvasID, call)
	if err != nil {
		return args, nil, err
	}
	raw, err := json.Marshal(doc)
	return args, raw, err
}

func (h *facadeHost) simulatedNode(call canvasruntime.Call) (string, error) {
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

func (h *facadeHost) mediaMutation(input Mutation) error {
	after, err := h.documents.ReadDocument(context.Background(), input.Before.UserID, input.Before.CanvasID)
	if err != nil {
		return err
	}
	mutation := canvasruntime.Mutation{RunID: input.RunID, UserID: input.Before.UserID, CanvasID: input.Before.CanvasID, StepID: input.CallID, Operation: input.Operation, BeforeRevision: input.Before.Revision, AfterRevision: after.Revision, BeforeJSON: string(input.Before.Raw), HasSubmittedTask: input.TaskID != ""}
	return canvasruntime.CloudAgentCanvasEventRecorder(h.scope.RunID, h.runtimeContext(), canvasruntime.MutationRecorderForRun(h.scope.RunID))(h.repo, mutation)
}

func (h *facadeHost) read(call canvascommand.Call) (runops.FacadeRead, error) {
	read := &facadeRead{host: h}
	result, err := runops.ReadCanvasCommand(read, h.scope.UserID, runops.FromFacadeCall(call))
	if err != nil {
		return runops.FacadeRead{}, err
	}
	raw, err := json.Marshal(result)
	return runops.FacadeRead{Result: raw, Output: read.output, Snapshot: read}, err
}

type facadeDocumentWriter struct {
	documents func(*repository.Repository) (canvasapp.AgentDocumentPort, error)
}

func (w facadeDocumentWriter) SaveDocument(tx *repository.Repository, row *model.CanvasProject, raw json.RawMessage) error {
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
	return runops.SaveCanvasDocument(port, row, nil, raw, true)
}

type facadeRead struct {
	host    *facadeHost
	fs      *canvasruntime.CanvasCommandFS
	runtime canvasruntime.Context
	output  string
}

func (r *facadeRead) Snapshot() (runops.CanvasReadSnapshot, error) {
	row, _, doc, err := r.host.repo.CanvasDocumentMap(r.host.scope.UserID, r.host.scope.CanvasID)
	if err != nil {
		return runops.CanvasReadSnapshot{}, err
	}
	raw, err := json.Marshal(doc)
	return runops.CanvasReadSnapshot{CanvasID: row.ID, OwnerID: row.UserID, Revision: row.Revision, Document: raw}, err
}

func (r *facadeRead) Open(snapshot runops.CanvasReadSnapshot) error {
	var doc map[string]any
	if err := json.Unmarshal(snapshot.Document, &doc); err != nil {
		return err
	}
	models, err := r.host.models(r.host.repo, r.host.scope.UserID)
	if err != nil {
		return err
	}
	r.fs, err = canvasruntime.NewCanvasCommandModelFS(snapshot.CanvasID, doc, snapshot.Revision, models)
	r.runtime = r.host.runtimeContext()
	return err
}

func (r *facadeRead) Execute(step canvasruntime.CanvasCommandStep) (string, error) {
	return canvasruntime.CanvasCommandExecRead(r.host.repo, r.host.scope.UserID, &r.runtime, r.fs, step)
}

func (r *facadeRead) Delivered(text string) { r.output = text }

func (r *facadeRead) DeliveredField(path, output string) (string, string, json.RawMessage, int64, bool) {
	if r == nil || r.fs == nil || r.output != output {
		return "", "", nil, 0, false
	}
	entry, key, err := r.fs.ResolveFieldPath(path)
	if err != nil || key == "" || !canvasruntime.CanvasCommandFieldWasDelivered(entry, key, output) {
		return "", "", nil, 0, false
	}
	raw, err := json.Marshal(entry.Node)
	if err != nil {
		return "", "", nil, 0, false
	}
	return entry.ID, key, raw, r.fs.Revision, true
}

var _ canvasruntime.DocumentWriter = facadeDocumentWriter{}
