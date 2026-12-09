package mediaflow

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

// Node operations join the caller's existing canvas/task transaction. They
// never open an independent transaction or commit a whole runtime snapshot.
func (r *Runtime) CreateNode(tx Transaction, document Document, plan Plan, task *model.Task) error {
	if r == nil || missing(tx) || missing(tx.Documents()) || missing(tx.References()) {
		return ErrUnavailable
	}
	return r.createMediaNode(tx, document, plan, task)
}
func (r *Runtime) CompleteNode(tx Transaction, userID, canvasID, targetID string, task *model.Task) (string, error) {
	if r == nil || missing(tx) || missing(tx.Documents()) {
		return "", ErrUnavailable
	}
	return r.completeMediaNode(tx, userID, canvasID, targetID, task)
}
func (r *Runtime) CreateBoundNode(userID, canvasID string, plan Plan, task *model.Task) error {
	if r == nil || missing(r.deps.BoundTransaction) {
		return ErrUnavailable
	}
	document, err := r.deps.BoundTransaction.Documents().ReadDocument(userID, canvasID)
	if err != nil {
		return err
	}
	return r.CreateNode(r.deps.BoundTransaction, document, plan, task)
}
func (r *Runtime) CompleteBoundNode(userID, canvasID, targetID string, task *model.Task) (string, error) {
	if r == nil || missing(r.deps.BoundTransaction) {
		return "", ErrUnavailable
	}
	return r.CompleteNode(r.deps.BoundTransaction, userID, canvasID, targetID, task)
}
func (r *Runtime) AdmitDocument(userID, canvasID string, args Args, transient json.RawMessage) (Document, json.RawMessage, error) {
	if r == nil || missing(r.deps.Documents) || missing(r.deps.References) {
		return Document{}, nil, ErrUnavailable
	}
	document, err := r.deps.Documents.ReadDocument(userID, canvasID)
	if err != nil {
		return Document{}, nil, err
	}
	doc, err := object(document.Raw)
	if err != nil {
		return Document{}, nil, err
	}
	refs, err := r.admitDocument(r.deps.Documents, document, doc, args, transient)
	if err != nil {
		return Document{}, nil, err
	}
	raw, err := json.Marshal(refs)
	return document, raw, err
}

func ValidateArgs(args Args, checkpoint json.RawMessage) error {
	state, err := decodeState(checkpoint)
	if err != nil {
		return err
	}
	return validateCloudAgentMediaArgs(args, state)
}
func ValidateReferences(mode string, raw json.RawMessage) error {
	refs, err := object(raw)
	if err != nil {
		return err
	}
	return validateCloudAgentMediaReferences(mode, refs)
}
func (r *Runtime) PrepareResolved(run Run, call Call, args Args) (TaskRequest, Plan, error) {
	if r == nil {
		return TaskRequest{}, Plan{}, ErrUnavailable
	}
	state, err := decodeState(run.Checkpoint)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	return r.prepareResolved(run, state, call, args)
}

func (r *Runtime) EditBoundApproval(run Run, settings CloudAgentMediaSettings) (Commit, error) {
	if r == nil || missing(r.deps.BoundTransaction) {
		return Commit{}, ErrUnavailable
	}
	return r.EditApproval(r.deps.BoundTransaction, run, settings)
}
func (r *Runtime) ModelDefaults(userID string, args Args) (json.RawMessage, error) {
	if r == nil {
		return nil, ErrUnavailable
	}
	defaults, err := r.cloudAgentMediaModelDefaults(userID, args)
	if err != nil {
		return nil, err
	}
	return json.Marshal(defaults)
}
func ApplyCatalogDefaults(args Args, raw json.RawMessage) (Args, error) {
	defaults, err := object(raw)
	if err != nil {
		return args, err
	}
	err = applyCloudAgentMediaCatalogDefaults(&args, defaults)
	return args, err
}
func ApplyResolvedDefaults(request TaskRequest, plan Plan, task *model.Task) (TaskRequest, Plan, error) {
	err := resolvedDefaults(&request, &plan, task)
	return request, plan, err
}

func ValidateResolvedOptions(before, after json.RawMessage) error {
	requested, err := object(before)
	if err != nil {
		return err
	}
	resolved, err := object(after)
	if err != nil {
		return err
	}
	return validateCloudAgentResolvedMediaOptions(requested, resolved)
}

func (r *Runtime) PrepareInternal(run Run, call Call, args Args) (TaskRequest, Plan, error) {
	if r == nil {
		return TaskRequest{}, Plan{}, ErrUnavailable
	}
	state, err := decodeState(run.Checkpoint)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	return r.prepareInternal(run, state, call, args)
}
func StripInternalSelection(raw json.RawMessage) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, ErrUnavailable
	}
	for _, key := range []string{"logicalModelId", "channelId", "channelModelKey", "channelModelId", "snapshotHash"} {
		delete(fields, key)
	}
	if string(fields["selectionId"]) == `""` {
		delete(fields, "selectionId")
	}
	for _, key := range []string{"referenceNodeIds", "referenceTransientIds"} {
		if string(fields[key]) == "null" {
			delete(fields, key)
		}
	}
	return json.Marshal(fields)
}

func (r *Runtime) ProjectBoundDocument(userID, canvasID string, document, references json.RawMessage, plan Plan, task *model.Task) (json.RawMessage, error) {
	if r == nil || missing(r.deps.BoundTransaction) {
		return nil, ErrUnavailable
	}
	if plan.Args.Intent == "new_version" {
		return document, nil
	}
	doc, err := object(document)
	if err != nil {
		return nil, err
	}
	refs, err := object(references)
	if err != nil {
		return nil, err
	}
	if err := r.projectMediaNode(r.deps.BoundTransaction, Document{UserID: userID, CanvasID: canvasID, Raw: document}, doc, refs, plan, task); err != nil {
		return nil, err
	}
	return json.Marshal(doc)
}
