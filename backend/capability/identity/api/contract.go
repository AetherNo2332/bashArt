// Package api is the only public surface of capability/identity: principals and
// session resolution, target authorization, worker grants and the account
// workflows (local credentials, verification codes, federated login, profile and
// avatar). It declares value types and four consumer-facing contracts plus the
// ports the capability needs. It imports the standard library and foundation/
// vocabulary only: shared pure values live there so this contract surface can
// name them without an api→api import edge (G2), while the SSRF-hardened
// outbound client is the contract of HTTP egress, so a substitution cannot
// silently bypass it.
package api

import (
	"context"
	"net/http"
	"time"

	"bashart/backend/foundation/identity"
	mailmodel "bashart/backend/foundation/mail"
)

// Capability is the single permission axis of a principal. The four values are
// ranked read < write < manage < admin; a principal may only show the ladder up
// to the ceiling its role earned, and a request may never ask above it.
//
// The value type and its vocabulary are declared once in foundation/identity so
// consumer domains can name the same shapes without an api→api import edge.
type Capability = identity.Capability

// PrincipalIssuer mints and resolves the subject every capability authorizes.
type PrincipalIssuer interface {
	// ResolveSession turns a raw session token into a principal. An empty,
	// unknown or expired token is an error, never a zero principal.
	ResolveSession(ctx context.Context, rawToken string) (Principal, error)
	// TaskPrincipal mints a principal for a background task acting for userID.
	TaskPrincipal(ctx context.Context, userID string) (Principal, error)
}

// TargetAuthorizer is the one place that answers "may this principal touch this
// target" and that issues, verifies and revokes the control grants a consumer
// presents for a later target operation. It is fail-closed: anything it does
// not explicitly recognise is a denial.
//
// A control grant is a 24-hour HMAC bearer token bound to one target identity
// (Kind + TargetID), its owner account (OwnerUserID), the target's ownership
// epoch and a non-empty subset of the read/write capabilities. It is unrelated
// to the five-minute, one-shot worker grants of WorkerGrantManager: verifying a
// control grant never spends a nonce and may be repeated. The owning entity of
// a target is resolved by the consuming domain before it calls these methods;
// identity only authenticates the principal and enforces the bindings it is
// given.
type TargetAuthorizer interface {
	Authorize(ctx context.Context, principal Principal, request AccessRequest) error
	// IssueControlGrant mints a control grant. It first runs the same
	// fail-closed Authorize decision as for any target request (live active
	// user principal, registered target kind, capability ceiling), then
	// requires OwnerUserID == principal.UserID, Owners empty or naming only the
	// principal, a non-empty TargetID, Epoch > 0 and a non-empty Capabilities
	// set drawn from {read, write} (an empty set is derived from Capability).
	// The lifetime is fixed at 24 hours; a caller cannot ask for a longer one.
	IssueControlGrant(ctx context.Context, principal Principal, request AccessRequest) (Grant, error)
	// VerifyControlGrant authenticates raw as a control grant and binds it to
	// expected: the bearer subject and OwnerUserID must both equal
	// expected.OwnerUserID, and TargetKind, TargetID and Epoch must equal
	// expected.Kind, expected.TargetID and expected.Epoch. expected.Capability
	// (when set) and every entry of expected.Capabilities must be carried by
	// the grant. It rejects an unknown or rotated-out key, a bad signature, a
	// non-control kind, a malformed, expired or future-issued token, a
	// revoked grant (including an unreadable revocation ledger), and an owner
	// account that is no longer active. A valid grant verifies repeatedly:
	// nonces are not consumed. Claims is zero on error.
	VerifyControlGrant(ctx context.Context, raw string, expected AccessRequest) (Claims, error)
	// RevokeControlGrant records a revocation marker for the grant raw. The
	// token must verify against expected first; an already expired or already
	// revoked grant is an idempotent nil for an authorised actor. Only the
	// grant's subject/owner or an administrator (Role "admin" or an admin
	// capability) may revoke; anyone else is denied. A revocation that cannot
	// be recorded is returned as an error (fail-closed), never reported as
	// success.
	RevokeControlGrant(ctx context.Context, actor Principal, expected AccessRequest, raw string) error
}

