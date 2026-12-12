// Package adapters binds the creation platform's task preparer and committer
// contracts to the shared task application. Every dependency is an explicit
// capability so the platform package never holds the bootstrap Host or a
// second task runtime.
package adapters

import (
	"errors"

	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	taskapp "yingce/backend/internal/task/application"
)

// DramaTaskCommitter is the drama owner's atomic job/task commit used for
// drama-backed creation runs.
type DramaTaskCommitter interface {
	PersistJobTask(*model.DramaJob, *model.Task, *model.BillingOrder, ...*model.PlatformSubmission) (*model.Task, error)
}

// TaskPorts adapts the shared task application to the creation platform's
// preparer and committer contracts. Runtime stays a callback because the
// creation runtime may be composed before the task runtime field is assigned.
type TaskPorts struct {
	Runtime func() *taskapp.Runtime
	Drama   DramaTaskCommitter
}

var (
	_ cpapp.TaskPreparer        = TaskPorts{}
	_ cpapp.GenerationCommitter = TaskPorts{}
)

func (p TaskPorts) owner() (*taskapp.Runtime, error) {
	if p.Runtime == nil {
		return nil, taskapp.ErrUnavailable
	}
	runtime := p.Runtime()
	if runtime == nil {
		return nil, taskapp.ErrUnavailable
	}
	return runtime, nil
}

// PrepareCreationTask prepares the task inside its existing submission
// authority: the workbench kind, canvas control and any agent admission tuple
// are carried unchanged.
func (p TaskPorts) PrepareCreationTask(user string, req cpapp.TaskRequest, admission *cpapp.Admission, canvasID string) (cpapp.PreparedTask, error) {
	runtime, err := p.owner()
	if err != nil {
		return cpapp.PreparedTask{}, err
	}
	authority := taskapp.SubmissionAuthority{WorkbenchKind: req.WorkbenchKind, Control: taskapp.CanvasControl(canvasID)}
	if admission != nil {
		authority.Admission = &taskapp.Admission{ID: admission.ID, MaxCharge: admission.MaxCharge, AgentRunID: admission.AgentRunID, GenerationID: admission.GenerationID, ApprovalID: admission.ApprovalID, Status: admission.Status, Stage: admission.Stage}
	}
	prepared, err := runtime.PrepareTask(user, taskapp.TaskIntent{ProjectID: req.ProjectID, Type: req.Type, Operation: req.Operation, Prompt: req.Prompt, Provider: req.Provider, Model: req.Model, LogicalModelID: req.LogicalModelID, RouteKind: req.RouteKind, IdempotencyKey: req.IdempotencyKey, ClientOperationID: req.ClientOperationID, Input: req.Input, TraceID: req.TraceID, RequestID: req.RequestID}, authority)
	if err != nil {
		return cpapp.PreparedTask{}, err
	}
	return preparedTask(prepared)
}

// CommitCreationPlatformTask commits through the same task authority unless the
// run carries a drama job, which keeps its domain transaction and persistence.
func (p TaskPorts) CommitCreationPlatformTask(t *model.Task, order *model.BillingOrder, submission *model.PlatformSubmission, drama *model.DramaJob) error {
	runtime, err := p.owner()
	if err != nil {
		return err
	}
	if drama != nil {
		if p.Drama == nil {
			return cpapp.ErrApplicationUnavailable
		}
		_, err := p.Drama.PersistJobTask(drama, t, order, submission)
		return err
	}
	return runtime.CommitTask(t, order, submission, taskapp.SubmissionAuthority{})
}

// SubmitResolved maps the task owner's idempotent resolved submission onto the
// creation platform run. Prepare and commit callbacks remain caller-private and
// are never serialized.
func SubmitResolved(generation *cpapp.GenerationRuntime, req taskapp.ResolvedSubmission) (*model.Task, error) {
	if generation == nil || req.Prepare == nil || req.Commit == nil {
		return nil, cpapp.ErrApplicationUnavailable
	}
	intent := req.Intent
	task, _, err := generation.SubmitResolved(cpapp.ResolvedSubmission{
		UserID: req.UserID, Key: req.Key, Fingerprint: req.Fingerprint,
		Request:  cpapp.TaskRequest{ProjectID: intent.ProjectID, Type: intent.Type, Operation: intent.Operation, Prompt: intent.Prompt, Provider: intent.Provider, Model: intent.Model, LogicalModelID: intent.LogicalModelID, RouteKind: intent.RouteKind, IdempotencyKey: intent.IdempotencyKey, ClientOperationID: intent.ClientOperationID, Input: intent.Input, TraceID: intent.TraceID, RequestID: intent.RequestID},
		Business: cp.BusinessRef{Application: "tasks", ProjectID: intent.ProjectID, ObjectType: "task", ObjectID: req.ObjectID, OperationID: req.Key},
		Prepare: func() (cpapp.PreparedTask, error) {
			prepared, err := req.Prepare()
			if err != nil {
				return cpapp.PreparedTask{}, err
			}
			return preparedTask(prepared)
		},
		Commit: func(t *model.Task, order *model.BillingOrder, submission *model.PlatformSubmission, drama *model.DramaJob) error {
			if drama != nil {
				return errors.New("resolved task request cannot combine private hooks with a drama job")
			}
			return req.Commit(t, order, submission)
		},
	})
	return task, err
}

func preparedTask(p taskapp.PreparedTask) (cpapp.PreparedTask, error) {
	value := p.Preparation
	out := cpapp.PreparedTask{Task: p.Task, Order: value.Order, PinnedRoute: value.PinnedRoute, ChannelID: value.ChannelID, ChannelModelID: value.ChannelModelID, ChannelUpdatedAt: value.ChannelUpdatedAt, ModelUpdatedAt: value.ModelUpdatedAt}
	var err error
	if len(value.Routed) > 0 {
		out.Routed, err = logicalmodel.DecodeRoutedState(value.Routed)
		if err != nil {
			return cpapp.PreparedTask{}, err
		}
	}
	if len(value.ChannelModel) > 0 {
		var wire logicalmodel.StateChannelWire
		if err := logicalmodel.DecodeStateJSON(value.ChannelModel, &wire); err != nil {
			return cpapp.PreparedTask{}, err
		}
		channelModel := logicalmodel.ChannelModelFromState(wire)
		out.ChannelModel = &channelModel
	}
	return out, nil
}
