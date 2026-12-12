package pi

import (
	"encoding/json"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/kernel"
)

// NativeTaskPlan is the summary sub-call the owner plans and the host enqueues.
// Input is the provider text envelope; the host adds its task type and bindings.
type NativeTaskPlan struct {
	Operation      string
	ProjectID      string
	Prompt         string
	Model          string
	LogicalModelID string
	Input          json.RawMessage
}

type NativeModelOperationFacts struct {
	RunID          string
	OperationID    string
	Boundary       *CompactionBoundary
	Native         *NativeCompaction
	Input          NativeModelRequest
	Selection      NativeModelSelection
	ProjectID      string
	Model          string
	LogicalModelID string
}

// NativeModelOperationPorts are function fields only: LoadSession revalidates
// the native boundary against the persisted Pi session, Read projects a task,
// and Enqueue persists the planned sub-call and returns its task identity.
type NativeModelOperationPorts struct {
	LoadSession func() (CompactionSession, error)
	Read        func(string) (NativeTask, error)
	Enqueue     func(NativeTaskPlan) (NativeCall, error)
}

type NativeModelOwner struct {
	Facts NativeModelOperationFacts
	Ports NativeModelOperationPorts
}

// Run checks the native operation identity and session, plans the tool-free
// summary envelope, enqueues it, and projects the task result for the worker.
// A retried call with a different fingerprint is rejected by ExecuteNativeModel.
func (o NativeModelOwner) Run() (*NativeModelView, error) {
	if o.Ports.LoadSession == nil || o.Ports.Read == nil || o.Ports.Enqueue == nil {
		return nil, ErrOwnerUnavailable
	}
	if err := validateNativeOperation(o.Facts.OperationID, o.Facts.RunID, o.Facts.Boundary, o.Facts.Native, o.Ports.LoadSession); err != nil {
		return nil, err
	}
	return ExecuteNativeModel(o.Facts.Native, o.Facts.Input, NativeModelPorts{
		Read: o.Ports.Read,
		Enqueue: func(request NativeModelRequest, fingerprint string) (NativeCall, error) {
			raw, err := PlanNativeCall(o.Facts.Native, request, fingerprint, o.Facts.Selection, o.Ports.Read)
			if err != nil {
				return NativeCall{}, err
			}
			return o.Ports.Enqueue(NativeTaskPlan{Operation: agentcontext.CompactionOperation, ProjectID: o.Facts.ProjectID,
				Prompt: request.Prompt, Model: o.Facts.Model, LogicalModelID: o.Facts.LogicalModelID, Input: raw})
		},
	})
}

// validateNativeOperation keeps the identity and session checks shared by the
// model and finish owners: a terminal or missing operation is rejected before
// any task enqueue or checkpoint write.
func validateNativeOperation(operationID, runID string, boundary *CompactionBoundary, native *NativeCompaction, load func() (CompactionSession, error)) error {
	if operationID == "" || native == nil || boundary == nil || boundary.OperationID != operationID {
		return kernel.NotFound("Pi 原生压缩操作不存在")
	}
	session, err := load()
	if err != nil {
		return err
	}
	return ValidateNativeSession(session, *boundary, runID)
}
