package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"yingce/backend/internal/canvas"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/canvas/materializer"
	"yingce/backend/internal/correlation"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"

	taskmod "yingce/backend/internal/task"
	tasks "yingce/backend/internal/task/canvasbinding"
)

type legacyFixtureStep15CanvasSubmitter struct {
	svc       *Host
	repo      *repository.Repository
	admission *cpapp.Admission
	enabled   func() bool
}

func (d *legacyFixtureStep15CanvasSubmitter) Prepare(ctx context.Context, p identity.Principal, req tasks.TaskRequest) (tasks.PreparedTask, error) {
	if d == nil || d.svc == nil || d.enabled == nil {
		return tasks.PreparedTask{}, canvasapp.ErrUnavailable
	}
	raw, err := json.Marshal(req.Input)
	if err != nil {
		return tasks.PreparedTask{}, err
	}
	wire, err := canvasapp.PrepareTaskInput(d.enabled(), p, canvasapp.TaskIntent{Mode: req.Mode, Type: req.Type, Operation: req.Operation, Prompt: req.Prompt, LogicalModelID: req.LogicalModelID, Input: raw})
	if err != nil {
		return tasks.PreparedTask{}, err
	}
	ids := correlation.IDsFrom(ctx)
	wire.TraceID, wire.RequestID = ids.TraceID, ids.RequestID
	prepared, err := (legacyFixtureStep16CreationTasks{svc: d.svc}).PrepareCreationTask(p.OwnerID, wire, d.admission, req.CanvasID)
	if err != nil {
		return tasks.PreparedTask{}, err
	}
	if prepared.Task == nil {
		return tasks.PreparedTask{}, canvasapp.ErrUnavailable
	}
	task := prepared.Task
	selection := tasks.PreparedTask{ChannelID: prepared.ChannelID, ChannelUpdatedAt: prepared.ChannelUpdatedAt, ModelUpdatedAt: prepared.ModelUpdatedAt}
	if err := d.resolveCanvasSelection(task, prepared, &selection); err != nil {
		return selection, err
	}
	raw, err = d.svc.ProtectTaskSecretsRaw(json.RawMessage(task.InputJSON))
	if err != nil {
		return selection, err
	}
	task.InputJSON = string(raw)
	if prepared.Order != nil {
		task.BillingOrderID = prepared.Order.ID
	}
	policy, err := d.svc.Platform().RuntimePolicy()
	if err != nil {
		return tasks.PreparedTask{}, err
	}
	selection.Task, selection.BillingOrder, selection.ActiveTaskLimit = *task, prepared.Order, policy.Task.ActiveTaskLimit
	if err := d.bindCanvasControl(ctx, p, req.CanvasID, task, &selection); err != nil {
		return tasks.PreparedTask{}, err
	}

	return selection, nil
}
func (d *legacyFixtureStep15CanvasSubmitter) Commit(ctx context.Context, tx *repository.Repository, prepared tasks.PreparedTask) error {
	if d == nil || d.svc == nil || tx == nil {
		return canvasapp.ErrUnavailable
	}
	if err := legacyFixtureValidateCanvasPreparedSelection(tx, prepared); err != nil {
		return err
	}

	policy, e := platform.New(tx, d.svc.Platform().Coordinator, nil).RuntimePolicy()
	if e != nil {
		return e
	}
	usage, e := tx.UserStorageUsage(prepared.Task.UserID)
	if e != nil {
		return e
	}
	if e = taskmod.ValidateTaskQuota(usage, int64(len(prepared.Task.Prompt)+len(prepared.Task.InputJSON)), policy.Resource); e != nil {
		return e
	}
	if policy.Task.ActiveTaskLimit < 1 {
		return fmt.Errorf("invalid task admission limit")
	}
	if e = tx.CommitPreparedTask(&prepared.Task, prepared.BillingOrder, policy.Task.ActiveTaskLimit); e != nil {
		return e
	}
	if e = legacyFixtureCommitCanvasControlBinding(tx, prepared); e != nil {
		return e
	}

	return tx.InsertPlatformSubmission(canvas.PlatformSubmission(prepared.Task))
}
func (d *legacyFixtureStep15CanvasSubmitter) Wake() { d.svc.WakeTaskDispatcher() }
func legacyFixtureStep15Trim(v any) string          { s, _ := v.(string); return strings.TrimSpace(s) }

