package application

import (
	"context"
	"encoding/json"

	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	tasks "yingce/backend/internal/task/canvasbinding"
)

// SnapshotReader reads the current canvas command snapshot.
type SnapshotReader interface {
	ReadSnapshot(context.Context, identity.Principal, string) (StoryboardSnapshot, error)
}

// StoryboardOptions binds the storyboard application to narrow owners. Reads
// outside SubmitStoryboardInTx use explicit root-scoped readers; the frozen
// commit uses the caller's TaskTransaction.
type StoryboardOptions struct {
	Submitter TaskSubmitter
	Snapshots SnapshotReader
	Principal TaskPrincipal
	Settings  SettingsKey
	Bindings  BindingReader
	Tasks     TaskReader
	Submit    func(context.Context, *StoryboardSplitPlan) (tasks.TaskHandle, error)
	Wake      func()
}

// NewStoryboardApplicationWithOptions assembles the production storyboard
// application over narrow ports while keeping the legacy constructor intact.
func NewStoryboardApplicationWithOptions(options StoryboardOptions) (*StoryboardApplication, error) {
	if missing(options.Submitter) || missing(options.Snapshots) || missing(options.Principal) ||
		missing(options.Settings) || missing(options.Bindings) || missing(options.Tasks) ||
		options.Submit == nil || options.Wake == nil {
		return nil, ErrUnavailable
	}
	return NewStoryboardApplication(storyboardHost{options: options})
}

// storyboardHost adapts the narrow storyboard owners to StoryboardHost without
// embedding a repository. Price/task/order reads are explicit ports bound by
// the composition root; the frozen commit takes its transaction per call.
type storyboardHost struct{ options StoryboardOptions }

var _ StoryboardHost = storyboardHost{}

func (h storyboardHost) TaskPrincipal(user string) (identity.Principal, error) {
	return h.options.Principal.TaskPrincipal(user)
}

func (h storyboardHost) SettingsEncryptionKey() ([]byte, error) {
	return h.options.Settings.SettingsEncryptionKey()
}

func (h storyboardHost) WakeTaskDispatcher() { h.options.Wake() }

func (h storyboardHost) ReadSnapshot(ctx context.Context, p identity.Principal, id string) (StoryboardSnapshot, error) {
	return h.options.Snapshots.ReadSnapshot(ctx, p, id)
}

func (h storyboardHost) PrepareCanvasTask(ctx context.Context, p identity.Principal, raw json.RawMessage, admission *cpapp.Admission) (tasks.PreparedTask, error) {
	var req tasks.TaskRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return tasks.PreparedTask{}, err
	}
	return h.options.Submitter.PrepareWithAdmission(ctx, p, req, admission)
}

func (h storyboardHost) CanvasTaskBindingForOperation(user, canvas, epoch, actor, client, op string) (*model.CanvasTaskBinding, error) {
	return h.options.Bindings.CanvasTaskBindingForOperation(user, canvas, epoch, actor, client, op)
}

func (h storyboardHost) SubmitStoryboard(ctx context.Context, plan *StoryboardSplitPlan) (tasks.TaskHandle, error) {
	return h.options.Submit(ctx, plan)
}

func (h storyboardHost) CreationPriceSignature(task *model.Task, channelID, modelKey string) (string, error) {
	return h.options.Tasks.CreationPriceSignature(task, channelID, modelKey)
}

func (h storyboardHost) TaskForUser(userID, id string) (*model.Task, error) {
	return h.options.Tasks.TaskForUser(userID, id)
}

func (h storyboardHost) BillingOrder(id string) (*model.BillingOrder, error) {
	return h.options.Tasks.BillingOrder(id)
}

// frozenStoryboard commits the exact prepared storyboard task: the prompt must
// still match, the price signature is re-read inside the caller's transaction,
// and then the canvas task submitter commits.
type frozenStoryboard struct {
	plan      *StoryboardSplitPlan
	submitter TaskSubmitter
}

func (d frozenStoryboard) Prepare(_ context.Context, _ identity.Principal, req tasks.TaskRequest) (tasks.PreparedTask, error) {
	if d.plan == nil || req.Prompt != d.plan.Prepared.Task.Prompt {
		return tasks.PreparedTask{}, cpapp.CreationConflict("拆镜上下文已变化，请重新确认费用")
	}
	return d.plan.Prepared, nil
}

func (d frozenStoryboard) PrepareWithAdmission(ctx context.Context, p identity.Principal, req tasks.TaskRequest, _ *cpapp.Admission) (tasks.PreparedTask, error) {
	return d.Prepare(ctx, p, req)
}

func (d frozenStoryboard) Commit(ctx context.Context, tx TaskTransaction, prepared tasks.PreparedTask) error {
	if d.plan == nil {
		return ErrUnavailable
	}
	input, _ := decodeCanvasTaskInput(prepared.Task.InputJSON)
	got, err := tx.CreationPriceSignature(&prepared.Task, input.Config.ChannelID, input.Config.Model)
	if err != nil {
		return err
	}
	if got != d.plan.Signature {
		return cpapp.CreationConflict("模型或价格配置已更新，请重新确认")
	}
	return d.submitter.Commit(ctx, tx, prepared)
}

func (d frozenStoryboard) Wake() {}

// StoryboardTaskService is the transaction-bound task service the composition
// root builds for the frozen submitter.
type StoryboardTaskService interface {
	Submit(context.Context, identity.Principal, tasks.SubmitRequest) (tasks.TaskHandle, error)
}

// StoryboardServiceFactory builds that service over the caller's transaction.
type StoryboardServiceFactory func(TaskSubmitter) (StoryboardTaskService, error)

func SubmitStoryboardInTx(ctx context.Context, plan *StoryboardSplitPlan, submitter TaskSubmitter, factory StoryboardServiceFactory) (tasks.TaskHandle, error) {
	if plan == nil || missing(submitter) || factory == nil {
		return tasks.TaskHandle{}, ErrUnavailable
	}
	frozen := frozenStoryboard{plan: plan, submitter: submitter}
	service, err := factory(frozen)
	if err != nil {
		return tasks.TaskHandle{}, err
	}
	var request tasks.SubmitRequest
	if err = json.Unmarshal(plan.Submission, &request); err != nil {
		return tasks.TaskHandle{}, err
	}
	return service.Submit(ctx, plan.Principal, request)
}
