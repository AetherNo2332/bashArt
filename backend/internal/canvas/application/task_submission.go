package application

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"yingce/backend/internal/correlation"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	taskmod "yingce/backend/internal/task"
	tasks "yingce/backend/internal/task/canvasbinding"
)

// TaskPreparer is the creation-platform admission surface the canvas submitter
// delegates to. The composition root resolves the process-wide task runtime per
// call; this port must never cache the runtime.
type TaskPreparer interface {
	PrepareCreationTask(string, cpapp.TaskRequest, *cpapp.Admission, string) (cpapp.PreparedTask, error)
}

// TaskPrincipal mints task principals and grants control-plane targets.
type TaskPrincipal interface {
	TaskPrincipal(string) (identity.Principal, error)
	GrantTaskTarget(context.Context, identity.Principal, taskmod.TargetRef) (identity.Grant, error)
}

// SettingsKey exposes the settings key and the secret protection used while
// freezing task input.
type SettingsKey interface {
	SettingsEncryptionKey() ([]byte, error)
	ProtectTaskSecretsRaw(json.RawMessage) (json.RawMessage, error)
}

// ChannelReader reads system channel selections outside a command transaction.
type ChannelReader interface {
	SystemChannel(string) (*model.ModelChannel, error)
	ChannelModelByKey(string, string) (*model.ChannelModel, error)
}

// PolicyReader resolves the runtime policy used for task admission.
type PolicyReader interface {
	RuntimePolicy() (platform.RuntimePolicySetting, error)
}

// BindingReader reads canvas task bindings for operation replay.
type BindingReader interface {
	CanvasTaskBindingForOperation(user, canvas, epoch, actor, client, op string) (*model.CanvasTaskBinding, error)
}

// TaskReader reads tasks, billing orders and price signatures. Commit-time
// reads must go through TaskTransaction so they share the caller's transaction.
type TaskReader interface {
	CreationPriceSignature(*model.Task, string, string) (string, error)
	TaskForUser(string, string) (*model.Task, error)
	BillingOrder(string) (*model.BillingOrder, error)
}

// TaskTransaction is the caller-owned transaction narrowed to the canvas task
// commit surface. Every method must run on the same transaction as the task
// insert and the control binding.
type TaskTransaction interface {
	SystemChannel(string) (*model.ModelChannel, error)
	ChannelModelByKey(string, string) (*model.ChannelModel, error)
	CreationPriceSignature(*model.Task, string, string) (string, error)
	RuntimePolicy() (platform.RuntimePolicySetting, error)
	ValidateTaskQuota(string, int64, platform.RuntimeResourcePolicy) error
	CommitPreparedTask(*model.Task, *model.BillingOrder, int) error
	CreateTaskControlBinding(*model.TaskControlBinding) error
	InsertPlatformSubmission(*model.Task) error
}

// TaskSubmitter is the application-level submitter port. The frozen storyboard
// path and the composition bridge both depend on this shape.
type TaskSubmitter interface {
	Prepare(context.Context, identity.Principal, tasks.TaskRequest) (tasks.PreparedTask, error)
	PrepareWithAdmission(context.Context, identity.Principal, tasks.TaskRequest, *cpapp.Admission) (tasks.PreparedTask, error)
	Commit(context.Context, TaskTransaction, tasks.PreparedTask) error
	Wake()
}

// TaskSubmitterOptions names every authority the canvas submitter may use.
type TaskSubmitterOptions struct {
	Preparer  TaskPreparer
	Principal TaskPrincipal
	Settings  SettingsKey
	Channels  ChannelReader
	Policy    PolicyReader
	Enabled   func() bool
	Wake      func()
}

// canvasSubmitter owns canvas task admission, selection resolution, control
// binding and commit for one repository scope.
type canvasSubmitter struct{ options TaskSubmitterOptions }

