package application

import (
	"context"
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

func (r *Runtime) SubmitTask(userID string, intent TaskIntent, a SubmissionAuthority) (*model.Task, error) {
	if r == nil {
		return nil, ErrUnavailable
	}
	key, err := r.SubmissionKey(intent)
	if err != nil {
		return nil, err
	}
	return r.submitResolved(userID, intent, a, key)
}
func (r *Runtime) submitResolved(userID string, intent TaskIntent, a SubmissionAuthority, key string) (*model.Task, error) {
	// Check before invoking the idempotency owner: replay may skip preparation.
	if r.effects.Draining() {
		return nil, &kernel.AppError{Status: 503, Code: 503, Message: "服务正在维护，暂不接受新的生成任务", Retryable: true}
	}
	input, err := decodeObject(intent.Input)
	if err != nil {
		return nil, err
	}
	if a.Admission == nil && (strings.HasPrefix(intent.Operation, "cloud_agent") || input["cloudAgent"] != nil) {
		return nil, kernel.BadAuthRequest("Agent 任务必须通过 Agent 接口创建")
	}
	fingerprint, err := r.SubmissionFingerprint(intent)
	if err != nil {
		return nil, err
	}
	metadata, _ := input["metadata"].(map[string]any)
	return r.effects.SubmitResolved(ResolvedSubmission{UserID: userID, Key: key, Fingerprint: fingerprint, ObjectID: stringValue(metadata["nodeId"]), Intent: intent,
		Prepare: func() (PreparedTask, error) { return r.PrepareTask(userID, intent, a) },
		Commit: func(t *model.Task, o *model.BillingOrder, s *model.PlatformSubmission) error {
			return r.CommitTask(t, o, s, a)
		},
	})
}

// CommitTask receives protected input from the creation owner. It owns the same
// admission quota and control effect for ordinary and private-authority calls.
func (r *Runtime) CommitTask(t *model.Task, order *model.BillingOrder, record *model.PlatformSubmission, a SubmissionAuthority) error {
	if r == nil || t == nil {
		return ErrUnavailable
	}
	effect, err := r.resolvedEffect(t, a)
	if err != nil {
		return err
	}
	if order != nil {
		t.BillingOrderID = order.ID
	}
	policy, err := r.effects.Policy(context.Background())
	if err != nil {
		return err
	}
	if err := r.createWithinQuota(t, order, policy, effect, record, a.CallerHoldsStorageMu); err != nil {
		if mapped, rejected := r.effects.MapCreateError(err, policy.ActiveTaskLimit); rejected {
			return mapped
		}
		return err
	}
	r.recordCreation(t)
	return nil
}
func (r *Runtime) resolvedEffect(t *model.Task, a SubmissionAuthority) (TaskCreatedEffect, error) {
	effect := a.AfterTaskCreate
	if effect == nil {
		var err error
		effect, err = r.effects.DefaultPlatformEffect(t)
		if err != nil {
			return nil, err
		}
	}
	if a.Control == nil {
		return effect, nil
	}
	if replayNil(r.grants) {
		return nil, errors.New("canvas task control: grantor is not configured")
	}
	principal, err := r.grants.TaskPrincipal(t.UserID)
	if err != nil {
		return nil, err
	}
	grant, err := r.grants.GrantForTarget(context.Background(), principal, a.Control.Target)
	if err != nil {
		return nil, err
	}
	binding, err := taskmod.NewControlBinding(t, principal.Owner, a.Control.Target, a.Control.Consumer, grant, time.Now())
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx StoreTxPort, created *model.Task) error {
		if replayNil(tx) {
			return ErrUnavailable
		}
		if effect != nil {
			if err := effect(ctx, tx, created); err != nil {
				return err
			}
		}
		return tx.CreateControlBinding(binding)
	}, nil
}
func CanvasControl(id string) *Control {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	return &Control{Target: taskmod.TargetRef{Kind: "canvas", ID: id}, Consumer: "canvas"}
}
