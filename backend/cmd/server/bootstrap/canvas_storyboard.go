package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	canvasapp "yingce/backend/internal/canvas/application"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	tasks "yingce/backend/internal/task/canvasbinding"
)

type storyboardHost struct {
	*repository.Repository
	svc     *Host
	runtime *canvasRuntime
}

func (h storyboardHost) TaskPrincipal(user string) (identity.Principal, error) {
	return h.svc.TaskPrincipal(user)
}
func (h storyboardHost) SettingsEncryptionKey() ([]byte, error) {
	return h.svc.SettingsEncryptionKey()
}
func (h storyboardHost) WakeTaskDispatcher() { h.svc.WakeTaskDispatcher() }
func (h storyboardHost) ReadSnapshot(ctx context.Context, p identity.Principal, id string) (canvasapp.StoryboardSnapshot, error) {
	v, e := h.runtime.Commands.ReadSnapshot(ctx, p, id)
	if e != nil {
		return canvasapp.StoryboardSnapshot{}, e
	}
	raw, e := json.Marshal(v.Document)
	return canvasapp.StoryboardSnapshot{Document: raw, DocumentEpoch: v.DocumentEpoch, Revision: v.Revision}, e
}
func (h storyboardHost) PrepareCanvasTask(ctx context.Context, p identity.Principal, raw json.RawMessage, admission *cpapp.Admission) (tasks.PreparedTask, error) {
	var req tasks.TaskRequest
	if e := json.Unmarshal(raw, &req); e != nil {
		return tasks.PreparedTask{}, e
	}
	d := &canvasSubmitter{svc: h.svc, repo: h.Repository, admission: admission, enabled: func() bool { return h.runtime.Commands != nil }}
	return d.Prepare(ctx, p, req)
}
func (h storyboardHost) CanvasTaskBindingForOperation(user, canvas, epoch, actor, client, op string) (*model.CanvasTaskBinding, error) {
	v, e := h.Repository.CanvasTaskBindingForOperation(user, canvas, epoch, actor, client, op)
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return nil, canvasapp.ErrBindingNotFound
	}
	return v, e
}
func (h storyboardHost) SubmitStoryboard(ctx context.Context, plan *canvasapp.StoryboardSplitPlan) (tasks.TaskHandle, error) {
	return h.runtime.SubmitStoryboardInTx(ctx, h.Repository, plan)
}

type frozenStoryboard struct {
	runtime *canvasRuntime
	plan    *canvasapp.StoryboardSplitPlan
}

func (d frozenStoryboard) Prepare(_ context.Context, _ identity.Principal, req tasks.TaskRequest) (tasks.PreparedTask, error) {
	if req.Prompt != d.plan.Prepared.Task.Prompt {
		return tasks.PreparedTask{}, cpapp.CreationConflict("拆镜上下文已变化，请重新确认费用")
	}
	return d.plan.Prepared, nil
}
func (d frozenStoryboard) Commit(ctx context.Context, tx *repository.Repository, prepared tasks.PreparedTask) error {
	var input struct {
		Config struct {
			ChannelID string `json:"channelId"`
			Model     string `json:"model"`
		} `json:"config"`
	}
	_ = json.Unmarshal([]byte(prepared.Task.InputJSON), &input)
	got, e := tx.CreationPriceSignature(&prepared.Task, input.Config.ChannelID, input.Config.Model)
	if e != nil {
		return e
	}
	if got != d.plan.Signature {
		return cpapp.CreationConflict("模型或价格配置已更新，请重新确认")
	}
	return d.runtime.Submitter.Commit(ctx, tx, prepared)
}
func (d frozenStoryboard) Wake() {}
func (r *canvasRuntime) SubmitStoryboardInTx(ctx context.Context, repo *repository.Repository, plan *canvasapp.StoryboardSplitPlan) (tasks.TaskHandle, error) {
	if r == nil || repo == nil || plan == nil {
		return tasks.TaskHandle{}, canvasapp.ErrUnavailable
	}
	cs, e := strictCanvasCommands(repo, r.svc)
	if e != nil {
		return tasks.TaskHandle{}, e
	}
	ts := tasks.NewService(repo, cs, frozenStoryboard{r, plan}, r.Options)
	var request tasks.SubmitRequest
	if e = json.Unmarshal(plan.Submission, &request); e != nil {
		return tasks.TaskHandle{}, e
	}
	return ts.Submit(ctx, plan.Principal, request)
}
