package main

import (
	"errors"
	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
	taskapp "yingce/backend/internal/task/application"
)

// Both ports reference the single injected task runtime, including when the
// creation runtime is composed before the task runtime field is assigned.
type step16CreationTasks struct {
	svc     *service.Service
	Runtime func() *taskapp.Runtime
}

func (a step16CreationTasks) owner() (*taskapp.Runtime, error) {
	if a.Runtime == nil {
		return nil, taskapp.ErrUnavailable
	}
	r := a.Runtime()
	if r == nil {
		return nil, taskapp.ErrUnavailable
	}
	return r, nil
}
func (a step16CreationTasks) PrepareCreationTask(user string, req cpapp.TaskRequest, admission *cpapp.Admission, canvasID string) (cpapp.PreparedTask, error) {
	r, err := a.owner()
	if err != nil {
		return cpapp.PreparedTask{}, err
	}
	authority := taskapp.SubmissionAuthority{WorkbenchKind: req.WorkbenchKind, Control: taskapp.CanvasControl(canvasID)}
	if admission != nil {
		authority.Admission = &taskapp.Admission{ID: admission.ID, MaxCharge: admission.MaxCharge, AgentRunID: admission.AgentRunID, GenerationID: admission.GenerationID, ApprovalID: admission.ApprovalID, Status: admission.Status, Stage: admission.Stage}
	}
	prepared, err := r.PrepareTask(user, taskapp.TaskIntent{ProjectID: req.ProjectID, Type: req.Type, Operation: req.Operation, Prompt: req.Prompt, Provider: req.Provider, Model: req.Model, LogicalModelID: req.LogicalModelID, RouteKind: req.RouteKind, IdempotencyKey: req.IdempotencyKey, ClientOperationID: req.ClientOperationID, Input: req.Input, TraceID: req.TraceID, RequestID: req.RequestID}, authority)
	if err != nil {
		return cpapp.PreparedTask{}, err
	}
	return step16PreparedCreation(prepared)
}
func step16PreparedCreation(p taskapp.PreparedTask) (cpapp.PreparedTask, error) {
	v := p.Preparation
	out := cpapp.PreparedTask{Task: p.Task, Order: v.Order, PinnedRoute: v.PinnedRoute, ChannelID: v.ChannelID, ChannelModelID: v.ChannelModelID, ChannelUpdatedAt: v.ChannelUpdatedAt, ModelUpdatedAt: v.ModelUpdatedAt}
	var err error
	if len(v.Routed) > 0 {
		out.Routed, err = logicalmodel.DecodeRoutedState(v.Routed)
		if err != nil {
			return cpapp.PreparedTask{}, err
		}
	}
	if len(v.ChannelModel) > 0 {
		var wire logicalmodel.StateChannelWire
		if err := logicalmodel.DecodeStateJSON(v.ChannelModel, &wire); err != nil {
			return cpapp.PreparedTask{}, err
		}
		m := logicalmodel.ChannelModelFromState(wire)
		out.ChannelModel = &m
	}
	return out, nil
}
func (a step16CreationTasks) CommitCreationPlatformTask(t *model.Task, o *model.BillingOrder, s *model.PlatformSubmission, drama *model.DramaJob) error {
	r, err := a.owner()
	if err != nil {
		return err
	}
	if drama != nil {
		if a.svc == nil || a.svc.DramaApplication == nil {
			return cpapp.ErrApplicationUnavailable
		}
		_, err := a.svc.DramaApplication.PersistJobTask(drama, t, o, s)
		return err
	}
	return r.CommitTask(t, o, s, taskapp.SubmissionAuthority{})
}
func step16ResolvedSubmission(svc *service.Service, req taskapp.ResolvedSubmission) (*model.Task, error) {
	if svc == nil || svc.CreationGeneration == nil || req.Prepare == nil || req.Commit == nil {
		return nil, cpapp.ErrApplicationUnavailable
	}
	v := req.Intent
	t, _, err := svc.CreationGeneration.SubmitResolved(cpapp.ResolvedSubmission{UserID: req.UserID, Key: req.Key, Fingerprint: req.Fingerprint,
		Request:  cpapp.TaskRequest{ProjectID: v.ProjectID, Type: v.Type, Operation: v.Operation, Prompt: v.Prompt, Provider: v.Provider, Model: v.Model, LogicalModelID: v.LogicalModelID, RouteKind: v.RouteKind, IdempotencyKey: v.IdempotencyKey, ClientOperationID: v.ClientOperationID, Input: v.Input, TraceID: v.TraceID, RequestID: v.RequestID},
		Business: cp.BusinessRef{Application: "tasks", ProjectID: v.ProjectID, ObjectType: "task", ObjectID: req.ObjectID, OperationID: req.Key},
		Prepare: func() (cpapp.PreparedTask, error) {
			p, err := req.Prepare()
			if err != nil {
				return cpapp.PreparedTask{}, err
			}
			return step16PreparedCreation(p)
		},
		Commit: func(t *model.Task, o *model.BillingOrder, s *model.PlatformSubmission, d *model.DramaJob) error {
			if d != nil {
				return errors.New("resolved task request cannot combine private hooks with a drama job")
			}
			return req.Commit(t, o, s)
		},
	})
	return t, err
}
