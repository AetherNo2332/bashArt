package handler

import (
	"encoding/json"

	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/plugincenter"
	pluginapp "yingce/backend/internal/plugincenter/application"
	"yingce/backend/internal/repository"
)

type step16PluginStore struct{ *repository.Repository }

func (s step16PluginStore) EnabledPluginUserCounts() ([]pluginapp.UserCount, error) {
	values, err := s.Repository.EnabledPluginUserCounts()
	if err != nil {
		return nil, err
	}
	rows := make([]pluginapp.UserCount, 0, len(values))
	for id, n := range values {
		rows = append(rows, pluginapp.UserCount{PluginID: id, Count: n})
	}
	return rows, nil
}
func newStep16PluginApplication(repo *repository.Repository, svc *bootstrap.Host, runtime *plugincenter.Runtime) (*pluginapp.Service, error) {
	if repo == nil || svc == nil {
		return nil, pluginapp.ErrUnavailable
	}
	return pluginapp.New(pluginapp.Dependencies{Runtime: runtime, Store: step16PluginStore{repo}, RequireAdmin: svc.RequireAdmin,
		FeatureEnabled: func() (bool, error) { return svc.Platform().FeatureEnabled(platform.FeatureSystemPlugins) },
		InvalidateCatalog: func() {
			if svc.ModelRuntime != nil {
				svc.ModelRuntime.InvalidateRouteCatalog()
			}
		},
		SetPaymentRegistry: func(r *payment.Registry) {
			if svc.PaymentApplication != nil {
				svc.PaymentApplication.SetRegistry(r)
			}
		},
		AppendAudit: func(a *model.User, action, kind, id, summary string, raw json.RawMessage) error {
			return svc.AppendAdminAuditRaw(a, action, kind, id, summary, raw)
		}})
}

func step16DecodePluginViews(raw json.RawMessage) ([]plugincenter.PluginView, error) {
	var items []plugincenter.PluginView
	err := json.Unmarshal(raw, &items)
	return items, err
}