// WorkerGrantManager issues and verifies the short-lived HMAC grants workers
// present when they claim runs and tasks.
type WorkerGrantManager interface {
	IssueRunLease(ctx context.Context, request GrantRequest) (Grant, error)
	VerifyRunLease(ctx context.Context, raw string, body []byte) (Claims, error)
	IssueTaskGrant(ctx context.Context, request GrantRequest) (Grant, error)
	VerifyTaskGrant(ctx context.Context, raw string, body []byte) (Claims, error)
}

// RequestFingerprint is the transport evidence identity records on the audit
// events of one authentication request. IP is the peer address the HTTP surface
// observed (never a caller-supplied forwarding header); UserAgent is the
// request's User-Agent header; SessionRef names the session the event concerns
// when one exists. In-process callers without a transport request pass the zero
// value.
type RequestFingerprint struct {
	IP         string
	UserAgent  string
	SessionRef string
}

// Authenticator is the account workflow contract: local registration and login,
// verification-code login, email/password changes and resets, federated login
// (OIDC and Linux.do share one provider table), profile and avatar.
type Authenticator interface {
	// Register is the trusted in-process registration entry: it creates an
	// account directly (email is required: the unique index means an addressless
	// account could never be the second one). The very first account becomes the
	// sole administrator; every later registration is a plain user. The HTTP
	// surface uses RegisterVerified, which enforces the self-service admission
	// rules; this method stays for composition-root bootstrap callers.
	Register(ctx context.Context, username, email, password, displayName string) (Session, error)
	// RegisterVerified is self-service registration: it requires the terms
	// agreement and, once any account exists, an open registration switch. The
	// effective registration policy (RegistrationPolicy: RequireEmail,
	// RequireVerification) decides whether an email address is required and
	// whether the email verification code (purpose "verify_email") must be
	// redeemed; the first account bootstraps the administrator under the same
	// policy. A redeemed code marks the address verified.
	RegisterVerified(ctx context.Context, username, email, password, displayName, code string, acceptedTerms bool) (Session, error)
	// RegisterVerifiedWithReferral is RegisterVerified plus the affiliate code
	// the registration carried. Binding is best-effort through the injected
	// narrow port: an unknown code or a binding failure never fails registration.
	// fingerprint is the request evidence recorded on the registration event.
	RegisterVerifiedWithReferral(ctx context.Context, username, email, password, displayName, code string, acceptedTerms bool, referralCode string, fingerprint RequestFingerprint) (Session, error)
	// Login checks a password. Failures are uniform (no account enumeration).
	// fingerprint is the request evidence recorded on the login event.
	Login(ctx context.Context, login, password string, fingerprint RequestFingerprint) (Session, error)
	// RequestCode sends a one-shot verification code for target/purpose.
	RequestCode(ctx context.Context, target, channel, purpose string) (Challenge, error)
	// RequestAccountCode sends a code bound to the signed-in account and its
	// current session/credential snapshot. Only "change_email" (re-authenticated
	// with the current password or a session re-authenticated within five
	// minutes) and "verify_email" (for the account's own unverified address) are
	// accepted; the anonymous RequestCode never mints either binding.
	RequestAccountCode(ctx context.Context, userID, sessionID, target, channel, purpose, currentPassword string) (Challenge, error)
	// LoginWithCode redeems a code issued for purpose "login". fingerprint is the
	// request evidence recorded on the login event.
	LoginWithCode(ctx context.Context, target, channel, code string, fingerprint RequestFingerprint) (Session, error)
	// ChangePassword rotates the password and atomically revokes every existing
	// session of the account; it returns a fresh session for this device.
	ChangePassword(ctx context.Context, userID, currentPassword, newPassword string) (Session, error)
	// ChangeEmail re-authenticates the caller (current password, or a session
	// re-authenticated within five minutes for a passwordless account), redeems
	// the account+session+credential-bound "change_email" code and applies the
	// new address, revoking every session in the same port call.
	ChangeEmail(ctx context.Context, userID, sessionID, newEmail, code, currentPassword string) error
	// VerifyEmail redeems the account-bound "verify_email" code for the caller's
	// current address and sets EmailVerifiedAt.
	VerifyEmail(ctx context.Context, userID, sessionID, code string) error
	// ResetPassword redeems an account+credential-bound "reset_password" code
	// and rotates the password, revoking every session in the same port call.
	// Unknown, suspended and passwordless accounts fail with the same error as a
	// wrong code so the endpoint cannot enumerate accounts.
	ResetPassword(ctx context.Context, target, code, newPassword string) error
	// BeginOAuth starts a PKCE S256 authorization-code flow.
	BeginOAuth(ctx context.Context, request OAuthBegin) (AuthURL, error)
	// CompleteOAuth consumes the one-shot state, exchanges the code and resolves
	// the federated identity to a session (never by email).
	CompleteOAuth(ctx context.Context, request OAuthComplete) (Session, error)
	// PublicAuthUser projects the account's real bound identity.
	PublicAuthUser(ctx context.Context, userID string) (PublicAuthUser, error)
	// Profile reads the account projection (self only at the surface).
	Profile(ctx context.Context, userID string) (Profile, error)
	// UpdateAvatar validates and normalizes the image, bumps the avatar metadata and
	// returns the re-encoded PNG for the storage adapter.
	UpdateAvatar(ctx context.Context, userID string, data []byte) (Profile, error)
	// Logout revokes every session of the account. fingerprint is the request
	// evidence recorded on the logout event; its SessionRef names the session
	// that requested the logout.
	Logout(ctx context.Context, userID string, fingerprint RequestFingerprint) error
}

