package adapters

import (
	"context"
	"encoding/json"
	"errors"

	"gorm.io/gorm"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	tasks "yingce/backend/internal/task/canvasbinding"
)

// RuntimeOptions is the full canvas task/storyboard binding surface the
// composition root supplies once per canvas runtime.
type RuntimeOptions struct {
	Repo                   *repository.Repository
	Commands               *commands.Service
	Coordinator            *platform.Coordinator
	Preparer               canvasapp.TaskPreparer
	Principal              canvasapp.TaskPrincipal
	Settings               canvasapp.SettingsKey
	Policy                 canvasapp.PolicyReader
	PrepareStoryboardInput PrepareStoryboardInput
	Output                 *canvasapp.OutputProcessor
	Enabled                func() bool
	Wake                   func()
	CommandService         func(*repository.Repository) (*commands.Service, error)
}

// Runtime is the assembled canvas task and storyboard application surface.
type Runtime struct {
	TaskSubmitter tasks.TaskSubmitter
	TaskOptions   tasks.ServiceOptions
	Storyboard    canvasapp.StoryboardOptions
}

func NewRuntime(options RuntimeOptions) (*Runtime, error) {
	if options.Repo == nil || options.Commands == nil || options.CommandService == nil {
		return nil, canvasapp.ErrUnavailable
	}
	submitter, err := NewTaskSubmitter(TaskPorts{
		Repo:      options.Repo,
		Preparer:  options.Preparer,
		Principal: options.Principal,
		Settings:  options.Settings,
		Policy:    options.Policy,
		Enabled:   options.Enabled,
		Wake:      options.Wake,
	})
	if err != nil {
		return nil, err
	}
	taskOptions, err := TaskServiceOptions(options.Repo, options.Coordinator, options.PrepareStoryboardInput, options.Output)
	if err != nil {
		return nil, err
	}
	return &Runtime{
		TaskSubmitter: NewRepoTaskSubmitter(submitter, options.Coordinator),
		TaskOptions:   taskOptions,
		Storyboard: canvasapp.StoryboardOptions{
			Submitter: submitter,
			Snapshots: NewSnapshotReader(options.Commands),
			Principal: options.Principal,
			Settings:  options.Settings,
			Bindings:  NewBindingReader(options.Repo),
			Tasks:     NewTaskReader(options.Repo),
			Submit:    StoryboardSubmitter{repo: options.Repo, options: options}.Submit,
			Wake:      options.Wake,
		},
	}, nil
}

// SubmitStoryboardInTx commits a frozen storyboard plan on the caller's
// transaction. The submitted task service reuses the caller's repository; the
// frozen commit re-reads the price signature through the same transaction.
func SubmitStoryboardInTx(ctx context.Context, repo *repository.Repository, plan *canvasapp.StoryboardSplitPlan, options RuntimeOptions) (tasks.TaskHandle, error) {
	return submitStoryboard(ctx, repo, plan, options)
}

func submitStoryboard(ctx context.Context, repo *repository.Repository, plan *canvasapp.StoryboardSplitPlan, options RuntimeOptions) (tasks.TaskHandle, error) {
	if repo == nil || plan == nil || options.CommandService == nil {
		return tasks.TaskHandle{}, canvasapp.ErrUnavailable
	}
	submitter, err := NewTaskSubmitter(TaskPorts{
		Repo:      repo,
		Preparer:  options.Preparer,
		Principal: options.Principal,
		Settings:  options.Settings,
		Policy:    options.Policy,
		Enabled:   options.Enabled,
		Wake:      options.Wake,
	})
	if err != nil {
		return tasks.TaskHandle{}, err
	}
	serviceOptions, err := TaskServiceOptions(repo, options.Coordinator, options.PrepareStoryboardInput, options.Output)
	if err != nil {
		return tasks.TaskHandle{}, err
	}
	factory := func(frozen canvasapp.TaskSubmitter) (canvasapp.StoryboardTaskService, error) {
		cs, err := options.CommandService(repo)
		if err != nil {
			return nil, err
		}
		return tasks.NewService(repo, cs, NewRepoTaskSubmitter(frozen, options.Coordinator), serviceOptions), nil
	}
	return canvasapp.SubmitStoryboardInTx(ctx, plan, submitter, factory)
}

type StoryboardSubmitter struct {
	repo    *repository.Repository
	options RuntimeOptions
}

func (s StoryboardSubmitter) Submit(ctx context.Context, plan *canvasapp.StoryboardSplitPlan) (tasks.TaskHandle, error) {
	return submitStoryboard(ctx, s.repo, plan, s.options)
}

type snapshotReader struct{ commands *commands.Service }

func NewSnapshotReader(cs *commands.Service) canvasapp.SnapshotReader {
	return snapshotReader{commands: cs}
}

func (r snapshotReader) ReadSnapshot(ctx context.Context, p identity.Principal, id string) (canvasapp.StoryboardSnapshot, error) {
	v, err := r.commands.ReadSnapshot(ctx, p, id)
	if err != nil {
		return canvasapp.StoryboardSnapshot{}, err
	}
	raw, err := json.Marshal(v.Document)
	return canvasapp.StoryboardSnapshot{Document: raw, DocumentEpoch: v.DocumentEpoch, Revision: v.Revision}, err
}

type bindingReader struct{ repo *repository.Repository }

func NewBindingReader(repo *repository.Repository) canvasapp.BindingReader {
	return bindingReader{repo: repo}
}

func (r bindingReader) CanvasTaskBindingForOperation(user, canvas, epoch, actor, client, op string) (*model.CanvasTaskBinding, error) {
	v, err := r.repo.CanvasTaskBindingForOperation(user, canvas, epoch, actor, client, op)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, canvasapp.ErrBindingNotFound
	}
	return v, err
}

type taskReader struct{ repo *repository.Repository }

func NewTaskReader(repo *repository.Repository) canvasapp.TaskReader {
	return taskReader{repo: repo}
}

func (r taskReader) CreationPriceSignature(task *model.Task, channelID, modelKey string) (string, error) {
	return r.repo.CreationPriceSignature(task, channelID, modelKey)
}

func (r taskReader) TaskForUser(userID, id string) (*model.Task, error) {
	return r.repo.TaskForUser(userID, id)
}

func (r taskReader) BillingOrder(id string) (*model.BillingOrder, error) {
	return r.repo.BillingOrder(id)
}
