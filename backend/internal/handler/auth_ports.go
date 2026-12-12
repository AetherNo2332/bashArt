package handler

import (
	"context"
	"mime/multipart"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/service"
)

// AuthPort contains the authentication operations used by the public routes.
type AuthPort interface {
	CurrentUserReader
	RejectedLoginRecorder
	PublicAuthSettings() (*auth.PublicAuthSettings, error)
	Register(auth.RegisterRequest) (*auth.AuthSessionResult, error)
	Login(auth.LoginRequest) (*auth.AuthSessionResult, error)
	LoginRateLimitSubject(string) (string, error)
	Logout(string, ...auth.LoginContext) error
	PublicAuthUser(*model.User) (auth.AuthUser, error)
	SendRegistrationEmailCode(string) error
	SendPasswordResetEmailCode(string) error
	ResetPassword(auth.PasswordResetRequest) error
	BeginLinuxDOLogin(string, bool) (string, error)
	CompleteLinuxDOLogin(string, string, string, ...auth.LoginContext) (*auth.OAuthCallbackResult, error)
	LinuxDOReauthenticationState(string) (bool, error)
	BeginOIDCLogin(context.Context, string, bool) (string, string, error)
	CompleteOIDCLogin(context.Context, string, string, auth.LoginContext) (*auth.OAuthCallbackResult, error)
	UserProfile(*model.User, string) (*auth.UserProfile, error)
	ChangeProfilePassword(*model.User, string, auth.ProfilePasswordRequest) error
	SendProfileEmailCode(context.Context, *model.User, string, auth.ProfileEmailCodeRequest) (*auth.VerificationTicket, error)
	ChangeProfileEmail(*model.User, string, auth.ProfileEmailChangeRequest) (*auth.ProfileEmailChangeResult, error)
	BeginLinuxDOReauthentication(*model.User, string) (string, error)
	UpdateProfileAvatar(*model.User, *multipart.FileHeader) (*auth.AuthUser, error)
	UseDefaultProfileAvatar(*model.User) (*auth.AuthUser, error)
	SelectDefaultProfileAvatar(*model.User, string) (*auth.AuthUser, error)
	ProfileAvatarContent(*model.User, string) ([]byte, error)
}

// AuthRuntimePort supplies platform policy for authentication requests.
type AuthRuntimePort interface {
	RuntimePolicyReader
	PublicRuntimeLimits() (*platform.PublicRuntimeLimits, error)
	FeatureAvailability() (*platform.PublicFeatureAvailability, error)
}

// AuthSessionPort supplies account and channel display data.
type AuthSessionPort interface {
	DrawingEngineSetting() (*service.PublicDrawingEngineSetting, error)
	ReferralAvailable(*model.User) (bool, error)
	PublicUserGroupFor(*model.User) *service.PublicUserGroup
	RequireAdmin(*model.User) error
	PublicSystemChannels() ([]service.PublicModelChannel, error)
}

// AuthPorts is assembled from the auth domain and application runtime in cmd/server.
type AuthPorts struct {
	Auth    AuthPort
	Runtime AuthRuntimePort
	Session AuthSessionPort
}
