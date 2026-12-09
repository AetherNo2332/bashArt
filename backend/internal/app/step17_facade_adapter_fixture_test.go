package app

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/canvascommand"
	"yingce/backend/internal/canvascommand/facade"
	"yingce/backend/internal/repository"
)

// Old package-local tests retain their construction syntax while every command
// rule (including delivered-field accounting) executes in the production owner.
// This type is deliberately unavailable to production consumers.
type canvasCommandAdapter struct {
	service          *Service
	services         []*Service
	repo             *repository.Repository
	state            *cloudAgentRuntime
	userID, canvasID string
	session          *runops.CommandSession
	owned            *runops.FacadeState
}

func (a *canvasCommandAdapter) owner() *runops.CommandSession {
	if a.session != nil {
		return a.session
	}
	a.owned = &runops.FacadeState{}
	if a.state != nil {
		raw, _ := json.Marshal(a.state)
		_ = json.Unmarshal(raw, a.owned)
	}
	scope := runops.FacadeScope{UserID: a.userID, CanvasID: a.canvasID}
	if a.state != nil {
		scope.PermissionMode = a.state.Request.PermissionMode
	}
	svc := a.service
	if svc == nil {
		svc = firstService(a.services...)
	}
	ports := runops.FacadePorts{Read: func(call canvascommand.Call) (runops.FacadeRead, error) {
		read := &step17FacadeReadFixture{repo: a.repo, userID: a.userID, canvasID: a.canvasID, service: svc}
		result, err := runops.ReadCanvasCommand(read, a.userID, runops.FromFacadeCall(call))
		if err != nil {
			return runops.FacadeRead{}, err
		}
		raw, err := json.Marshal(result)
		return runops.FacadeRead{Result: raw, Output: read.output, Snapshot: read}, err
	}, RecordRevisions: func(raw json.RawMessage, keys []string) (json.RawMessage, error) {
		var ledger *canvasruntime.CanvasReadLedger
		if err := json.Unmarshal(raw, &ledger); err != nil {
			return nil, err
		}
		canvasruntime.CloudAgentRecordLedgerEntityRevisions(a.repo, a.userID, a.canvasID, ledger, keys...)
		return json.Marshal(ledger)
	}}
	a.session = runops.NewCommandSession(scope, a.owned, ports)
	return a.session
}
func (a *canvasCommandAdapter) container() facade.Container { return a.owner().Container() }
func (a *canvasCommandAdapter) Read(ctx context.Context, call canvascommand.Call) (any, error) {
	return a.owner().Read(ctx, call)
}
func (a *canvasCommandAdapter) Footprint(ctx context.Context, call canvascommand.Call, output string) map[string][]string {
	return a.owner().Footprint(ctx, call, output)
}
func (a *canvasCommandAdapter) RecordFields(ctx context.Context, userID, canvasID string, revision int64, fields map[string][]string) error {
	if err := a.owner().RecordFields(ctx, userID, canvasID, revision, fields); err != nil {
		return err
	}
	return json.Unmarshal(a.owned.CanvasRead, &a.state.CanvasRead)
}
func (a *canvasCommandAdapter) receiptProjection(tx *repository.Repository, userID string) *canvasruntime.NodeFieldProjection {
	return newCanvasNodeFieldProjection(tx, userID, a.service)
}
func canvasCommandRuntimeFor(userID string, state *cloudAgentRuntime) canvascommand.Context {
	if state == nil {
		return canvascommand.Context{UserID: userID}
	}
	raw, _ := json.Marshal(state)
	var owned runops.FacadeState
	_ = json.Unmarshal(raw, &owned)
	return runops.NewCommandSession(runops.FacadeScope{UserID: userID, CanvasID: state.Request.CanvasID, PermissionMode: state.Request.PermissionMode}, &owned, runops.FacadePorts{}).Context()
}

type step17FacadeReadFixture struct {
	repo                     *repository.Repository
	service                  *Service
	userID, canvasID, output string
	fs                       *canvasruntime.CanvasCommandFS
	runtime                  canvasruntime.Context
}

func (r *step17FacadeReadFixture) Snapshot() (runops.CanvasReadSnapshot, error) {
	row, _, doc, err := r.repo.CanvasDocumentMap(r.userID, r.canvasID)
	if err != nil {
		return runops.CanvasReadSnapshot{}, err
	}
	raw, err := json.Marshal(doc)
	return runops.CanvasReadSnapshot{CanvasID: row.ID, OwnerID: row.UserID, Revision: row.Revision, Document: raw}, err
}
func (r *step17FacadeReadFixture) Open(snapshot runops.CanvasReadSnapshot) error {
	var doc map[string]any
	if err := json.Unmarshal(snapshot.Document, &doc); err != nil {
		return err
	}
	var models *cloudAgentNodeModels
	if r.service != nil {
		models = newCloudAgentNodeModels(r.service, r.repo, r.userID)
	}
	var err error
	r.fs, err = canvasruntime.NewCanvasCommandModelFS(snapshot.CanvasID, doc, snapshot.Revision, models)
	return err
}
func (r *step17FacadeReadFixture) Execute(step canvasruntime.CanvasCommandStep) (string, error) {
	return canvasruntime.CanvasCommandExecRead(r.repo, r.userID, &r.runtime, r.fs, step)
}
func (r *step17FacadeReadFixture) Delivered(output string) { r.output = output }
func (r *step17FacadeReadFixture) DeliveredField(path, output string) (string, string, json.RawMessage, int64, bool) {
	if r.fs == nil || r.output != output {
		return "", "", nil, 0, false
	}
	entry, key, err := r.fs.ResolveFieldPath(path)
	if err != nil || key == "" || !canvasruntime.CanvasCommandFieldWasDelivered(entry, key, output) {
		return "", "", nil, 0, false
	}
	raw, err := json.Marshal(entry.Node)
	return entry.ID, key, raw, r.fs.Revision, err == nil
}
