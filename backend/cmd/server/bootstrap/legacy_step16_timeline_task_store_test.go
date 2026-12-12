package bootstrap

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

type step16TimelineTaskStore struct {
	*repository.Repository
	svc   *Host
	media func() *taskapp.MediaRuntime
}
type step16TimelineTaskTx struct{ repo *repository.Repository }

func (t step16TimelineTaskTx) CreateControlBinding(b *model.TaskControlBinding) error {
	return t.repo.CreateTaskControlBinding(b)
}
func (s step16TimelineTaskStore) UserStorageUsage(user string) (taskapp.StorageUsage, error) {
	v, e := s.Repository.UserStorageUsage(user)
	return taskapp.StorageUsage{AssetCount: v.AssetCount, AssetBytes: v.AssetBytes, CanvasCount: v.CanvasCount, CanvasBytes: v.CanvasBytes, TaskCount: v.TaskCount, TaskBytes: v.TaskBytes}, e
}
func (s step16TimelineTaskStore) CreateAdmittedTask(t *model.Task, o *model.BillingOrder, limit int, effect taskapp.TaskCreatedEffect, record *model.PlatformSubmission) error {
	var hook repository.TaskCreateHook
	if effect != nil {
		hook = func(tx *repository.Repository, t *model.Task) error {
			return effect(context.Background(), step16TimelineTaskTx{tx}, t)
		}
	}
	var records []*model.PlatformSubmission
	if record != nil {
		records = append(records, record)
	}
	if o != nil {
		return s.Repository.CreateTaskWithCreditReservationAndHook(t, o, limit, hook, records...)
	}
	return s.Repository.CreateTaskWithActiveLimitAndHook(t, limit, hook, records...)
}
func (s step16TimelineTaskStore) ChannelModelState(channel, key string) (json.RawMessage, error) {
	m, err := s.Repository.ChannelModelByKey(channel, key)
	if err != nil {
		return nil, err
	}
	return legacyFixtureStep16EncodeChannelModel(*m)
}
func legacyFixtureStep16EncodeChannelModel(m model.ChannelModel) (json.RawMessage, error) {
	w := logicalmodel.StateChannelWire{Record: m, CapabilityJSON: m.CapabilityConfigJSON, Deleted: m.DeletedAt.Valid, DeletedAt: m.DeletedAt.Time}
	if m.PriceTiers != nil {
		w.Tiers = make([]logicalmodel.StateTierWire, len(m.PriceTiers))
		for i, t := range m.PriceTiers {
			w.Tiers[i] = logicalmodel.StateTierWire{Record: t, SelectorJSON: t.SelectorJSON, Cost: t.CostPricing, Deleted: t.DeletedAt.Valid, DeletedAt: t.DeletedAt.Time}
		}
	}
	return json.Marshal(w)
}
func (s step16TimelineTaskStore) SaveCompletion(t *model.Task, expected model.TaskStatus, results []model.Result, register func(taskapp.CompletionTxPort) error) error {
	if register != nil {
		return taskapp.ErrUnavailable
	}
	return s.Repository.SaveTaskCompletion(t, expected, results)
}

// TaskEffect adapts a trusted legacy effect without exposing its repository to
// the domain. The concrete transaction is checked and never replaced by root.
func step16TimelineTaskEffect(hook repository.TaskCreateHook) taskapp.TaskCreatedEffect {
	if hook == nil {
		return nil
	}
	return func(_ context.Context, port taskapp.StoreTxPort, t *model.Task) error {
		tx, ok := port.(step16TimelineTaskTx)
		if !ok || tx.repo == nil {
			return taskapp.ErrUnavailable
		}
		return hook(tx.repo, t)
	}
}