func NewTaskSubmitter(options TaskSubmitterOptions) (TaskSubmitter, error) {
	if missing(options.Preparer) || missing(options.Principal) || missing(options.Settings) ||
		missing(options.Channels) || missing(options.Policy) || options.Enabled == nil || options.Wake == nil {
		return nil, ErrUnavailable
	}
	return &canvasSubmitter{options: options}, nil
}

func (d *canvasSubmitter) Prepare(ctx context.Context, p identity.Principal, req tasks.TaskRequest) (tasks.PreparedTask, error) {
	return d.prepare(ctx, p, req, nil)
}

func (d *canvasSubmitter) ready() error {
	if d == nil || d.options.Enabled == nil || d.options.Wake == nil || missing(d.options.Preparer) ||
		missing(d.options.Principal) || missing(d.options.Settings) || missing(d.options.Channels) || missing(d.options.Policy) {
		return ErrUnavailable
	}
	return nil
}

// PrepareWithAdmission freezes a storyboard task with the caller's admission.
// Admission can initialize the default user group, so it runs outside the
// canvas transaction.
func (d *canvasSubmitter) PrepareWithAdmission(ctx context.Context, p identity.Principal, req tasks.TaskRequest, admission *cpapp.Admission) (tasks.PreparedTask, error) {
	return d.prepare(ctx, p, req, admission)
}

func (d *canvasSubmitter) prepare(ctx context.Context, p identity.Principal, req tasks.TaskRequest, admission *cpapp.Admission) (tasks.PreparedTask, error) {
	if err := d.ready(); err != nil {
		return tasks.PreparedTask{}, err
	}
	raw, err := json.Marshal(req.Input)
	if err != nil {
		return tasks.PreparedTask{}, err
	}
	wire, err := PrepareTaskInput(d.options.Enabled(), p, TaskIntent{Mode: req.Mode, Type: req.Type, Operation: req.Operation, Prompt: req.Prompt, LogicalModelID: req.LogicalModelID, Input: raw})
	if err != nil {
		return tasks.PreparedTask{}, err
	}
	ids := correlation.IDsFrom(ctx)
	wire.TraceID, wire.RequestID = ids.TraceID, ids.RequestID
	prepared, err := d.options.Preparer.PrepareCreationTask(p.OwnerID, wire, admission, req.CanvasID)
	if err != nil {
		return tasks.PreparedTask{}, err
	}
	if prepared.Task == nil {
		return tasks.PreparedTask{}, ErrUnavailable
	}
	task := prepared.Task
	selection := tasks.PreparedTask{ChannelID: prepared.ChannelID, ChannelUpdatedAt: prepared.ChannelUpdatedAt, ModelUpdatedAt: prepared.ModelUpdatedAt}
	if err := d.resolveCanvasSelection(task, prepared, &selection); err != nil {
		return selection, err
	}
	raw, err = d.options.Settings.ProtectTaskSecretsRaw(json.RawMessage(task.InputJSON))
	if err != nil {
		return selection, err
	}
	task.InputJSON = string(raw)
	if prepared.Order != nil {
		task.BillingOrderID = prepared.Order.ID
	}
	policy, err := d.options.Policy.RuntimePolicy()
	if err != nil {
		return tasks.PreparedTask{}, err
	}
	selection.Task, selection.BillingOrder, selection.ActiveTaskLimit = *task, prepared.Order, policy.Task.ActiveTaskLimit
	if err := d.bindCanvasControl(ctx, p, req.CanvasID, task, &selection); err != nil {
		return tasks.PreparedTask{}, err
	}
	return selection, nil
}

