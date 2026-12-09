package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	canvasdomain "yingce/backend/internal/canvas"
	canvascmd "yingce/backend/internal/canvas/commands"
	canvasmaterializer "yingce/backend/internal/canvas/materializer"
	"yingce/backend/internal/correlation"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	tasks "yingce/backend/internal/task/canvasbinding"
)

// taskControlGrantor is the narrow control-plane port used to authorize a
// declared task target at submission time. *task.ControlService implements it;
// app never mints grants itself.
type taskControlGrantor interface {
	GrantForTarget(ctx context.Context, principal identity.Principal, target taskmod.TargetRef) (identity.Grant, error)
}

var errTaskControlUnavailable = errors.New("canvas task control: grantor is not configured")

type canvasTaskSubmitter struct {
	s         *Service
	admission *taskAdmission
}

func (s *Service) CanvasTaskSubmitter() tasks.TaskSubmitter { return &canvasTaskSubmitter{s: s} }

func prepareCanvasTaskInput(s *Service, p identity.Principal, req tasks.TaskRequest) (string, map[string]any, error) {
	if !s.canvasCommandMode || !p.HasScope("generation.submit") || p.Role == "viewer" {
		return "", nil, Forbidden("没有生成权限")
	}
	if req.Mode == "previs" {
		// 服务端白模渲染器已下线；预演由浏览器导演台视口录制。
		return "", nil, BadAuthRequest("服务端预演渲染已下线，请在导演台中预览")
	}
	input, err := normalizeTaskInput(req.Input)
	if err != nil {
		return "", nil, err
	}
	if unsafeCanvasTaskInput(input) || isTextReplayTaskRequest(input) {
		return "", nil, BadAuthRequest("任务只能使用主机已配置的执行渠道")
	}
	config, _ := input["config"].(map[string]any)
	if req.LogicalModelID == "" && (config == nil || strValue(config["channelId"]) == "" || strValue(config["model"]) == "") {
		return "", nil, InvalidModelSelection("请先选择主机配置的模型")
	}
	input["mode"], input["prompt"] = req.Mode, req.Prompt
	typ := cp.TaskType(cp.Capability(req.Mode))
	if typ == "" {
		return "", nil, BadAuthRequest("不支持的任务类型")
	}
	if req.Type != "" && req.Type != typ {
		return "", nil, BadAuthRequest("任务类型与生成模式不符")
	}
	if strings.HasPrefix(req.Operation, "cloud_agent") {
		return "", nil, BadAuthRequest("不支持内置 Agent 任务")
	}
	return typ, input, nil
}

