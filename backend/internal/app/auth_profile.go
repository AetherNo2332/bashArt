package app

import (
	"context"
	"time"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/sms"
)

const SessionCookieName = auth.SessionCookieName

// Shared account administration and portrait providers still use these helpers.
var (
	hashPassword         = auth.HashPassword
	normalizeUsername    = auth.NormalizeUsername
	normalizeEmail       = auth.NormalizeEmail
	normalizeDisplayName = auth.NormalizeDisplayName
	validateUsername     = auth.ValidateUsername
	validatePassword     = auth.ValidatePassword
	validateEmail        = auth.ValidateEmail
	hashToken            = auth.HashToken
	randomToken          = auth.RandomToken
)

type authHost struct {
	svc *Service
}

func (h authHost) RequireAdmin(user *model.User) error {
	if h.svc == nil {
		return nil
	}
	return h.svc.RequireAdmin(user)
}

func (h authHost) EncryptSecret(value string) (string, error) {
	if h.svc == nil {
		return "", secret.ErrUnavailable
	}
	return h.svc.encryptSettingSecret(value)
}

func (h authHost) DecryptSecret(value string) (string, error) {
	if h.svc == nil {
		return "", secret.ErrUnavailable
	}
	return h.svc.decryptSettingSecret(value)
}

func (h authHost) SettingsEncryptionKey() ([]byte, error) {
	if h.svc == nil {
		return nil, secret.ErrUnavailable
	}
	return h.svc.settingsEncryptionKey()
}

func (h authHost) BrandName() string {
	if h.svc == nil {
		return auth.DefaultBrandName
	}
	return h.svc.appearanceBrandName()
}

func (h authHost) EnsureSignupBonus(userID string) error {
	if h.svc == nil {
		return nil
	}
	return h.svc.BillingApplication.EnsureSignupBonus(userID)
}

func (h authHost) BindReferral(inviteeID string, code string) {
	if h.svc != nil {
		h.svc.ReferralSupport.BindReferral(inviteeID, code)
	}
}

func (h authHost) RecordActivity(userID string, event string, count int) {
	if h.svc != nil {
		h.svc.AnalyticsApplication.RecordActivity(userID, event, count)
	}
}

func (h authHost) AllowRequest(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	if h.svc == nil {
		return true, nil
	}
	return h.svc.Platform().AllowRequest(ctx, key, limit, window)
}

func (h authHost) RequestRetryAfter(ctx context.Context, key string, window time.Duration) time.Duration {
	if h.svc == nil {
		return 0
	}
	return h.svc.Platform().RequestRetryAfter(ctx, key, window)
}

func (s *Service) newSMSDomain() *sms.Service {
	return sms.New(s.repo, authHost{svc: s}, func(id string) (bool, error) {
		items := s.Plugins()
		runtime, exists := runtimePluginByID(items, id)
		if !exists || runtime.Status != "enabled" {
			return false, nil
		}
		state, err := s.pluginStateForUser(nil, id, items)
		return state.EffectiveEnabled, err
	})
}

// Auth exposes the authentication domain initialized with this app's host.
func (s *Service) Auth() *auth.Service {
	if s == nil {
		return auth.New(nil, nil, nil)
	}
	if s.auth != nil {
		return s.auth
	}
	domain := auth.New(s.repo, authHost{svc: s}, nil)
	domain.SetSMSDelivery(s.SMS())
	return domain
}

// SMS exposes the same delivery service used by the authentication domain.
func (s *Service) SMS() *sms.Service {
	if s.sms != nil {
		return s.sms
	}
	return s.newSMSDomain()
}

func (s *Service) CurrentUser(cookieValue string) (*model.User, error) {
	return s.Auth().CurrentUser(cookieValue)
}

// Finance settings and import routes still enter the auth domain through app.
func (s *Service) AdminRegistrationSetting(actor *model.User) (*auth.PublicRegistrationSetting, error) {
	return s.Auth().AdminRegistrationSetting(actor)
}

func (s *Service) UpdateRegistrationSetting(actor *model.User, req auth.RegistrationSettingRequest) (*auth.PublicRegistrationSetting, error) {
	return s.Auth().UpdateRegistrationSetting(actor, req)
}

func (s *Service) AdminEmailSetting(actor *model.User) (*auth.PublicEmailSetting, error) {
	return s.Auth().AdminEmailSetting(actor)
}

func (s *Service) UpdateEmailSetting(actor *model.User, req auth.EmailSettingRequest) (*auth.PublicEmailSetting, error) {
	return s.Auth().UpdateEmailSetting(actor, req)
}

func (s *Service) AdminLinuxDOSetting(actor *model.User) (*auth.PublicLinuxDOSetting, error) {
	return s.Auth().AdminLinuxDOSetting(actor)
}

func (s *Service) UpdateLinuxDOSetting(actor *model.User, req auth.LinuxDOSettingRequest) (*auth.PublicLinuxDOSetting, error) {
	return s.Auth().UpdateLinuxDOSetting(actor, req)
}

func (s *Service) AdminLibTVSetting(actor *model.User) (*auth.PublicLibTVSetting, error) {
	return s.Auth().AdminLibTVSetting(actor)
}

func (s *Service) UpdateLibTVSetting(actor *model.User, req auth.LibTVSettingRequest) (*auth.PublicLibTVSetting, error) {
	return s.Auth().UpdateLibTVSetting(actor, req)
}

func (s *Service) TestLibTV(actor *model.User, projectUUID string) error {
	return s.Auth().TestLibTV(actor, projectUUID)
}

func (s *Service) ImportLibTV(userID, canvasProjectID, projectUUID string) (*auth.LibTVImportResult, error) {
	return s.Auth().ImportLibTV(userID, canvasProjectID, projectUUID)
}

func (s *Service) ImportTapNow(userID, canvasProjectID, shareID string) (*auth.TapNowImportResult, error) {
	return s.Auth().ImportTapNow(userID, canvasProjectID, shareID)
}

func (s *Service) AdminEmailLogs(actor *model.User, query auth.EmailLogQuery, page, pageSize int) (*auth.EmailLogPage, error) {
	return s.Auth().AdminEmailLogs(actor, query, page, pageSize)
}

func (s *Service) SendTestEmail(actor *model.User, recipient string) error {
	return s.Auth().SendTestEmail(actor, recipient)
}
