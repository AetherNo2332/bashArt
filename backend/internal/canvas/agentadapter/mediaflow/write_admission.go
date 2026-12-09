package mediaflow

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/runops"
)

// WriteAdmission is the dry task quote and resolved media plan for one call.
// It carries no app runtime or service authority.
type WriteAdmission struct {
	Request     TaskRequest
	Plan        Plan
	ModelName   string
	Preparation TaskPreparation
}

func (r *Runtime) AdmitWrite(run Run, call Call) (WriteAdmission, error) {
	if r == nil {
		return WriteAdmission{}, ErrUnavailable
	}
	request, plan, err := r.Prepare(run, call)
	if err != nil {
		return WriteAdmission{}, err
	}
	plan.Prepared = plan.Args.Prepared
	admission := WriteAdmission{Request: request, Plan: plan}
	if plan.Prepared == nil {
		admission.Preparation, err = r.deps.Admission.Prepare(run.UserID, request)
		if err != nil {
			return WriteAdmission{}, err
		}
		if admission.Preparation.Task == nil {
			return WriteAdmission{}, ErrUnavailable
		}
		if err := resolvedDefaults(&admission.Request, &admission.Plan, admission.Preparation.Task); err != nil {
			return WriteAdmission{}, err
		}
	}
	admission.ModelName, err = r.modelName(admission.Plan.Args)
	return admission, err
}

type WriteDraft struct {
	Plan         Plan
	Preparation  runops.ApprovalPreparation
	SnapshotHash string
	Prepared     *Prepared
}

// PrepareWriteDraft joins the existing approval CAS. The call-list and shared
// checkpoint changes are returned to its canonical-state adapter for patching.
func (r *Runtime) PrepareWriteDraft(tx Transaction, run Run, call Call, admission WriteAdmission) (WriteDraft, error) {
	if r == nil || missing(tx) || missing(tx.Documents()) || admission.Preparation.Task == nil {
		return WriteDraft{}, ErrUnavailable
	}
	if err := validateWriteDraftIdentity(run, call, admission); err != nil {
		return WriteDraft{}, err
	}
	document, err := tx.Documents().ReadDocument(run.UserID, run.CanvasID)
	if err != nil {
		return WriteDraft{}, err
	}
	if err := r.CreateNode(tx, document, admission.Plan, nil); err != nil {
		return WriteDraft{}, err
	}
	document, err = tx.Documents().ReadDocument(run.UserID, run.CanvasID)
	if err != nil {
		return WriteDraft{}, err
	}
	doc, err := object(document.Raw)
	if err != nil {
		return WriteDraft{}, err
	}
	plan := admission.Plan
	plan.Args.SnapshotHash = mediaContentHash(doc)
	arguments, err := cloudAgentMediaCallArguments(plan.Args)
	if err != nil {
		return WriteDraft{}, err
	}
	call.Function.Arguments = string(arguments)
	prepared, err := tx.PrepareApproval(run.UserID, document, plan, admission.Request, admission.Preparation.Task, admission.Preparation.Order)
	if err != nil {
		return WriteDraft{}, err
	}
	if prepared == nil {
		return WriteDraft{}, ErrUnavailable
	}
	raw, err := json.Marshal(prepared)
	if err != nil {
		return WriteDraft{}, err
	}
	public := *prepared
	public.Input, public.ResourceSignatures, public.PinnedRoute, public.Selection = nil, nil, nil, nil
	publicRaw, err := json.Marshal(&public)
	if err != nil {
		return WriteDraft{}, err
	}
	view, err := preview(plan, admission.ModelName)
	if err != nil {
		return WriteDraft{}, err
	}
	var preparation runops.ApprovalPreparation
	if err := json.Unmarshal(view, &preparation.Preview); err != nil {
		return WriteDraft{}, err
	}
	preparation.Call, preparation.ModelName = call, admission.ModelName
	preparation.Prepared, preparation.PublicPrepared = raw, publicRaw
	plan.Prepared = prepared
	return WriteDraft{Plan: plan, Preparation: preparation, SnapshotHash: plan.Args.SnapshotHash, Prepared: prepared}, nil
}

// Validate mutation ownership before a draft can change the canvas or journal.
func validateWriteDraftIdentity(run Run, call Call, admission WriteAdmission) error {
	if run.UserID == "" || run.RunID == "" || run.CanvasID == "" || call.ID == "" || admission.Plan.CallID != call.ID || admission.Plan.Args.DraftRunID != run.RunID {
		return ErrUnavailable
	}
	return nil
}

func (r *Runtime) PrepareBoundWriteDraft(run Run, call Call, admission WriteAdmission) (WriteDraft, error) {
	if r == nil || missing(r.deps.BoundTransaction) {
		return WriteDraft{}, ErrUnavailable
	}
	return r.PrepareWriteDraft(r.deps.BoundTransaction, run, call, admission)
}