func (d *canvasTaskSubmitter) Prepare(ctx context.Context, p identity.Principal, req tasks.TaskRequest) (tasks.PreparedTask, error) {
	typ, input, err := prepareCanvasTaskInput(d.s, p, req)
	if err != nil {
		return tasks.PreparedTask{}, err
	}
	control := canvasTaskControl(req.CanvasID)
	preparation := &creationTaskPreparation{}
	ids := correlation.IDsFrom(ctx)
	task, err := d.s.CreateTask(p.OwnerID, CreateTaskRequest{Type: typ, Operation: req.Operation, Prompt: req.Prompt, LogicalModelID: req.LogicalModelID, Input: input, admission: d.admission, creationPrepare: preparation, control: control, TraceID: ids.TraceID, RequestID: ids.RequestID})
	if err != nil {
		return tasks.PreparedTask{}, err
	}
	// Existing creation preparation returns private normalized input before
	// secret protection. Protect the host-resolved credentials BEFORE persistence.
	var normalized map[string]any
	if err = json.Unmarshal([]byte(task.InputJSON), &normalized); err != nil {
		return tasks.PreparedTask{}, err
	}
	selection := tasks.PreparedTask{}
	if task.LogicalModelID == "" {
		if err = prepareCanvasSystemChannelSelection(d.s, task, normalized, preparation, &selection); err != nil {
			return tasks.PreparedTask{}, err
		}
	}
	if err = d.s.protectTaskSecrets(normalized); err != nil {
		return tasks.PreparedTask{}, err
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return tasks.PreparedTask{}, err
	}
	task.InputJSON = string(raw)
	if preparation.Order != nil {
		task.BillingOrderID = preparation.Order.ID
	}
	policy, err := d.s.Platform().RuntimePolicy()
	if err != nil {
		return tasks.PreparedTask{}, err
	}
	selection.Task, selection.BillingOrder, selection.ActiveTaskLimit = *task, preparation.Order, policy.Task.ActiveTaskLimit
	if control != nil {
		binding, err := d.canvasControlBinding(ctx, p, task, *control)
		if err != nil {
			return tasks.PreparedTask{}, err
		}
		selection.ControlBinding = binding
	}
	return selection, nil
}
func (d *canvasTaskSubmitter) Commit(ctx context.Context, tx *repository.Repository, prepared tasks.PreparedTask) error {
	// SQLite serializes writes. Read quotas in this transaction rather than
	// taking storageMu after the database write lock (inverse order can deadlock
	// with provider completion). No wake or nested write transaction here.
	if prepared.ChannelID != "" {
		channel, err := tx.SystemChannel(prepared.ChannelID)
		if err != nil || !channel.Enabled || channel.Scope != model.ChannelScopeSystem || !channel.UpdatedAt.Equal(prepared.ChannelUpdatedAt) {
			return InvalidModelSelection("渠道配置已变化，请重新选择")
		}
		item, err := tx.ChannelModelByKey(prepared.ChannelID, prepared.Task.Model)
		if err != nil || !item.Enabled || item.ID != prepared.Task.ChannelModelID || !item.UpdatedAt.Equal(prepared.ModelUpdatedAt) {
			return InvalidModelSelection("模型配置已变化，请重新选择")
		}
	}
	domain := platform.New(tx, d.s.coordinator, platformHost{svc: d.s})
	policy, err := domain.RuntimePolicy()
	if err != nil {
		return err
	}
	usage, err := tx.UserStorageUsage(prepared.Task.UserID)
	if err != nil {
		return err
	}
	bytes := int64(len(prepared.Task.Prompt) + len(prepared.Task.InputJSON))
	if err = validateTaskStorageQuotaWithPolicy(usage, bytes, policy.Resource); err != nil {
		return err
	}
	if policy.Task.ActiveTaskLimit < 1 {
		return fmt.Errorf("invalid task admission limit")
	}
	if err := tx.CommitPreparedTask(&prepared.Task, prepared.BillingOrder, policy.Task.ActiveTaskLimit); err != nil {
		return err
	}
	// 控制面绑定必须与任务、冻结和平台提交同一事务：插入失败整体回滚。
	if prepared.ControlBinding != nil {
		if prepared.ControlBinding.TaskID != prepared.Task.ID {
			return taskmod.ErrControlBindingTask
		}
		if err := tx.CreateTaskControlBinding(prepared.ControlBinding); err != nil {
			return err
		}
	}
	// 画布任务同时登记为平台任务：与任务、冻结和画布绑定同一事务，结果放置与版本仍由画布任务服务负责。
	return tx.InsertPlatformSubmission(canvasPlatformSubmission(prepared.Task))
}

// canvasTaskControl declares the control-plane target and consumer for one
// submission. The canvas ID comes from the command, never from ProjectID.
func canvasTaskControl(canvasID string) *taskControlSpec {
	canvasID = strings.TrimSpace(canvasID)
	if canvasID == "" {
		return nil
	}
	return &taskControlSpec{
		Target:   taskmod.TargetRef{Kind: identity.ResourceKind("canvas"), ID: canvasID},
		Consumer: taskmod.ConsumerKind("canvas"),
	}
}

