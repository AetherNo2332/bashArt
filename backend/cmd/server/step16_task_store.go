package main

import (
	"context"
	"encoding/json"
	"errors"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	taskapp "yingce/backend/internal/task/application"
)

type step16TaskStore struct {
	*repository.Repository
	svc   *service.Service
	media func() *taskapp.MediaRuntime
}
type step16TaskTx struct{ repo *repository.Repository }

func (t step16TaskTx) CreateControlBinding(b *model.TaskControlBinding) error {
	if t.repo == nil {
		return taskapp.ErrUnavailable
	}
	return t.repo.CreateTaskControlBinding(b)
}
func (s step16TaskStore) UserStorageUsage(user string) (taskapp.StorageUsage, error) {
	v, e := s.Repository.UserStorageUsage(user)
	return taskapp.StorageUsage{AssetCount: v.AssetCount, AssetBytes: v.AssetBytes, CanvasCount: v.CanvasCount, CanvasBytes: v.CanvasBytes, TaskCount: v.TaskCount, TaskBytes: v.TaskBytes}, e
}
func (s step16TaskStore) CreateAdmittedTask(t *model.Task, o *model.BillingOrder, limit int, effect taskapp.TaskCreatedEffect, record *model.PlatformSubmission) error {
	var records []*model.PlatformSubmission
	if record != nil {
		records = append(records, record)
	}
	return s.createAdmittedTask(t, o, limit, effect, records...)
}
func (s step16TaskStore) createAdmittedTask(t *model.Task, o *model.BillingOrder, limit int, effect taskapp.TaskCreatedEffect, records ...*model.PlatformSubmission) error {
	if s.Repository == nil || t == nil {
		return taskapp.ErrUnavailable
	}
	var hook repository.TaskCreateHook
	if effect != nil {
		hook = func(tx *repository.Repository, t *model.Task) error {
			return effect(context.Background(), step16TaskTx{tx}, t)
		}
	}
	if o != nil {
		return s.Repository.CreateTaskWithCreditReservationAndHook(t, o, limit, hook, records...)
	}
	return s.Repository.CreateTaskWithActiveLimitAndHook(t, limit, hook, records...)
}
func (s step16TaskStore) ChannelModelState(channel, key string) (json.RawMessage, error) {
	m, err := s.Repository.ChannelModelByKey(channel, key)
	if err != nil {
		return nil, err
	}
	return step16EncodeChannelModel(*m)
}
func step16EncodeChannelModel(m model.ChannelModel) (json.RawMessage, error) {
	w := logicalmodel.StateChannelWire{Record: m, CapabilityJSON: m.CapabilityConfigJSON, Deleted: m.DeletedAt.Valid, DeletedAt: m.DeletedAt.Time}
	if m.PriceTiers != nil {
		w.Tiers = make([]logicalmodel.StateTierWire, len(m.PriceTiers))
		for i, t := range m.PriceTiers {
			w.Tiers[i] = logicalmodel.StateTierWire{Record: t, SelectorJSON: t.SelectorJSON, Cost: t.CostPricing, Deleted: t.DeletedAt.Valid, DeletedAt: t.DeletedAt.Time}
		}
	}
	return json.Marshal(w)
}

type step16CompletionTx struct {
	project *projectapp.Runtime
	repo    *repository.Repository
	svc     *service.Service
	media   *taskapp.MediaRuntime
}

func (t step16CompletionTx) FinalizeProjectImage(value model.Task, raw json.RawMessage) (json.RawMessage, error) {
	if t.project == nil || t.repo == nil {
		return nil, taskapp.ErrUnavailable
	}
	v, e := t.project.FinalizeProjectAssetImageTask(value, raw)
	return v.Result, e
}
func (t step16CompletionTx) RegisterRecoveredOutputs(value model.Task) error {
	if t.project == nil || t.repo == nil || t.svc == nil || t.media == nil {
		return taskapp.ErrUnavailable
	}
	if err := t.project.RegisterTaskOutputFromTask(value); err != nil {
		return err
	}
	return registerStep16RecoveredMedia(t.repo, t.svc, t.media, value)
}
func (s step16TaskStore) SaveCompletion(t *model.Task, expected model.TaskStatus, results []model.Result, register func(taskapp.CompletionTxPort) error) error {
	if s.Repository == nil || t == nil {
		return taskapp.ErrUnavailable
	}
	var hook func(*repository.Repository) error
	if register != nil {
		hook = func(tx *repository.Repository) error {
			if tx == nil || s.svc == nil {
				return taskapp.ErrUnavailable
			}
			if s.svc.ResourceWriterForStore == nil || s.svc.ProjectWriterForStore == nil {
				return errors.New("task transaction writers are not configured")
			}
			resources, err := s.svc.ResourceWriterForStore(tx)
			if err != nil {
				return err
			}
			if resources == nil {
				return errors.New("task resource transaction writer is unavailable")
			}
			projects, err := s.svc.ProjectWriterForStore(tx)
			if err != nil {
				return err
			}
			if projects == nil {
				return errors.New("task project transaction writer is unavailable")
			}
			// Visual-only completion needs scoped writers, but no media checkpoint owner.
			var media *taskapp.MediaRuntime
			if t.MediaRecoveryJSON != "" {
				if s.media == nil {
					return taskapp.ErrMediaUnavailable
				}
				media = s.media()
				if media == nil {
					return taskapp.ErrMediaUnavailable
				}
			}
			// Only checkpoint decoding uses the shared media owner; every persistence
			// access in registration is the supplied tx, including project linking.
			return register(step16CompletionTx{project: projects, repo: tx, svc: s.svc, media: media})
		}
	}
	return s.Repository.SaveTaskCompletionWithRegistration(t, expected, results, hook)
}

// TaskEffect adapts a trusted legacy effect without exposing its repository to
// the domain. The concrete transaction is checked and never replaced by root.
func step16TaskEffect(hook repository.TaskCreateHook) taskapp.TaskCreatedEffect {
	if hook == nil {
		return nil
	}
	return func(_ context.Context, port taskapp.StoreTxPort, t *model.Task) error {
		tx, ok := port.(step16TaskTx)
		if !ok || tx.repo == nil {
			return taskapp.ErrUnavailable
		}
		return hook(tx.repo, t)
	}
}
