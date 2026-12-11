package bootstrap

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository/taskstore"
	taskapp "yingce/backend/internal/task/application"
	shortplayadapter "yingce/backend/internal/taskadapters/shortplay"
)

// Support is built before the task runtime. Resolve its sole owner at admission.
type taskSupportHost struct{ *Host }

var _ supportHost = taskSupportHost{}

func (h taskSupportHost) CreateTaskWithCommit(user string, raw json.RawMessage, effect shortplayadapter.TaskCreatedEffect) (*model.Task, error) {
	if h.Host == nil || h.TaskApplication == nil || effect == nil {
		return nil, taskapp.ErrUnavailable
	}
	var intent taskapp.TaskIntent
	if err := decodeTaskWire(raw, &intent); err != nil {
		return nil, err
	}
	applied := false
	authority := taskapp.SubmissionAuthority{AfterTaskCreate: func(_ context.Context, port taskapp.StoreTxPort, task *model.Task) error {
		repo, ok := taskstore.RepoFromTxPort(port)
		if !ok {
			return taskapp.ErrUnavailable
		}
		if err := effect(repo, task); err != nil {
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

func createEcommercePlanningTask(svc *Host, user, project string, req taskapp.WireRequest) (*model.Task, error) {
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
