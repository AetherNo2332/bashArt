// Package adapters binds the canvas application ports to the repository and
// the composition-owned owners. The application package stays persistence-free;
// every repository read or write used by the canvas task path lives here.
package adapters

import (
	"context"

	"yingce/backend/internal/canvas"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/canvas/materializer"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	tasks "yingce/backend/internal/task/canvasbinding"
)

// TaskPorts names the hosts the canvas task application may call besides the
// repository-bound readers constructed here.
type TaskPorts struct {
	Repo      *repository.Repository
	Preparer  canvasapp.TaskPreparer
	Principal canvasapp.TaskPrincipal
	Settings  canvasapp.SettingsKey
	Policy    canvasapp.PolicyReader
	Enabled   func() bool
	Wake      func()
}

// PrepareStoryboardInput is the canvas host hook used by the task service
// before submitting storyboard image/video tasks.
type PrepareStoryboardInput func(context.Context, *repository.Repository, identity.Principal, commands.Document, tasks.SubmitRequest) (tasks.TaskRequest, error)

func NewTaskSubmitter(ports TaskPorts) (canvasapp.TaskSubmitter, error) {
	if ports.Repo == nil {
		return nil, canvasapp.ErrUnavailable
	}
	return canvasapp.NewTaskSubmitter(canvasapp.TaskSubmitterOptions{
		Preparer:  ports.Preparer,
		Principal: ports.Principal,
		Settings:  ports.Settings,
		Channels:  channelReader{repo: ports.Repo},
		Policy:    ports.Policy,
		Enabled:   ports.Enabled,
		Wake:      ports.Wake,
	})
}

// RepoTaskSubmitter adapts the application submitter to the capability's
// repository-typed TaskSubmitter. The repository argument is the caller's
// transaction; it is narrowed to TaskTransaction for every call.
type RepoTaskSubmitter struct {
	submitter   canvasapp.TaskSubmitter
	coordinator *platform.Coordinator
}

func NewRepoTaskSubmitter(submitter canvasapp.TaskSubmitter, coordinator *platform.Coordinator) tasks.TaskSubmitter {
	return RepoTaskSubmitter{submitter: submitter, coordinator: coordinator}
}

func (b RepoTaskSubmitter) Prepare(ctx context.Context, p identity.Principal, req tasks.TaskRequest) (tasks.PreparedTask, error) {
	return b.submitter.Prepare(ctx, p, req)
}

func (b RepoTaskSubmitter) Commit(ctx context.Context, repo *repository.Repository, prepared tasks.PreparedTask) error {
	if repo == nil {
		return canvasapp.ErrUnavailable
	}
	return b.submitter.Commit(ctx, NewTaskTransaction(repo, b.coordinator), prepared)
}

func (b RepoTaskSubmitter) Wake() { b.submitter.Wake() }

// TaskServiceOptions binds the materializer and output quota hooks to the
// transaction the task service passes in.
func TaskServiceOptions(repo *repository.Repository, coordinator *platform.Coordinator, prepare PrepareStoryboardInput, output *canvasapp.OutputProcessor) (tasks.ServiceOptions, error) {
	if repo == nil {
		return tasks.ServiceOptions{}, canvasapp.ErrUnavailable
	}
	options, err := canvasapp.TaskOptions(tasks.ServiceOptions{PrepareStoryboardInput: prepare}, output)
	if err != nil {
		return tasks.ServiceOptions{}, err
	}
	options.ValidateOutputs = func(_ context.Context, tx *repository.Repository, owner string, count int, bytes int64) error {
		if tx == nil {
			return canvasapp.ErrUnavailable
		}
		policy, err := platform.New(tx, coordinator, nil).RuntimePolicy()
		if err != nil {
			return err
		}
		usage, err := tx.UserStorageUsage(owner)
		if err != nil {
			return err
		}
		if usage.AssetCount+int64(count) > policy.Resource.AssetCount {
			return kernel.QuotaExceeded("本地素材数量已达到上限，请清理或调整存储限制")
		}
		return taskmod.ValidateStructuredQuota(usage, "asset", true, bytes, policy.Resource)
	}
	options.MaterializerFactory = func(tx *repository.Repository, cs *commands.Service, hooks tasks.MaterializerOptions) tasks.MaterializerPort {
		return materializer.New(tx, cs, materializer.Options{PrepareOutput: hooks.PrepareOutput, ValidateOutputs: hooks.ValidateOutputs})
	}
	return options, nil
}

type channelReader struct{ repo *repository.Repository }

func (r channelReader) SystemChannel(id string) (*model.ModelChannel, error) {
	return r.repo.SystemChannel(id)
}

func (r channelReader) ChannelModelByKey(channelID, modelKey string) (*model.ChannelModel, error) {
	return r.repo.ChannelModelByKey(channelID, modelKey)
}

type taskTransaction struct {
	repo        *repository.Repository
	coordinator *platform.Coordinator
}

func NewTaskTransaction(repo *repository.Repository, coordinator *platform.Coordinator) canvasapp.TaskTransaction {
	return taskTransaction{repo: repo, coordinator: coordinator}
}

func (tx taskTransaction) SystemChannel(id string) (*model.ModelChannel, error) {
	return tx.repo.SystemChannel(id)
}

func (tx taskTransaction) ChannelModelByKey(channelID, modelKey string) (*model.ChannelModel, error) {
	return tx.repo.ChannelModelByKey(channelID, modelKey)
}

func (tx taskTransaction) CreationPriceSignature(task *model.Task, channelID, modelKey string) (string, error) {
	return tx.repo.CreationPriceSignature(task, channelID, modelKey)
}

func (tx taskTransaction) RuntimePolicy() (platform.RuntimePolicySetting, error) {
	return platform.New(tx.repo, tx.coordinator, nil).RuntimePolicy()
}

func (tx taskTransaction) ValidateTaskQuota(userID string, incomingBytes int64, policy platform.RuntimeResourcePolicy) error {
	usage, err := tx.repo.UserStorageUsage(userID)
	if err != nil {
		return err
	}
	return taskmod.ValidateTaskQuota(usage, incomingBytes, policy)
}

func (tx taskTransaction) CommitPreparedTask(task *model.Task, order *model.BillingOrder, activeLimit int) error {
	return tx.repo.CommitPreparedTask(task, order, activeLimit)
}

func (tx taskTransaction) CreateTaskControlBinding(binding *model.TaskControlBinding) error {
	return tx.repo.CreateTaskControlBinding(binding)
}

func (tx taskTransaction) InsertPlatformSubmission(task *model.Task) error {
	if task == nil {
		return canvasapp.ErrUnavailable
	}
	return tx.repo.InsertPlatformSubmission(canvas.PlatformSubmission(*task))
}