func (d *canvasSubmitter) Commit(ctx context.Context, tx TaskTransaction, prepared tasks.PreparedTask) error {
	if d == nil || missing(tx) {
		return ErrUnavailable
	}
	if err := validateCanvasPreparedSelection(tx, prepared); err != nil {
		return err
	}
	policy, err := tx.RuntimePolicy()
	if err != nil {
		return err
	}
	incoming := int64(len(prepared.Task.Prompt) + len(prepared.Task.InputJSON))
	if err := tx.ValidateTaskQuota(prepared.Task.UserID, incoming, policy.Resource); err != nil {
		return err
	}
	if policy.Task.ActiveTaskLimit < 1 {
		return fmt.Errorf("invalid task admission limit")
	}
	if err := tx.CommitPreparedTask(&prepared.Task, prepared.BillingOrder, policy.Task.ActiveTaskLimit); err != nil {
		return err
	}
	if err := commitCanvasControlBinding(tx, prepared); err != nil {
		return err
	}
	return tx.InsertPlatformSubmission(&prepared.Task)
}

func (d *canvasSubmitter) Wake() { d.options.Wake() }

func (d *canvasSubmitter) resolveCanvasSelection(task *model.Task, prepared cpapp.PreparedTask, selection *tasks.PreparedTask) error {
	input, err := decodeCanvasTaskInput(task.InputJSON)
	if err != nil {
		return err
	}
	if task.LogicalModelID == "" {
		task.ChannelModelID, task.Model, task.Provider = prepared.ChannelModelID, input.Config.Model, "managed"
		if selection.ChannelID == "" {
			channel, e := d.options.Channels.SystemChannel(input.Config.ChannelID)
			if e != nil || !channel.Enabled || channel.Scope != model.ChannelScopeSystem {
				return kernel.InvalidModelSelection("所选渠道已停用")
			}
			item, e := d.options.Channels.ChannelModelByKey(channel.ID, input.Config.Model)
			if e != nil || !item.Enabled {
				return kernel.InvalidModelSelection("所选模型已停用")
			}
			task.ChannelModelID, task.Model, task.Provider = item.ID, item.ModelKey, "managed"
			selection.ChannelID, selection.ChannelUpdatedAt, selection.ModelUpdatedAt = channel.ID, channel.UpdatedAt, item.UpdatedAt
		}
	}
	return nil
}

func (d *canvasSubmitter) bindCanvasControl(ctx context.Context, p identity.Principal, canvasID string, task *model.Task, selection *tasks.PreparedTask) error {
	if canvasID == "" {
		return nil
	}
	principal, err := d.options.Principal.TaskPrincipal(p.OwnerID)
	if err != nil {
		return err
	}
	if p.Owner.Valid() && p.Owner != principal.Owner {
		return taskmod.ErrControlBindingOwner
	}
	target := taskmod.TargetRef{Kind: identity.ResourceKind("canvas"), ID: canvasID}
	grant, err := d.options.Principal.GrantTaskTarget(ctx, principal, target)
	if err != nil {
		return err
	}
	selection.ControlBinding, err = taskmod.NewControlBinding(task, principal.Owner, target, taskmod.ConsumerKind("canvas"), grant, time.Now())
	return err
}

func validateCanvasPreparedSelection(tx TaskTransaction, prepared tasks.PreparedTask) error {
	if prepared.ChannelID == "" {
		return nil
	}
	channel, err := tx.SystemChannel(prepared.ChannelID)
	if err != nil || !channel.Enabled || channel.Scope != model.ChannelScopeSystem || !channel.UpdatedAt.Equal(prepared.ChannelUpdatedAt) {
		return kernel.InvalidModelSelection("渠道配置已变化，请重新选择")
	}
	item, err := tx.ChannelModelByKey(prepared.ChannelID, prepared.Task.Model)
	if err != nil || !item.Enabled || item.ID != prepared.Task.ChannelModelID || !item.UpdatedAt.Equal(prepared.ModelUpdatedAt) {
		return kernel.InvalidModelSelection("模型配置已变化，请重新选择")
	}
	return nil
}

func commitCanvasControlBinding(tx TaskTransaction, prepared tasks.PreparedTask) error {
	if prepared.ControlBinding == nil {
		return nil
	}
	if prepared.ControlBinding.TaskID != prepared.Task.ID {
		return taskmod.ErrControlBindingTask
	}
	return tx.CreateTaskControlBinding(prepared.ControlBinding)
}
