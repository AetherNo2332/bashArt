package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/canvascommand"
)

type step17CanvasFacadeRead struct {
	host    *step17CanvasFacade
	fs      *canvasruntime.CanvasCommandFS
	runtime canvasruntime.Context
	output  string
}

func (h *step17CanvasFacade) read(call canvascommand.Call) (runops.FacadeRead, error) {
	read := &step17CanvasFacadeRead{host: h}
	result, err := runops.ReadCanvasCommand(read, h.scope.UserID, runops.FromFacadeCall(call))
	if err != nil {
		return runops.FacadeRead{}, err
	}
	raw, err := json.Marshal(result)
	return runops.FacadeRead{Result: raw, Output: read.output, Snapshot: read}, err
}
func (r *step17CanvasFacadeRead) Snapshot() (runops.CanvasReadSnapshot, error) {
	row, _, doc, err := r.host.repo.CanvasDocumentMap(r.host.scope.UserID, r.host.scope.CanvasID)
	if err != nil {
		return runops.CanvasReadSnapshot{}, err
	}
	raw, err := json.Marshal(doc)
	return runops.CanvasReadSnapshot{CanvasID: row.ID, OwnerID: row.UserID, Revision: row.Revision, Document: raw}, err
}
func (r *step17CanvasFacadeRead) Open(snapshot runops.CanvasReadSnapshot) error {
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
func (r *step17CanvasFacadeRead) Execute(step canvasruntime.CanvasCommandStep) (string, error) {
	return canvasruntime.CanvasCommandExecRead(r.host.repo, r.host.scope.UserID, &r.runtime, r.fs, step)
}
func (r *step17CanvasFacadeRead) Delivered(text string) { r.output = text }
func (r *step17CanvasFacadeRead) DeliveredField(path, output string) (string, string, json.RawMessage, int64, bool) {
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
