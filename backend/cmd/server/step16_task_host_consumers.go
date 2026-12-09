package main

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
	taskapp "yingce/backend/internal/task/application"
	shortplayadapter "yingce/backend/internal/taskadapters/shortplay"
)

// Support is built before the task runtime. Resolve its sole owner at admission.
type step16TaskSupportHost struct{ *service.Service }

var _ supportHost = step16TaskSupportHost{}

func (h step16TaskSupportHost) CreateTaskWithCommit(user string, raw json.RawMessage, effect shortplayadapter.TaskCreatedEffect) (*model.Task, error) {
	if h.Service == nil || h.TaskApplication == nil || effect == nil {
		return nil, taskapp.ErrUnavailable
	}
	var intent taskapp.TaskIntent
	if err := decodeStep16TaskWire(raw, &intent); err != nil {
		return nil, err
	}
	applied := false
	authority := taskapp.SubmissionAuthority{AfterTaskCreate: func(_ context.Context, port taskapp.StoreTxPort, task *model.Task) error {
		tx, ok := port.(step16TaskTx)
		if !ok || tx.repo == nil {
			return taskapp.ErrUnavailable
		}
		if err := effect(tx.repo, task); err != nil {
			return err
		}
		applied = true
		return nil
	}}
	task, err := h.TaskApplication.CreateTask(user, intent, authority)
	if err != nil {
		return nil, err
	}
	if !applied || task == nil {
		return nil, taskapp.ErrUnavailable
	}
	return task, nil
}

func step16CreateEcommercePlanningTask(svc *service.Service, user, project string, req service.CreateTaskRequest) (*model.Task, error) {
	if svc == nil || svc.TaskApplication == nil || svc.EcommerceCreativeApplication == nil {
		return nil, taskapp.ErrUnavailable
	}
	raw, err := json.Marshal(req.Input)
	if err != nil {
		return nil, err
	}
	raw, err = svc.EcommerceCreativeApplication.PreparePlanningAdmission(user, project, req.Type, raw)
	if err != nil {
		return nil, err
	}
	intent := taskapp.TaskIntent{ProjectID: project, Type: req.Type, Operation: req.Operation, Prompt: req.Prompt, Provider: req.Provider, Model: req.Model, LogicalModelID: req.LogicalModelID, RouteKind: req.RouteKind, IdempotencyKey: req.IdempotencyKey, ClientOperationID: req.ClientOperationID, Input: raw, TraceID: req.TraceID, RequestID: req.RequestID}
	return svc.TaskApplication.CreateTask(user, intent, taskapp.SubmissionAuthority{})
}
