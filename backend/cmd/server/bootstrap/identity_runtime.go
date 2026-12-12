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

// authPorts binds the auth capability to composition owners through typed
// function fields, so the capability never holds the bootstrap Host.
type authPorts struct {
	requireAdmin      func(*model.User) error
	encrypt           func(string) (string, error)
	decrypt           func(string) (string, error)
	encryptionKey     func() ([]byte, error)
	brandName         func() string
	ensureSignupBonus func(string) error
	bindReferral      func(string, string)
	recordActivity    func(string, string, int)
	allowRequest      func(context.Context, string, int, time.Duration) (bool, error)
	retryAfter        func(context.Context, string, time.Duration) time.Duration
}

var _ auth.Host = authPorts{}

func (p authPorts) RequireAdmin(user *model.User) error {
	if p.requireAdmin == nil {
		return secret.ErrUnavailable
	}
	return p.requireAdmin(user)
}

func (p authPorts) EncryptSecret(value string) (string, error) {
	if p.encrypt == nil {
		return "", secret.ErrUnavailable
	}
	return p.encrypt(value)
}

func (p authPorts) DecryptSecret(value string) (string, error) {
	if p.decrypt == nil {
		return "", secret.ErrUnavailable
	}
	return p.decrypt(value)
}

func (p authPorts) SettingsEncryptionKey() ([]byte, error) {
	if p.encryptionKey == nil {
		return nil, secret.ErrUnavailable
	}
	return p.encryptionKey()
}

func (p authPorts) BrandName() string {
	if p.brandName == nil {
		return auth.DefaultBrandName
	}
	return p.brandName()
}

func (p authPorts) EnsureSignupBonus(userID string) error {
	if p.ensureSignupBonus == nil {
		return secret.ErrUnavailable
	}
	return p.ensureSignupBonus(userID)
}

func (p authPorts) BindReferral(inviteeID, code string) {
	if p.bindReferral != nil {
		p.bindReferral(inviteeID, code)
	}
}

func (p authPorts) RecordActivity(userID, event string, count int) {
	if p.recordActivity != nil {
		p.recordActivity(userID, event, count)
	}
}

func (p authPorts) AllowRequest(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	if p.allowRequest == nil {
		return false, secret.ErrUnavailable
	}
	return p.allowRequest(ctx, key, limit, window)
}

func (p authPorts) RequestRetryAfter(ctx context.Context, key string, window time.Duration) time.Duration {
	if p.retryAfter == nil {
		return 0
	}
	return p.retryAfter(ctx, key, window)
}

func newIdentityRuntime(repo *repository.Repository, svc *Host, plugins *pluginapp.Service) (*auth.Service, *sms.Service, error) {
	if repo == nil || svc == nil || plugins == nil {
		return nil, nil, secret.ErrUnavailable
	}
	// Appearance, billing, referral and analytics are installed after this
	// composition step; the port resolves those owners when auth calls them.
	platformService := svc.Platform()
	ports := authPorts{
		requireAdmin:  svc.RequireAdmin,
		encrypt:       svc.EncryptSettingSecret,
		decrypt:       svc.DecryptSettingSecret,
		encryptionKey: svc.SettingsEncryptionKey,
		brandName: func() string {
			if svc.AppearanceRuntime == nil {
				return auth.DefaultBrandName
			}
			return svc.AppearanceRuntime.BrandName()
		},
		ensureSignupBonus: func(userID string) error {
			if svc.BillingApplication == nil {
				return secret.ErrUnavailable
			}
			return svc.BillingApplication.EnsureSignupBonus(userID)
		},
		bindReferral: func(inviteeID, code string) {
			if svc.ReferralSupport != nil {
				svc.ReferralSupport.BindReferral(inviteeID, code)
			}
		},
		recordActivity: func(userID, event string, count int) {
			if svc.AnalyticsApplication != nil {
				svc.AnalyticsApplication.RecordActivity(userID, event, count)
			}
		},
		allowRequest: platformService.AllowRequest,
		retryAfter:   platformService.RequestRetryAfter,
	}
	delivery := sms.New(repo, ports, func(id string) (bool, error) {
		raw, err := plugins.PluginsRaw()
		if err != nil {
			return false, err
		}
		items, err := plugincenter.DecodePluginViews(raw)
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
	domain := auth.New(repo, ports, nil)
	domain.SetSMSDelivery(delivery)
	return domain, delivery, nil
}
