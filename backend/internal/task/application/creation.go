package application

import (
	"context"
	"encoding/json"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

func (r *Runtime) CreateTask(userID string, intent TaskIntent, authority SubmissionAuthority) (*model.Task, error) {
	if r == nil {
		return nil, ErrUnavailable
	}
	if authority.Preparation == nil && authority.Admission == nil {
		key, err := r.SubmissionKey(intent)
		if err != nil {
			return nil, err
		}
		if key != "" {
			return r.submitResolved(userID, intent, authority, key)
		}
	}
	return r.createTask(userID, intent, authority)
}
func (r *Runtime) PrepareTask(userID string, intent TaskIntent, authority SubmissionAuthority) (PreparedTask, error) {
	preparation := &Preparation{}
	if authority.Preparation != nil {
		preparation.PinnedRoute = authority.Preparation.PinnedRoute
	}
	authority.Preparation = preparation
	value, err := r.createTask(userID, intent, authority)
	if err != nil {
		return PreparedTask{}, err
	}
	return PreparedTask{Task: value, Preparation: *preparation}, nil
}
func (r *Runtime) createTask(userID string, req TaskIntent, authority SubmissionAuthority) (*model.Task, error) {
	if r == nil {
		return nil, ErrUnavailable
	}
	input, err := decodeObject(req.Input)
	if err != nil {
		return nil, err
	}
	if authority.Admission == nil && (strings.HasPrefix(req.Operation, "cloud_agent") || input["cloudAgent"] != nil) {
		return nil, kernel.BadAuthRequest("Agent 任务必须通过 Agent 接口创建")
	}
	if r.effects.Draining() {
		return nil, &kernel.AppError{Status: 503, Code: 503, Message: "服务正在维护，暂不接受新的生成任务", Retryable: true}
	}
	host := creationHost{runtime: r, intent: req, authority: authority}
	prepared, err := taskmod.NewCreator(host).Preflight(userID, taskmod.PreflightRequest{ProjectID: req.ProjectID, Type: req.Type, Operation: req.Operation, Prompt: req.Prompt, Input: input, WorkbenchKind: authority.WorkbenchKind})
	if err != nil {
		return nil, ruleError(err)
	}
	if prepared.TextReplay {
		return r.createReplayTask(userID, req, authority, prepared.Input)
	}
	value := newAdmittedTask(r.effects.NewID(), userID, req, authority, prepared)
	raw, err := json.Marshal(prepared.Input)
	if err != nil {
		return nil, err
	}
	order, err := r.models.TaskBillingOrderRaw(userID, value, raw)
	if err != nil {
		return nil, err
	}
	if err := applyAdmissionCeiling(value, order, authority.Admission); err != nil {
		return nil, err
	}
	if authority.Preparation != nil {
		taskmod.EnsureInputClientOperationID(prepared.Input, req.ClientOperationID)
		raw, err = json.Marshal(prepared.Input)
		if err != nil {
			return nil, err
		}
		value.InputJSON = string(raw)
		authority.Preparation.Order = order
		return value, nil
	}
	return r.persistTask(userID, req, authority, value, prepared.Input, order)
}
func newAdmittedTask(id, userID string, req TaskIntent, a SubmissionAuthority, p taskmod.PreflightResult) *model.Task {
	t := &model.Task{ID: id, UserID: userID, TraceID: req.TraceID, RequestID: req.RequestID, ProjectID: req.ProjectID, Type: strings.TrimSpace(req.Type), WorkbenchKind: p.WorkbenchKind, Status: model.TaskStatusQueued, Stage: "等待队列调度", Progress: 5, Prompt: p.Prompt, Operation: req.Operation, Provider: req.Provider, Model: req.Model}
	if a.Admission != nil {
		v := a.Admission
		t.ID = v.ID
		t.AgentRunID = v.AgentRunID
		t.GenerationID = v.GenerationID
		t.ApprovalID = v.ApprovalID
		if v.Status != "" {
			t.Status = v.Status
		}
		if strings.TrimSpace(v.Stage) != "" {
			t.Stage = v.Stage
		}
	}
	if v := p.Routing; v != nil {
		t.LogicalModelID = v.LogicalModelID
		t.LogicalModelRevisionID = v.LogicalModelRevisionID
		t.RouteID = v.RouteID
		t.ChannelModelID = v.ChannelModelID
		t.RouteRun = v.Run
		t.Model = v.Code
		t.Provider = v.Provider
	}
	return t
}
func applyAdmissionCeiling(t *model.Task, order *model.BillingOrder, a *Admission) error {
	if a == nil || order == nil {
		return nil
	}
	if order.AmountMicrocredits > a.MaxCharge {
		return kernel.BadAuthRequest("模型调用报价超过本轮 Agent 积分上限，尚未创建任务或扣费")
	}
	switch order.BillingMode {
	case "fixed_request", "per_second", "token":
		order.ChargeLimitSet = true
		order.ChargeLimitMicrocredits = order.AmountMicrocredits
		t.AuthorizedChargeMicrocredits = order.AmountMicrocredits
	default:
		return kernel.BadAuthRequest("Agent 暂不支持当前模型计费方式")
	}
	return nil
}
func (r *Runtime) persistTask(userID string, req TaskIntent, a SubmissionAuthority, t *model.Task, input map[string]any, order *model.BillingOrder) (*model.Task, error) {
	policy, err := r.effects.Policy(context.Background())
	if err != nil {
		return nil, err
	}
	if a.AfterTaskCreate == nil {
		raw, err := json.Marshal(input)
		if err != nil {
			return nil, err
		}
		a.AfterTaskCreate, err = r.effects.DefaultCreateEffect(userID, t.ProjectID, raw)
		if err != nil {
			return nil, err
		}
	}
	taskmod.EnsureInputClientOperationID(input, req.ClientOperationID)
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	raw, err = r.effects.ProtectSecrets(raw)
	if err != nil {
		return nil, err
	}
	t.InputJSON = string(raw)
	if order != nil {
		t.BillingOrderID = order.ID
	}
	if err := r.createWithinQuota(t, order, policy, a.AfterTaskCreate, nil, false); err != nil {
		if mapped, rejected := r.effects.MapCreateError(err, policy.ActiveTaskLimit); rejected {
			return nil, mapped
		}
		if a.Admission != nil {
			if existing := r.effects.AdmissionTask(userID, *a.Admission); existing != nil {
				return publicTask(*existing), nil
			}
		}
		return nil, err
	}
	r.recordCreation(t)
	return publicTask(*t), nil
}
func (r *Runtime) recordCreation(t *model.Task) {
	r.effects.RecordActivity(t.UserID, "task", 1)
	message := "任务已进入队列"
	if t.Status == model.TaskStatusTextReplay {
		message = "文本持久化任务已创建（前端自管）"
	} else {
		switch t.Type {
		case model.TaskTypeTimelineTranscription:
			message = "字幕转写任务已进入队列"
		case model.TaskTypeTimelineRender:
			message = "时间线渲染任务已进入队列"
		}
	}
	_ = r.effects.Log(t.UserID, t.ID, "info", message, "")
}
func publicTask(t model.Task) *model.Task { value := taskmod.PublicTask(t); return &value }