// canvasControlBinding mints the durable binding row for a declared canvas
// target. The grant comes only from the injected control plane; a missing
// grantor, a caller owner that disagrees with the minted server principal, or a
// failed authorization rejects the submission before any task row is written.
func (d *canvasTaskSubmitter) canvasControlBinding(ctx context.Context, p identity.Principal, task *model.Task, spec taskControlSpec) (*model.TaskControlBinding, error) {
	if d.s == nil || d.s.taskControl == nil {
		return nil, errTaskControlUnavailable
	}
	principal, err := d.s.TaskPrincipal(p.OwnerID)
	if err != nil {
		return nil, err
	}
	if p.Owner.Valid() && p.Owner != principal.Owner {
		return nil, taskmod.ErrControlBindingOwner
	}
	grant, err := d.s.taskControl.GrantForTarget(ctx, principal, spec.Target)
	if err != nil {
		return nil, err
	}
	return taskmod.NewControlBinding(task, principal.Owner, spec.Target, spec.Consumer, grant, time.Now())
}
func prepareCanvasSystemChannelSelection(s *Service, task *model.Task, normalized map[string]any, preparation *creationTaskPreparation, selection *tasks.PreparedTask) error {
	cfg, _ := normalized["config"].(map[string]any)
	task.ChannelModelID = preparation.ChannelModelID
	task.Model = strValue(cfg["model"])
	task.Provider = "managed"
	selection.ChannelID = preparation.ChannelID
	selection.ChannelUpdatedAt = preparation.ChannelUpdatedAt
	selection.ModelUpdatedAt = preparation.ModelUpdatedAt
	if selection.ChannelID != "" {
		return nil
	}
	channel, err := s.repo.SystemChannel(strValue(cfg["channelId"]))
	if err != nil || !channel.Enabled || channel.Scope != model.ChannelScopeSystem {
		return InvalidModelSelection("所选渠道已停用")
	}
	item, err := s.repo.ChannelModelByKey(channel.ID, strValue(cfg["model"]))
	if err != nil || !item.Enabled {
		return InvalidModelSelection("所选模型已停用")
	}
	task.ChannelModelID, task.Model, task.Provider = item.ID, item.ModelKey, "managed"
	selection.ChannelID, selection.ChannelUpdatedAt, selection.ModelUpdatedAt = channel.ID, channel.UpdatedAt, item.UpdatedAt
	return nil
}

func (d *canvasTaskSubmitter) Wake() { d.s.wakeTaskDispatcher() }
func strValue(v any) string          { s, _ := v.(string); return strings.TrimSpace(s) }
func unsafeCanvasTaskInput(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		for key, child := range x {
			switch strings.ToLower(key) {
			case "apikey", "secretkey", "authorization", "password", "headers", "baseurl", "agentrequests", "cloudagent", "agentrunid", "generationid", "approvalid":
				return true
			}
			if unsafeCanvasTaskInput(child) {
				return true
			}
		}
	case []any:
		for _, child := range x {
			if unsafeCanvasTaskInput(child) {
				return true
			}
		}
	}
	return false
}

func (s *Service) CanvasTaskOptions() tasks.ServiceOptions {
	options := tasks.ServiceOptions{PrepareStoryboardInput: prepareCanvasStoryboardInput, PrepareOutput: s.prepareCanvasTaskOutput, ValidateOutputs: func(ctx context.Context, tx *repository.Repository, owner string, count int, bytes int64) error {
		domain := platform.New(tx, s.coordinator, platformHost{svc: s})
		policy, err := domain.RuntimePolicy()
		if err != nil {
			return err
		}
		usage, err := tx.UserStorageUsage(owner)
		if err != nil {
			return err
		}
		if usage.AssetCount+int64(count) > policy.Resource.AssetCount {
			return QuotaExceeded("本地素材数量已达到上限，请清理或调整存储限制")
		}
		return validateStructuredStorageQuotaWithPolicy(usage, "asset", true, bytes, policy.Resource)
	}}
	options.MaterializerFactory = func(repo *repository.Repository, cs *canvascmd.Service, materializer tasks.MaterializerOptions) tasks.MaterializerPort {
		return canvasmaterializer.New(repo, cs, canvasmaterializer.Options{
			PrepareOutput: materializer.PrepareOutput, ValidateOutputs: materializer.ValidateOutputs,
		})
	}
	return options
}
func (s *Service) startCanvasMaterializer() {
	if s.canvasTasks == nil {
		return
	}
	s.runWorkerLoop(func(ctx context.Context) {
		_ = s.repo.RecoverCanvasMaterializationJobs()
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			_ = s.canvasTasks.DrainMaterializations(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}

var canvasPlatformSubmission = canvasdomain.PlatformSubmission

// GrantTaskTarget delegates to the one injected task control authority.
func (s *Service) GrantTaskTarget(ctx context.Context, principal identity.Principal, target taskmod.TargetRef) (identity.Grant, error) {
	if s == nil || s.taskControl == nil {
		return identity.Grant{}, errTaskControlUnavailable
	}
	return s.taskControl.GrantForTarget(ctx, principal, target)
}
