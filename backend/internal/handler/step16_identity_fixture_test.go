package handler

import (
	"context"
	"testing"
	"time"

	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/plugincenter"
	pluginapp "yingce/backend/internal/plugincenter/application"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/sms"
)

func hostSMS(svc *bootstrap.Host) *sms.Service {
	if svc == nil || svc.AuthApplication == nil {
		return nil
	}
	delivery, _ := svc.AuthApplication.SMSDelivery().(*sms.Service)
	return delivery
}

type step16NotificationIdentity struct{ identity *auth.Service }

func installStep16IdentityFixture(t *testing.T, repo *repository.Repository, svc *bootstrap.Host) {
	t.Helper()
	if repo == nil || svc == nil || svc.HostRepository() != repo {
		t.Fatal("identity fixture requires the configured host repository")
	}
	if svc.SettingsSecrets == nil {
		settings, err := secret.New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		svc.SettingsSecrets = settings
	}
	plugins := svc.PluginApplication
	if plugins == nil {
		runtime := svc.PluginRuntime()
		if runtime == nil {
			var err error
			runtime, err = plugincenter.New(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			svc.ConfigurePluginRuntime(runtime, nil)
		}
		var err error
		plugins, err = newStep16PluginApplication(repo, svc, runtime)
		if err != nil {
			t.Fatal(err)
		}
		svc.PluginApplication = plugins
	}
	if svc.AuthApplication != nil {
		if hostSMS(svc) == nil {
			t.Fatal("identity fixture requires the installed auth/SMS pair")
		}
		return
	}
	identity, _, err := newStep16IdentityRuntime(repo, svc, plugins)
	if err != nil {
		t.Fatal(err)
	}
	svc.AuthApplication = identity
}

var _ NotificationIdentityPort = step16NotificationIdentity{}
var _ auth.Host = step16AuthHost{}

func (h step16NotificationIdentity) CurrentUser(cookie string) (*model.User, error) {
	if h.identity == nil {
		return nil, secret.ErrUnavailable
	}
	return h.identity.CurrentUser(cookie)
}
func (h step16NotificationIdentity) RecordRejectedLogin(method string, ctx auth.LoginContext, status int) error {
	if h.identity == nil {
		return secret.ErrUnavailable
	}
	return h.identity.RecordRejectedLogin(method, ctx, status)
}
func (h step16NotificationIdentity) RequireAdmin(actor *model.User) error {
	if h.identity == nil {
		return secret.ErrUnavailable
	}
	return channeladmin.RequireAdmin(actor)
}

type step16AuthHost struct {
	svc *bootstrap.Host
}

func (h step16AuthHost) RequireAdmin(user *model.User) error {
	if h.svc == nil {
		return secret.ErrUnavailable
	}
	return h.svc.RequireAdmin(user)
}

func (h step16AuthHost) EncryptSecret(value string) (string, error) {
	if h.svc == nil {
		return "", secret.ErrUnavailable
	}
	return h.svc.EncryptSettingSecret(value)
}

func (h step16AuthHost) DecryptSecret(value string) (string, error) {
	if h.svc == nil {
		return "", secret.ErrUnavailable
	}
	return h.svc.DecryptSettingSecret(value)
}

func (h step16AuthHost) SettingsEncryptionKey() ([]byte, error) {
	if h.svc == nil {
		return nil, secret.ErrUnavailable
	}
	return h.svc.SettingsEncryptionKey()
}

func (h step16AuthHost) BrandName() string {
	if h.svc == nil {
		return auth.DefaultBrandName
	}
	if h.svc.AppearanceRuntime == nil {
		return auth.DefaultBrandName
	}
	return h.svc.AppearanceRuntime.BrandName()
}

func (h step16AuthHost) EnsureSignupBonus(userID string) error {
	if h.svc == nil || h.svc.BillingApplication == nil {
		return secret.ErrUnavailable
	}
	return h.svc.BillingApplication.EnsureSignupBonus(userID)
}

func (h step16AuthHost) BindReferral(inviteeID string, code string) {
	if h.svc != nil && h.svc.ReferralSupport != nil {
		h.svc.ReferralSupport.BindReferral(inviteeID, code)
	}
}

func (h step16AuthHost) RecordActivity(userID string, event string, count int) {
	if h.svc != nil && h.svc.AnalyticsApplication != nil {
		h.svc.AnalyticsApplication.RecordActivity(userID, event, count)
	}
}

func (h step16AuthHost) AllowRequest(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	if h.svc == nil {
		return false, secret.ErrUnavailable
	}
	return h.svc.Platform().AllowRequest(ctx, key, limit, window)
}

func (h step16AuthHost) RequestRetryAfter(ctx context.Context, key string, window time.Duration) time.Duration {
	if h.svc == nil {
		return 0
	}
	return h.svc.Platform().RequestRetryAfter(ctx, key, window)
}

func newStep16IdentityRuntime(repo *repository.Repository, svc *bootstrap.Host, plugins *pluginapp.Service) (*auth.Service, *sms.Service, error) {
	if repo == nil || svc == nil || plugins == nil {
		return nil, nil, secret.ErrUnavailable
	}
	host := step16AuthHost{svc: svc}
	delivery := sms.New(repo, host, func(id string) (bool, error) {
		raw, err := plugins.PluginsRaw()
		if err != nil {
			return false, err
		}
		items, err := step16DecodePluginViews(raw)
		if err != nil {
			return false, err
		}
		value, ok := plugincenter.RuntimePluginByID(items, id)
		if !ok || value.Status != "enabled" {
			return false, nil
		}
		state, err := plugins.PluginState(nil, id)
		return state.EffectiveEnabled, err
	})
	domain := auth.New(repo, host, nil)
	domain.SetSMSDelivery(delivery)
	return domain, delivery, nil
}