func legacyFixtureStep15CanvasTaskOptions(svc *Host, output *canvasapp.OutputProcessor) tasks.ServiceOptions {
	options := tasks.ServiceOptions{PrepareStoryboardInput: svc.PrepareCanvasStoryboardInput, PrepareOutput: output.PrepareCanvasTaskOutput, ValidateOutputs: func(ctx context.Context, tx *repository.Repository, owner string, count int, bytes int64) error {
		policy, e := platform.New(tx, svc.Platform().Coordinator, nil).RuntimePolicy()
		if e != nil {
			return e
		}
		usage, e := tx.UserStorageUsage(owner)
		if e != nil {
			return e
		}
		if usage.AssetCount+int64(count) > policy.Resource.AssetCount {
			return kernel.QuotaExceeded("本地素材数量已达到上限，请清理或调整存储限制")
		}
		return taskmod.ValidateStructuredQuota(usage, "asset", true, bytes, policy.Resource)
	}}
	options.MaterializerFactory = func(repo *repository.Repository, cs *commands.Service, o tasks.MaterializerOptions) tasks.MaterializerPort {
		return materializer.New(repo, cs, materializer.Options{PrepareOutput: o.PrepareOutput, ValidateOutputs: o.ValidateOutputs})
	}
	return options
}

func (d *legacyFixtureStep15CanvasSubmitter) resolveCanvasSelection(task *model.Task, prepared cpapp.PreparedTask, selection *tasks.PreparedTask) error {
	var input map[string]any
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		return err
	}
	if task.LogicalModelID == "" {
		cfg, _ := input["config"].(map[string]any)
		task.ChannelModelID, task.Model, task.Provider = prepared.ChannelModelID, legacyFixtureStep15Trim(cfg["model"]), "managed"
		if selection.ChannelID == "" {
			channel, e := d.repo.SystemChannel(legacyFixtureStep15Trim(cfg["channelId"]))
			if e != nil || !channel.Enabled || channel.Scope != model.ChannelScopeSystem {
				return kernel.InvalidModelSelection("所选渠道已停用")
			}
			item, e := d.repo.ChannelModelByKey(channel.ID, legacyFixtureStep15Trim(cfg["model"]))
			if e != nil || !item.Enabled {
				return kernel.InvalidModelSelection("所选模型已停用")
			}
			task.ChannelModelID, task.Model, task.Provider = item.ID, item.ModelKey, "managed"
			selection.ChannelID, selection.ChannelUpdatedAt, selection.ModelUpdatedAt = channel.ID, channel.UpdatedAt, item.UpdatedAt
		}
	}
	return nil
}
func (d *legacyFixtureStep15CanvasSubmitter) bindCanvasControl(ctx context.Context, p identity.Principal, canvasID string, task *model.Task, selection *tasks.PreparedTask) error {
	if canvasID != "" {
		principal, e := d.svc.TaskPrincipal(p.OwnerID)
		if e != nil {
			return e
		}
		if p.Owner.Valid() && p.Owner != principal.Owner {
			return taskmod.ErrControlBindingOwner
		}
		target := taskmod.TargetRef{Kind: identity.ResourceKind("canvas"), ID: canvasID}
		grant, e := d.svc.GrantTaskTarget(ctx, principal, target)
		if e != nil {
			return e
		}
		selection.ControlBinding, e = taskmod.NewControlBinding(task, principal.Owner, target, taskmod.ConsumerKind("canvas"), grant, time.Now())
		if e != nil {
			return e
		}
	}
	return nil
}
func legacyFixtureValidateCanvasPreparedSelection(tx *repository.Repository, prepared tasks.PreparedTask) error {
	if prepared.ChannelID != "" {
		channel, e := tx.SystemChannel(prepared.ChannelID)
		if e != nil || !channel.Enabled || channel.Scope != model.ChannelScopeSystem || !channel.UpdatedAt.Equal(prepared.ChannelUpdatedAt) {
			return kernel.InvalidModelSelection("渠道配置已变化，请重新选择")
		}
		item, e := tx.ChannelModelByKey(prepared.ChannelID, prepared.Task.Model)
		if e != nil || !item.Enabled || item.ID != prepared.Task.ChannelModelID || !item.UpdatedAt.Equal(prepared.ModelUpdatedAt) {
			return kernel.InvalidModelSelection("模型配置已变化，请重新选择")
		}
	}
	return nil
}
func legacyFixtureCommitCanvasControlBinding(tx *repository.Repository, prepared tasks.PreparedTask) error {
	if prepared.ControlBinding != nil {
		if prepared.ControlBinding.TaskID != prepared.Task.ID {
			return taskmod.ErrControlBindingTask
		}
		if e := tx.CreateTaskControlBinding(prepared.ControlBinding); e != nil {
			return e
		}
	}
	return nil
}
