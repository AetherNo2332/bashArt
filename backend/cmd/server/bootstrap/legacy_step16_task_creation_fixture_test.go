package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

// Test adapters retain the same owner APIs and complete state wire as cmd.
type legacyFixtureStep16CreationTasks struct{ svc *Host }

func (a legacyFixtureStep16CreationTasks) PrepareCreationTask(user string, req cpapp.TaskRequest, admission *cpapp.Admission, canvas string) (cpapp.PreparedTask, error) {
	if a.svc == nil || a.svc.TaskApplication == nil {
		return cpapp.PreparedTask{}, taskapp.ErrUnavailable
	}
	authority := taskapp.SubmissionAuthority{WorkbenchKind: req.WorkbenchKind, Control: taskapp.CanvasControl(canvas)}
	if admission != nil {
		authority.Admission = &taskapp.Admission{ID: admission.ID, MaxCharge: admission.MaxCharge, AgentRunID: admission.AgentRunID, GenerationID: admission.GenerationID, ApprovalID: admission.ApprovalID, Status: admission.Status, Stage: admission.Stage}
	}
	p, err := a.svc.TaskApplication.PrepareTask(user, taskapp.TaskIntent{ProjectID: req.ProjectID, Type: req.Type, Operation: req.Operation, Prompt: req.Prompt, Provider: req.Provider, Model: req.Model, LogicalModelID: req.LogicalModelID, RouteKind: req.RouteKind, IdempotencyKey: req.IdempotencyKey, ClientOperationID: req.ClientOperationID, Input: req.Input, TraceID: req.TraceID, RequestID: req.RequestID}, authority)
	if err != nil {
		return cpapp.PreparedTask{}, err
	}
	return legacyFixtureStep16PreparedCreation(p)
}

func legacyFixtureStep16PreparedCreation(p taskapp.PreparedTask) (cpapp.PreparedTask, error) {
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

func (a legacyFixtureStep16CreationTasks) CommitCreationPlatformTask(t *model.Task, o *model.BillingOrder, s *model.PlatformSubmission, drama *model.DramaJob) error {
	if a.svc == nil || a.svc.TaskApplication == nil {
		return taskapp.ErrUnavailable
	}
	if drama != nil {
		if a.svc.DramaApplication == nil {
			return taskapp.ErrUnavailable
		}
		_, err := a.svc.DramaApplication.PersistJobTask(drama, t, o, s)
		return err
	}
	return a.svc.TaskApplication.CommitTask(t, o, s, taskapp.SubmissionAuthority{})
}

func legacyFixtureStep16ResolvedSubmission(svc *Host, req taskapp.ResolvedSubmission) (*model.Task, error) {
	if svc == nil || svc.CreationGeneration == nil || req.Prepare == nil || req.Commit == nil {
		return nil, taskapp.ErrUnavailable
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
			return legacyFixtureStep16PreparedCreation(p)
		},
		Commit: func(t *model.Task, o *model.BillingOrder, s *model.PlatformSubmission, d *model.DramaJob) error {
			if d != nil {
				return taskapp.ErrUnavailable
			}
			return req.Commit(t, o, s)
		},
	})
	return t, err
}

func legacyFixtureStep16PrepareEcommerceTask(s *Host, intent taskapp.TaskIntent, raw json.RawMessage) (json.RawMessage, error) {
	var input map[string]any
	if err := legacyFixtureDecodeStep16TaskWire(raw, &input); err != nil {
		return nil, err
	}
	metadata, _ := input["metadata"].(map[string]any)
	source, _ := metadata["source"].(string)
	stage, _ := metadata["stage"].(string)
	if source != "ecommerce-agent" || (stage != "planning" && stage != "creative-directions" && stage != "product-understanding") {
		return raw, nil
	}
	if s.EcommerceCreativeApplication == nil {
		return nil, taskapp.ErrUnavailable
	}
	setting, err := s.EcommerceCreativeApplication.EcommerceAgentSetting()
	if err != nil {
		return nil, err
	}
	ref, thinking := setting.VisionRef(), setting.VisionThinkingLevel
	if stage == "planning" {
		ref, thinking = setting.PlanningRef(), setting.ThinkingLevel
	}
	matches, err := ecommerceagent.TaskUsesModel(ref, intent.LogicalModelID, raw)
	if err != nil {
		return nil, err
	}
	if !matches {
		if stage == "planning" {
			return nil, kernel.InvalidModelSelection("电商 Agent 策划模型已由管理员更新，请刷新页面后重试")
		}
		return nil, kernel.InvalidModelSelection("电商 Agent 识图模型已由管理员更新，请刷新页面后重试")
	}
	options, _ := input["textOptions"].(map[string]any)
	if options == nil {
		options = map[string]any{}
	}
	options["thinkingLevel"] = kernel.DefaultString(strings.TrimSpace(thinking), "auto")
	input["textOptions"] = options
	return json.Marshal(input)
}

type step16TaskFixtureGrants struct{ svc *Host }

func (h step16TaskFixtureGrants) TaskPrincipal(user string) (identity.Principal, error) {
	return h.svc.TaskPrincipal(user)
}
func (h step16TaskFixtureGrants) GrantForTarget(ctx context.Context, p identity.Principal, t taskmod.TargetRef) (identity.Grant, error) {
	return h.svc.GrantTaskTarget(ctx, p, t)
}