// Principal is the resolved authorization subject. Declared in
// foundation/identity so consumer domains can name it without an api→api edge.
type Principal = identity.Principal

// AccessRequest names the target scope a principal wants to reach. Kind,
// Capability and Owners are the single-decision shape read by Authorize.
//
// The remaining fields are the control-grant binding shape read by
// IssueControlGrant, VerifyControlGrant and RevokeControlGrant: the target
// identity (Kind + TargetID), the owning account (OwnerUserID), the target's
// ownership epoch and the read/write capability set the grant carries.
// Authorize ignores them, so adding a binding never widens the existing
// decision.
type AccessRequest = identity.AccessRequest

// GrantRequest asks for one grant. For a worker grant (run lease or task grant)
// Body is the payload the grant is bound to: verifying a different body fails.
// For a control grant (Kind "control_grant") the binding fields below are
// required, Body must be empty and the lifetime is fixed at 24 hours.
type GrantRequest struct {
	Kind   string
	RunID  string
	TaskID string
	UserID string
	Body   []byte

	TargetKind   string
	TargetID     string
	OwnerUserID  string
	Epoch        int64
	Capabilities []Capability
}

// Grant is an issued bearer token. For a worker grant only Token and ExpiresAt
// are populated; a control grant additionally carries its binding: the grant
// id (ID, also the revocation-marker key), the subject and owner accounts, the
// target identity and epoch, the granted capabilities and the issue time.
type Grant struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`

	ID           string       `json:"id,omitempty"`
	Subject      string       `json:"subject,omitempty"`
	OwnerUserID  string       `json:"owner_user_id,omitempty"`
	TargetKind   string       `json:"target_kind,omitempty"`
	TargetID     string       `json:"target_id,omitempty"`
	Epoch        int64        `json:"epoch,omitempty"`
	Capabilities []Capability `json:"capabilities,omitempty"`
	IssuedAt     time.Time    `json:"issued_at,omitempty"`
}

// Claims is the verified content of a grant. Worker grants and control grants
// share the envelope: a worker grant fills RunID/TaskID/Nonce/BodyHash, while a
// control grant fills the binding fields below (GrantID, OwnerUserID,
// TargetKind, TargetID, Epoch, Capabilities) and leaves the nonce empty.
type Claims struct {
	Kind      string    `json:"kind"`
	RunID     string    `json:"run_id"`
	TaskID    string    `json:"task_id"`
	UserID    string    `json:"user_id"`
	Nonce     string    `json:"nonce"`
	BodyHash  string    `json:"body_hash"`
	IssuedAt  time.Time `json:"issued_at"`
	ExpiresAt time.Time `json:"expires_at"`

	GrantID      string       `json:"grant_id,omitempty"`
	OwnerUserID  string       `json:"owner_user_id,omitempty"`
	TargetKind   string       `json:"target_kind,omitempty"`
	TargetID     string       `json:"target_id,omitempty"`
	Epoch        int64        `json:"epoch,omitempty"`
	Capabilities []Capability `json:"capabilities,omitempty"`
}

// User is one account row.
type User struct {
	ID              string    `json:"id"`
	Username        string    `json:"username"`
	Email           string    `json:"email"`
	Phone           string    `json:"phone"`
	EmailVerifiedAt time.Time `json:"email_verified_at,omitempty"`
	PhoneVerifiedAt time.Time `json:"phone_verified_at,omitempty"`
	DisplayName     string    `json:"display_name"`
	AvatarMode      string    `json:"avatar_mode"`
	AvatarPreset    string    `json:"avatar_preset"`
	AvatarVersion   int64     `json:"avatar_version"`
	AvatarObjectKey string    `json:"avatar_object_key,omitempty"`
	Role            string    `json:"role"`
	Status          string    `json:"status"`
	IsPromoter      bool      `json:"is_promoter"`
	UserGroup       string    `json:"user_group"`
	PasswordHash    string    `json:"-"`
	LastLoginAt     time.Time `json:"last_login_at,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// Session is one server-side session. Token is only populated by Issue. User is
