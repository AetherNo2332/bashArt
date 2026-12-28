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

// Delivery purpose vocabulary recorded on a log row. The first four are the
// verification-code message kinds owned by foundation/verification (the closed
// identity set), aliased here so the mail contract names the full set it can
// record; PurposeTest is the admin test mail owned by this capability,
// PurposeEmailChanged is the change-email notification and
// PurposeConsumptionReport is the daily consumption report. Together these
// seven values form the closed delivery-purpose vocabulary.
const (
	PurposeLogin             = vf.PurposeLogin
	PurposeChangeEmail       = vf.PurposeChangeEmail
	PurposeResetPassword     = vf.PurposeResetPassword
	PurposeVerifyEmail       = vf.PurposeVerifyEmail
	PurposeTest              = "test"
	PurposeEmailChanged      = "email_changed"
	PurposeConsumptionReport = "consumption_report"
)

// EmailLog is one row of the delivery log. Status is one of StatusSent /
// StatusFailed / StatusSkipped; Purpose is one of the Purpose* constants.
// Reason keeps the redacted transport error text of a failed send.
type EmailLog struct {
	ID         string    `json:"id"`
	UserID     string    `json:"user_id"`
	ToAddress  string    `json:"to_address"`
	Template   string    `json:"template"`
	Subject    string    `json:"subject"`
	Status     string    `json:"status"`
	Error      string    `json:"error"`
	Purpose    string    `json:"purpose"`
	Stage      string    `json:"stage"`
	Reason     string    `json:"reason"`
	DurationMS int64     `json:"duration_ms"`
	SMTPHost   string    `json:"smtp_host"`
	CreatedAt  time.Time `json:"created_at"`
}

// ConfigRow is the persisted mail transport configuration row. It is the
// internal persistence shape: the password rides along here only, never onto
// the public AdminConfig projection. Revision is the optimistic-version
// counter: 1 on the first upsert, bumped by one on every later update. The
// row never travels through generic JSON, so its fields are marked "-".
type ConfigRow struct {
	Enabled    bool      `json:"-"`
	Host       string    `json:"-"`
	Port       int       `json:"-"`
	Username   string    `json:"-"`
	Password   string    `json:"-"`
	Encryption string    `json:"-"`
	FromEmail  string    `json:"-"`
	FromName   string    `json:"-"`
	UpdatedBy  string    `json:"-"`
	Revision   int64     `json:"-"`
	CreatedAt  time.Time `json:"-"`
	UpdatedAt  time.Time `json:"-"`
}

// AdminConfig is the secret-free projection of the mail transport configuration.
// Password never appears: HasPassword reports whether a credential is stored.
// Revision echoes the persisted version for the admin write receipt.
type AdminConfig struct {
	Enabled     bool      `json:"enabled"`
	Host        string    `json:"host"`
	Port        int       `json:"port"`
	Username    string    `json:"username"`
	Encryption  string    `json:"encryption"`
	FromEmail   string    `json:"from_email"`
	FromName    string    `json:"from_name"`
	HasPassword bool      `json:"has_password"`
	UpdatedBy   string    `json:"updated_by"`
	Revision    int64     `json:"revision"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// AdminConfigRequest is the administrator write shape. Password empty keeps the
// stored credential; it is never echoed back through the public projection.
type AdminConfigRequest struct {
	Enabled    bool   `json:"enabled"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	Encryption string `json:"encryption"`
	FromEmail  string `json:"from_email"`
	FromName   string `json:"from_name"`
}

// SendTestEmailInput is the administrator test-mail request body: the recipient
// to receive the probe message. The handler TrimSpace-checks it; a blank
// recipient is rejected with 400 mail.recipient.
type SendTestEmailInput struct {
	Recipient string `json:"recipient"`
}

// SendTestEmailResult is the test-mail success receipt. The handler returns
// Sent: true once the port accepted the message for delivery.
type SendTestEmailResult struct {
	Sent bool `json:"sent"`
}

// EmailLogQuery filters the delivery-log admin read axis. Purpose and Status
// are empty (match every row) or one of the Purpose* / Status* constants; an
// unknown value is rejected as a bad request. From/To are zero when the caller
// did not bound the window. Page is 1-based; PageSize is clamped by the store.
// The json tags are the URL query wire keys read by the handler's logQuery
// (§9.10 #1) and also drive the generated TS contract; the filter never
// arrives as a JSON body.
type EmailLogQuery struct {
	Keyword  string    `json:"keyword,omitempty"`
	Purpose  string    `json:"purpose,omitempty"`
	Status   string    `json:"status,omitempty"`
	From     time.Time `json:"from,omitempty"`
	To       time.Time `json:"to,omitempty"`
	Page     int       `json:"page,omitempty"`
	PageSize int       `json:"page_size,omitempty"`
}

// EmailLogPage is one page of the delivery log plus the last-24h status counts.
type EmailLogPage struct {
	Logs     []EmailLog       `json:"logs"`
	Total    int64            `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"page_size"`
	Last24h  map[string]int64 `json:"last_24h"`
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
