// Package api is the public contract surface of the mail capability: one
// outbound delivery axis, one admission policy axis, the admin-config axis
// and the delivery-log DTO.
package api

import (
	"context"
	"time"

	mailmodel "bashart/backend/foundation/mail"
	vf "bashart/backend/foundation/verification"
)

// Delivery is one outbound message handed to the mail capability. It is the
// business-neutral envelope aliased from foundation/mail so a consumer's api/
// contract can name the same type without importing this package (G2).
type Delivery = mailmodel.Delivery

// Delivery status vocabulary recorded on a log row. A row records one
// delivery attempt's outcome. The failed-stage names are the foundation/mail
// Stage* constants and are not duplicated here.
const (
	StatusSent    = "sent"
	StatusFailed  = "failed"
	StatusSkipped = "skipped"
)

// Delivery purpose vocabulary recorded on a log row. The verification-code
// message kinds are the closed set owned by foundation/verification, aliased
// here so the mail contract names the full set it can record; PurposeTest is
// the admin test mail owned by this capability.
const (
	PurposeLogin         = vf.PurposeLogin
	PurposeChangeEmail   = vf.PurposeChangeEmail
	PurposeResetPassword = vf.PurposeResetPassword
	PurposeVerifyEmail   = vf.PurposeVerifyEmail
	PurposeTest          = "test"
)

// EmailLog is one row of the delivery log. Status is one of StatusSent /
// StatusFailed / StatusSkipped; Purpose is one of the Purpose* constants.
// Reason keeps the redacted transport error text of a failed send.
type EmailLog struct {
	ID         string
	UserID     string
	ToAddress  string
	Template   string
	Subject    string
	Status     string
	Error      string
	Purpose    string
	Stage      string
	Reason     string
	DurationMS int64
	SMTPHost   string
	CreatedAt  time.Time
}

// ConfigRow is the persisted mail transport configuration row. It is the
// internal persistence shape: the password rides along here only, never onto
// the public AdminConfig projection. Revision is the optimistic-version
// counter: 1 on the first upsert, bumped by one on every later update.
type ConfigRow struct {
	Enabled    bool
	Host       string
	Port       int
	Username   string
	Password   string
	Encryption string
	FromEmail  string
	FromName   string
	UpdatedBy  string
	Revision   int64
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// AdminConfig is the secret-free projection of the mail transport configuration.
// Password never appears: HasPassword reports whether a credential is stored.
// Revision echoes the persisted version for the admin write receipt.
type AdminConfig struct {
	Enabled     bool
	Host        string
	Port        int
	Username    string
	Encryption  string
	FromEmail   string
	FromName    string
	HasPassword bool
	UpdatedBy   string
	Revision    int64
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// AdminConfigRequest is the administrator write shape. Password empty keeps the
// stored credential; it is never echoed back through the public projection.
type AdminConfigRequest struct {
	Enabled    bool
	Host       string
	Port       int
	Username   string
	Password   string
	Encryption string
	FromEmail  string
	FromName   string
}

// EmailLogQuery filters the delivery-log admin read axis. Purpose and Status
// are empty (match every row) or one of the Purpose* / Status* constants; an
// unknown value is rejected as a bad request. From/To are zero when the caller
// did not bound the window. Page is 1-based; PageSize is clamped by the store.
type EmailLogQuery struct {
	Keyword  string
	Purpose  string
	Status   string
	From     time.Time
	To       time.Time
	Page     int
	PageSize int
}

// EmailLogPage is one page of the delivery log plus the last-24h status counts.
type EmailLogPage struct {
	Logs     []EmailLog
	Total    int64
	Page     int
	PageSize int
	Last24h  map[string]int64
}

// Mail is the capability's public contract: the single way a message leaves the
// process, the email-domain admission policy, the admin config axis and the
// delivery-log read axis. capability/mail.Module satisfies it; a consumer's
// narrow port with the same method shapes is satisfied by it with zero adapter.
type Mail interface {
	Deliver(ctx context.Context, delivery Delivery) error
	// EmailAllowed reports whether email may receive a message. The recipient
	// domain matches a whitelist entry by exact equality or parent-domain
	// suffix; both sides are normalized before matching (lowercase, "@"
	// removed, trailing dots removed, empty and duplicate entries dropped). An
	// explicit empty whitelist means no restriction; a source failure fails
	// closed (never allow-all).
	EmailAllowed(ctx context.Context, email string) (bool, error)
	GetAdminConfig(ctx context.Context) (AdminConfig, error)
	UpdateAdminConfig(ctx context.Context, actorID string, req AdminConfigRequest) (AdminConfig, error)
	SendTestEmail(ctx context.Context, actorID, recipient string) error
	EmailLogs(ctx context.Context, query EmailLogQuery) (EmailLogPage, error)
}
