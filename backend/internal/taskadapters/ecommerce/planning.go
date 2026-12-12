package ecommerce

import (
	"encoding/json"

	"yingce/backend/internal/model"
	taskapp "yingce/backend/internal/task/application"
)

// PlanningAdmission is the ecommerce creative owner's admission gate. It
// validates feature, ownership and stage before the task authority is called.
type PlanningAdmission interface {
	PreparePlanningAdmission(userID, projectID, taskType string, input json.RawMessage) (json.RawMessage, error)
}

// PlanningTaskCreator is the shared task authority used by the planning entry.
type PlanningTaskCreator interface {
	CreateTask(string, taskapp.TaskIntent, taskapp.SubmissionAuthority) (*model.Task, error)
}

// CreatePlanningTask applies the ecommerce admission gate, then submits the
// same typed request through the existing task authority. It adds no new
// admission path and keeps the client intent as the only wire input.
func CreatePlanningTask(admission PlanningAdmission, creator PlanningTaskCreator, userID, projectID string, req taskapp.WireRequest) (*model.Task, error) {
	if admission == nil || creator == nil {
		return nil, taskapp.ErrUnavailable
	}
	raw, err := json.Marshal(req.Input)
	if err != nil {
		return nil, err
	}
	raw, err = admission.PreparePlanningAdmission(userID, projectID, req.Type, raw)
	if err != nil {
		return nil, err
	}
	intent := taskapp.TaskIntent{ProjectID: projectID, Type: req.Type, Operation: req.Operation, Prompt: req.Prompt, Provider: req.Provider, Model: req.Model, LogicalModelID: req.LogicalModelID, RouteKind: req.RouteKind, IdempotencyKey: req.IdempotencyKey, ClientOperationID: req.ClientOperationID, Input: raw, TraceID: req.TraceID, RequestID: req.RequestID}
	return creator.CreateTask(userID, intent, taskapp.SubmissionAuthority{})
}