// populated by Resolve (the live account); on Issue it carries the credential
// snapshot the caller authenticated, so the store can refuse to mint a session
// for an account whose status, email or password hash changed concurrently.
type Session struct {
	ID                string    `json:"id"`
	UserID            string    `json:"user_id"`
	Token             string    `json:"token,omitempty"`
	TokenHash         string    `json:"-"`
	ReauthenticatedAt time.Time `json:"reauthenticated_at,omitempty"`
	ExpiresAt         time.Time `json:"expires_at"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
	User              User      `json:"user,omitempty"`
	Cookie            Cookie    `json:"cookie"`
}

// Cookie is the transport-neutral session cookie policy. The session
// subpackage fixes Secure/HttpOnly/SameSite=Lax; surface/http only projects it
// onto http.Cookie, so the policy cannot drift per handler.
type Cookie struct {
	Name     string        `json:"name"`
	Path     string        `json:"path"`
	Secure   bool          `json:"secure"`
	HttpOnly bool          `json:"http_only"`
	SameSite http.SameSite `json:"same_site"`
}

// Identity is one federated binding row.
type Identity struct {
	ID               string    `json:"id"`
	UserID           string    `json:"user_id"`
	Provider         string    `json:"provider"`
	Subject          string    `json:"subject"`
	ProviderUsername string    `json:"provider_username,omitempty"`
	AvatarURL        string    `json:"avatar_url,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// Code is one verification-code row. CodeHash never leaves the process.
type Code struct {
	ID             string    `json:"id"`
	UserID         string    `json:"user_id,omitempty"`
	SessionID      string    `json:"session_id,omitempty"`
	Target         string    `json:"target"`
	Channel        string    `json:"channel"`
	Purpose        string    `json:"purpose"`
	CodeHash       string    `json:"-"`
	CredentialHash string    `json:"-"`
	Attempts       int       `json:"attempts"`
	ExpiresAt      time.Time `json:"expires_at"`
	UsedAt         time.Time `json:"used_at,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// Challenge is the caller-facing projection of an issued code: never the secret.
type Challenge struct {
	ID        string    `json:"id"`
	Target    string    `json:"target"`
	Channel   string    `json:"channel"`
	Purpose   string    `json:"purpose"`
	ExpiresAt time.Time `json:"expires_at"`
}

// OAuthState is one one-shot PKCE state row.
type OAuthState struct {
	ID           string `json:"id"`
	Provider     string `json:"provider"`
	StateHash    string `json:"-"`
	CodeVerifier string `json:"-"`
	// Nonce binds the authorization request to the id_token nonce claim. It is
	// generated with the PKCE verifier and never leaves the process except in
	// the provider redirect URL.
	Nonce           string    `json:"-"`
	ReauthUserID    string    `json:"reauth_user_id,omitempty"`
	ReauthSessionID string    `json:"reauth_session_id,omitempty"`
	NextPath        string    `json:"next_path,omitempty"`
	AcceptedTerms   bool      `json:"accepted_terms"`
	ExpiresAt       time.Time `json:"expires_at"`
	UsedAt          time.Time `json:"used_at,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

// Delivery is one outbound verification message (email or SMS). It is the
// business-neutral envelope aliased from foundation/mail, so capability/mail's
// contract and this consumer port name the same type while identity stays
// free of a mail/api import (G2).
type Delivery = mailmodel.Delivery

// Client authentication methods accepted at the OAuth token endpoint. They
// only take effect when the provider row carries a client secret; a public
// client (no secret) sends neither a secret form field nor an Authorization
// header regardless of the declared method.
const (
	// ClientAuthMethodPost sends client_id/client_secret in the form body.
	ClientAuthMethodPost = "client_secret_post"
	// ClientAuthMethodBasic sends client_id/client_secret in the HTTP
	// Authorization header using the Basic scheme (RFC 6749 §2.3.1).
	ClientAuthMethodBasic = "client_secret_basic"
)

// Provider is the injected OAuth/OIDC provider table. Linux.do is one row in
// this table, not a branch in the code.
type Provider struct {
	Name         string `json:"name"`
	AuthorizeURL string `json:"authorize_url"`
	TokenURL     string `json:"token_url"`
	UserInfoURL  string `json:"user_info_url"`
	RedirectURL  string `json:"redirect_url"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"-"`
	// ClientAuthMethod selects how the token endpoint authenticates this
	// confidential client: ClientAuthMethodPost (the default when empty) or
	// ClientAuthMethodBasic. Any other value fails provider validation.
	ClientAuthMethod string `json:"client_auth_method,omitempty"`
	Scopes           string `json:"scopes"`
	// Issuer and JWKSURL switch the row into OIDC mode: the token endpoint's
	// id_token is verified against this issuer's JWKS (iss/aud/nonce/exp) and
	// the userinfo endpoint is not consulted. Both are empty for a plain OAuth2
	// provider (Linux.do); when either is set the other is required and the row
	// fails validation if it is missing. A flow in OIDC mode refuses a token
	// response without an id_token, and a non-OIDC row refuses a response that
	// unexpectedly carries one.
	Issuer  string `json:"issuer"`
	JWKSURL string `json:"jwks_url"`
}

// OAuthBegin starts a federated login.
type OAuthBegin struct {
	Provider        string
	ReauthUserID    string
	ReauthSessionID string
	NextPath        string
	AcceptedTerms   bool
}

// AuthURL is the provider redirect the caller must send the browser to.
type AuthURL struct {
	URL       string    `json:"url"`
	State     string    `json:"state"`
	ExpiresAt time.Time `json:"expires_at"`
}

// OAuthComplete finishes a federated login. Fingerprint is the request evidence
// recorded on the resulting OAuth login event.
type OAuthComplete struct {
	Provider    string
	Code        string
	State       string
	Fingerprint RequestFingerprint
}

// PublicAuthUser is the public projection of a bound federated identity. When no
// identity is bound both Provider and Subject stay empty — the raw account is
// not presented as a federated identity.
type PublicAuthUser struct {
	UserID   string `json:"user_id"`
	Provider string `json:"provider"`
	Subject  string `json:"subject"`
}

// PublicAuthSettings is the unauthenticated snapshot of the login configuration
// the auth UI needs before a session exists. Every field is a policy fact: the
// only constant is Available, which reports that the public endpoint exists.
// The capability owns every decision; consumers only project this value.
type PublicAuthSettings struct {
	Available                     bool               `json:"available"`
	FirstUser                     bool               `json:"first_user"`
	AllowRegister                 bool               `json:"allow_register"`
	RequireEmailOnRegister        bool               `json:"require_email_on_register"`
	RequireVerificationOnRegister bool               `json:"require_verification_on_register"`
	EmailRecoveryEnabled          bool               `json:"email_recovery_enabled"`
	LoginMethods                  []string           `json:"login_methods"`
	LoginMode                     string             `json:"login_mode"`
	AgreementTitle                string             `json:"agreement_title"`
	AgreementContent              string             `json:"agreement_content"`
	OIDCProviders                 []OidcProviderView `json:"oidc_providers"`
	LinuxDOEnabled                bool               `json:"linux_do_enabled"`
}

// RegistrationPolicy is the access registration facts that govern both
// self-service registration admission and the public login settings projection.
// It is supplied by the policy source injected by assembly; identity never
// hardcodes a registration or login policy fact. RequireVerification implies
// RequireEmail (a verify_email code is bound to the address); a nil policy
// source fails closed to both true.
type RegistrationPolicy struct {
	RequireEmail        bool
	RequireVerification bool
	LoginMode           string
	AgreementTitle      string
	AgreementContent    string
	LinuxDOEnabled      bool
}

// OidcProviderView is one configured OIDC provider in the public snapshot. The
// id and label are both the provider name: the name is the only identity the
// auth UI may send back on the begin endpoint.
type OidcProviderView struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// AdminUserSummary is one row in the administrator user directory list.
type AdminUserSummary struct {
	UserID        string    `json:"user_id"`
	Username      string    `json:"username"`
	Email         string    `json:"email"`
	DisplayName   string    `json:"display_name"`
	Role          string    `json:"role"`
	Status        string    `json:"status"`
	UserGroup     string    `json:"user_group"`
	IsPromoter    bool      `json:"is_promoter"`
	EmailVerified bool      `json:"email_verified"`
	CreatedAt     time.Time `json:"created_at"`
	LastLoginAt   time.Time `json:"last_login_at"`
}

// AdminUserQuery filters the directory. An empty Search matches every account;
// Page is 1-based and PageSize is bounded by the caller's validation. A nil
// Promoter leaves the promoter flag unfiltered; true selects only promoters and
// false only non-promoters. The subject owns users.is_promoter, so this filter
// stays inside identity and never reads a second domain's tables.
type AdminUserQuery struct {
	Search   string
	Role     string
	Status   string
	Group    string
	Promoter *bool
	Page     int
	PageSize int
}

// AdminUserPage is the paginated directory result.
type AdminUserPage struct {
	Items    []AdminUserSummary
	Total    int
	Page     int
	PageSize int
}

// AdminUserDetail extends the list row with the provider bindings and phone.
type AdminUserDetail struct {
	AdminUserSummary
	Phone      string
	Identities []Identity
}

// AdminUserCreateRequest creates a managed account.
type AdminUserCreateRequest struct {
	Username    string
	Email       string
	Phone       string
	Password    string
	DisplayName string
	Role        string
	UserGroup   string
	IsPromoter  bool
}

// AdminUserUpdateRequest mutates a managed account. Every field is optional:
// nil leaves the stored value unchanged. DisplayName and UserGroup accept an
// explicit empty string to clear the stored value (a cleared DisplayName stays
// empty; reads do not substitute the username). Role and Status must be a valid
// non-empty value when present. IsPromoter accepts true or false.
type AdminUserUpdateRequest struct {
	DisplayName *string
	Role        *string
	Status      *string
	UserGroup   *string
	IsPromoter  *bool
}

// BulkDisableResult reports which targets were disabled and which were skipped.
type BulkDisableResult struct {
	Disabled []string
	Skipped  []string
}

// AdminDirectory is the administrator user directory write surface. Every method
// takes the acting account id resolved by the admin gate; a request field can
// never name the actor.
type AdminDirectory interface {
	List(ctx context.Context, query AdminUserQuery) (AdminUserPage, error)
	Detail(ctx context.Context, userID string) (AdminUserDetail, error)
	Create(ctx context.Context, actorID string, req AdminUserCreateRequest) (AdminUserDetail, error)
	Update(ctx context.Context, actorID string, userID string, req AdminUserUpdateRequest) error
	Disable(ctx context.Context, actorID string, userID string) error
	BulkDisable(ctx context.Context, actorID string, userIDs []string) (BulkDisableResult, error)
}

// OutboundRequest is the transport-neutral egress request the capability hands to
// the injected client: method, absolute URL, a flat header set and a bounded body.
// The wire type belongs to the SSRF-hardened client; identity only names this
// value, so no subpackage grows a transport of its own and net/http never reaches
// identity's internal/ packages or their tests.
type OutboundRequest struct {
	Method string
	URL    string
	Header map[string]string
	Body   []byte
}

// Profile is the self-service account projection. Avatar carries the normalized
// PNG only right after UpdateAvatar; storing the bytes is the surface adapter's job
// (identity owns validation, normalization and the versioned metadata).
type Profile struct {
	UserID        string `json:"user_id"`
	Username      string `json:"username"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	DisplayName   string `json:"display_name"`
	Role          string `json:"role"`
	Status        string `json:"status"`
	AvatarMode    string `json:"avatar_mode"`
	AvatarPreset  string `json:"avatar_preset"`
	AvatarVersion int64  `json:"avatar_version"`
	IsPromoter    bool   `json:"is_promoter"`
	// IdentityProvider names the bound federated provider when one exists; empty
	// means the account has no third-party binding.
	IdentityProvider string    `json:"identity_provider,omitempty"`
	Avatar           []byte    `json:"-"`
	CreatedAt        time.Time `json:"created_at"`
	LastLoginAt      time.Time `json:"last_login_at,omitempty"`
}
