package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/model"
	taskapp "yingce/backend/internal/task/application"
)

// Match cmd's consumer adapter: domain admission first, then the real task owner.
func step16CreateEcommercePlanningTaskForTest(svc *Host, user, project string, req CreateTaskRequest) (*model.Task, error) {
	if svc == nil || svc.TaskApplication == nil || svc.EcommerceCreativeApplication == nil {
		return nil, taskapp.ErrUnavailable
	}
	intent, err := step16TaskIntentForTest(req)
	if err != nil {
		return nil, err
	}
	intent.Input, err = svc.EcommerceCreativeApplication.PreparePlanningAdmission(user, project, req.Type, intent.Input)
	if err != nil {
		return nil, err
	}
	intent.ProjectID = project
	return svc.TaskApplication.CreateTask(user, intent, taskapp.SubmissionAuthority{})
}

func step16TaskIntentForTest(req CreateTaskRequest) (taskapp.TaskIntent, error) {
	raw, err := json.Marshal(req.Input)
	if err != nil {
		return taskapp.TaskIntent{}, err
	}
	return taskapp.TaskIntent{ProjectID: req.ProjectID, Type: req.Type, Operation: req.Operation, Prompt: req.Prompt, Provider: req.Provider, Model: req.Model, LogicalModelID: req.LogicalModelID, RouteKind: req.RouteKind, IdempotencyKey: req.IdempotencyKey, ClientOperationID: req.ClientOperationID, Input: raw, TraceID: req.TraceID, RequestID: req.RequestID}, nil
}
