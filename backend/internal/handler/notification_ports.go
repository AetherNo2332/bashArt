package handler

import (
	"context"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
	"yingce/backend/internal/sms"
)

type VerificationPort interface {
	StartVerification(context.Context, *model.User, auth.VerificationRequest) (*auth.VerificationTicket, error)
	LoginVerification(auth.VerificationConfirm) (*auth.AuthSessionResult, error)
	BindVerification(*model.User, auth.VerificationConfirm) (*auth.AuthUser, error)
	AdminVerificationPolicy(*model.User) (*auth.VerificationPolicy, error)
	UpdateVerificationPolicy(*model.User, auth.VerificationPolicy) (*auth.VerificationPolicy, error)
}

type SMSChannelPort interface {
	Channels(*model.User) ([]sms.ChannelView, error)
	SaveChannel(*model.User, string, sms.ChannelRequest) (*sms.ChannelView, error)
	DeleteChannel(*model.User, string) error
	TestChannel(*model.User, context.Context, string, string, string) (*model.SMSRecord, error)
	Records(*model.User, string, string, int, int) (*sms.RecordPage, error)
}

type NotificationIdentityPort interface {
	CurrentUserReader
	RejectedLoginRecorder
	RequireAdmin(*model.User) error
}

// NotificationPorts is assembled by cmd/server from domain services and shared
// identity/runtime capabilities.
type NotificationPorts struct {
	Verification VerificationPort
	SMS          SMSChannelPort
	Identity     NotificationIdentityPort
	Runtime      RuntimePolicyReader
}
