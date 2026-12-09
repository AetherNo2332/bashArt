package app

import (
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
	"yingce/backend/internal/workbench"
)

var workbenchPlatformRequest = cpapp.WorkbenchPlatformRequest

// Legacy tests use the injected owner; no workbench admission or submission
// policy is implemented in these test-only compatibility methods.
func (s *Service) CreateWorkbenchTask(userID string, req workbench.TaskInput, traceID, requestID string) (*model.Task, error) {
	if s == nil || s.CreationGeneration == nil {
		return nil, cpapp.ErrApplicationUnavailable
	}
	return s.CreationGeneration.CreateWorkbenchTask(userID, req, traceID, requestID)
}

func (s *Service) WorkbenchTasks(userID, kind string, activeOnly bool, limit int) ([]taskmod.Summary, error) {
	if s == nil || s.CreationGeneration == nil {
		return nil, cpapp.ErrApplicationUnavailable
	}
	return s.CreationGeneration.WorkbenchTasks(userID, kind, activeOnly, limit)
}

// Keep the legacy fixture shape, including the private admission marker, while
// exercising the owner's actual workbench parameter and route policies.
func workbenchTaskRequest(s *Service, userID, projectID string, req workbench.TaskInput, resolved *workbench.TaskResolution, traceID, requestID string) (CreateTaskRequest, error) {
	if s == nil || s.CreationGeneration == nil {
		return CreateTaskRequest{}, cpapp.ErrApplicationUnavailable
	}
	value, err := s.CreationGeneration.WorkbenchTaskRequest(userID, projectID, req, resolved, traceID, requestID)
	if err != nil {
		return CreateTaskRequest{}, err
	}
	var input map[string]any
	if err := logicalmodel.DecodeStateJSON(value.Input, &input); err != nil {
		return CreateTaskRequest{}, err
	}
	return CreateTaskRequest{
		ProjectID: value.ProjectID, Type: value.Type, Operation: value.Operation,
		Prompt: value.Prompt, Provider: value.Provider, Model: value.Model,
		LogicalModelID: value.LogicalModelID, RouteKind: value.RouteKind,
		IdempotencyKey: value.IdempotencyKey, ClientOperationID: value.ClientOperationID,
		Input: input, TraceID: value.TraceID, RequestID: value.RequestID,
		workbenchKind: value.WorkbenchKind,
	}, nil
}
