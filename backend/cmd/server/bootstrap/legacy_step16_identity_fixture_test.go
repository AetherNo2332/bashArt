package bootstrap

import (
	"context"
	"time"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
	"yingce/backend/internal/plugincenter"
	pluginapp "yingce/backend/internal/plugincenter/application"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/sms"
)

type legacyFixtureStep16AuthHost struct {
	svc *Host
}

func (h legacyFixtureStep16AuthHost) RequireAdmin(user *model.User) error {
	if h.svc == nil {
		return secret.ErrUnavailable
	}
	return h.svc.RequireAdmin(user)
}

func (h legacyFixtureStep16AuthHost) EncryptSecret(value string) (string, error) {
	if h.svc == nil {
		return "", secret.ErrUnavailable
	}
	return h.svc.EncryptSettingSecret(value)
}

func (h legacyFixtureStep16AuthHost) DecryptSecret(value string) (string, error) {
	if h.svc == nil {
		return "", secret.ErrUnavailable
	}
	return h.svc.DecryptSettingSecret(value)
}

func (h legacyFixtureStep16AuthHost) SettingsEncryptionKey() ([]byte, error) {
	if h.svc == nil {
		return nil, secret.ErrUnavailable
	}
	return h.svc.SettingsEncryptionKey()
}

func (h legacyFixtureStep16AuthHost) BrandName() string {
	if h.svc == nil {
		return auth.DefaultBrandName
	}
	if h.svc.AppearanceRuntime == nil {
		return auth.DefaultBrandName
	}
	return h.svc.AppearanceRuntime.BrandName()
}

func (h legacyFixtureStep16AuthHost) EnsureSignupBonus(userID string) error {
	if h.svc == nil || h.svc.BillingApplication == nil {
		return secret.ErrUnavailable
	}
	return h.svc.BillingApplication.EnsureSignupBonus(userID)
}

func (h legacyFixtureStep16AuthHost) BindReferral(inviteeID string, code string) {
	if h.svc != nil && h.svc.ReferralSupport != nil {
		h.svc.ReferralSupport.BindReferral(inviteeID, code)
	}
}

func (h legacyFixtureStep16AuthHost) RecordActivity(userID string, event string, count int) {
	if h.svc != nil && h.svc.AnalyticsApplication != nil {
		h.svc.AnalyticsApplication.RecordActivity(userID, event, count)
	}
}

func (h legacyFixtureStep16AuthHost) AllowRequest(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	if h.svc == nil {
		return false, secret.ErrUnavailable
	}
	return h.svc.Platform().AllowRequest(ctx, key, limit, window)
}

func (h legacyFixtureStep16AuthHost) RequestRetryAfter(ctx context.Context, key string, window time.Duration) time.Duration {
	if h.svc == nil {
		return 0
	}
	return h.svc.Platform().RequestRetryAfter(ctx, key, window)
}

func legacyFixtureNewStep16IdentityRuntime(repo *repository.Repository, svc *Host, plugins *pluginapp.Service) (*auth.Service, *sms.Service, error) {
	if repo == nil || svc == nil || plugins == nil {
		return nil, nil, secret.ErrUnavailable
	}
	host := legacyFixtureStep16AuthHost{svc: svc}
	delivery := sms.New(repo, host, func(id string) (bool, error) {
		raw, err := plugins.PluginsRaw()
		if err != nil {
			return false, err
		}
		items, err := legacyFixtureStep16DecodePluginViews(raw)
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

type legacyAuthHost = legacyFixtureStep16AuthHost
