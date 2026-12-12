package bootstrap

import (
	"encoding/json"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/plugincenter"
	pluginapp "yingce/backend/internal/plugincenter/application"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

func withPluginRuntimeTestState(svc *Host, runtime *plugincenter.Runtime) *Host {
	if svc != nil {
		if svc.PluginState == nil {
			svc.PluginState = plugincenter.NewRuntimeState()
		}
		svc.PluginState.Set(runtime, nil)
	}
	return svc
}

type legacyFixtureStep16PluginStore struct{ *repository.Repository }

func (s legacyFixtureStep16PluginStore) EnabledPluginUserCounts() ([]pluginapp.UserCount, error) {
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
func legacyFixtureNewStep16PluginApplication(repo *repository.Repository, svc *Host, runtime *plugincenter.Runtime) (*pluginapp.Service, error) {
	if repo == nil || svc == nil {
		return nil, pluginapp.ErrUnavailable
	}
	return pluginapp.New(pluginapp.Dependencies{Runtime: runtime, Store: legacyFixtureStep16PluginStore{repo}, RequireAdmin: svc.RequireAdmin,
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

func legacyFixtureStep16DecodePluginViews(raw json.RawMessage) ([]plugincenter.PluginView, error) {
	var items []plugincenter.PluginView
	err := json.Unmarshal(raw, &items)
	return items, err
}

func (s *Host) PluginsForUser(actor *model.User) ([]plugincenter.PluginView, error) {
	if s == nil || s.PluginApplication == nil {
		return nil, pluginapp.ErrUnavailable
	}
	raw, err := s.PluginApplication.PluginsForUserRaw(actor)
	if err != nil {
		return nil, err
	}
	return legacyFixtureStep16DecodePluginViews(raw)
}

func injectStep16PluginTestRuntime(t *testing.T, s *Host) *Host {
	t.Helper()
	runtime, err := legacyFixtureNewStep16PluginApplication(s.repo, s, s.PluginState.Runtime())
	if err != nil {
		t.Fatal(err)
	}
	s.PluginApplication = runtime
	injectWorkflowTestRuntime(t, s)
	return s
}
func (s *Host) ensurePaymentPluginLifecycle(next protocol.Manifest) error {
	if s.PluginApplication == nil {
		value, err := legacyFixtureNewStep16PluginApplication(s.repo, s, s.PluginState.Runtime())
		if err != nil {
			return err
		}
		s.PluginApplication = value
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	return s.PluginApplication.EnsurePaymentPluginLifecycleRaw(raw)
}
func (s *Host) ensurePaymentPluginCanBeRemoved(id string) error {
	if s.PluginApplication == nil {
		value, err := legacyFixtureNewStep16PluginApplication(s.repo, s, s.PluginState.Runtime())
		if err != nil {
			return err
		}
		s.PluginApplication = value
	}
	return s.PluginApplication.EnsurePaymentPluginCanBeRemoved(id)
}

type step16CatalogTestReader struct{ runtime *plugincenter.Runtime }

func (s step16CatalogTestReader) Plugins() []plugincenter.PluginView { return s.runtime.List() }
func (s step16CatalogTestReader) ProtocolRegistry() *protocol.Registry {
	return s.runtime.RegistrySnapshot()
}
func (s *Host) PluginProviderCatalog(scope, capability string, include bool) []plugincenter.ProviderCatalogItem {
	return plugincenter.ProviderCatalog(step16CatalogTestReader{s.PluginState.Runtime()}, scope, capability, include)
}
func (s *Host) InstallPlugin(data []byte, name string) (plugincenter.PluginView, error) {
	if s.PluginApplication == nil {
		value, err := legacyFixtureNewStep16PluginApplication(s.repo, s, s.PluginState.Runtime())
		if err != nil {
			return plugincenter.PluginView{}, err
		}
		s.PluginApplication = value
	}
	raw, err := s.PluginApplication.InstallPluginRaw(data, name)
	if err != nil {
		return plugincenter.PluginView{}, err
	}
	var value plugincenter.PluginView
	err = json.Unmarshal(raw, &value)
	return value, err
}

func step16PluginStateTestService(t *testing.T, runtime *plugincenter.Runtime) *Host {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+newID()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.PluginPlatformState{}, &model.UserPluginState{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	return injectStep16PluginTestRuntime(t, withPluginRuntimeTestState(&Host{repo: repository.New(db)}, runtime))
}
