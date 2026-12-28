// axis: identity.api.authenticator | root: Authenticator

package api

import (
	"context"
)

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
	// fingerprint is the request evidence recorded on the login event; its IP
	// also carries the identity policy's login_ip_per_ten_minutes budget.
	Login(ctx context.Context, login, password string, fingerprint RequestFingerprint) (Session, error)
	// RequestCode sends a one-shot verification code for target/purpose. The
	// identity policy's email_code_per_hour budget is charged to the requesting
	// peer before any purpose is dispatched; fingerprint carries that peer
	// address, and an empty IP (an in-process caller with no transport request)
	// skips the per-IP dimension.
	RequestCode(ctx context.Context, target, channel, purpose string, fingerprint RequestFingerprint) (Challenge, error)
	// RequestAccountCode sends a code bound to the signed-in account and its
	// current session/credential snapshot. Only "change_email" (re-authenticated
	// with the current password or a session re-authenticated within five
	// minutes) and "verify_email" (for the account's own unverified address) are
	// accepted; the anonymous RequestCode never mints either binding. It charges
	// the same per-peer email_code_per_hour budget as RequestCode.
	RequestAccountCode(ctx context.Context, userID, sessionID, target, channel, purpose, currentPassword string, fingerprint RequestFingerprint) (Challenge, error)
	// LoginWithCode redeems a code issued for purpose "login". fingerprint is the
	// request evidence recorded on the login event; its IP also carries the
	// identity policy's login_ip_per_ten_minutes budget.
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
	// the federated identity to a session (never by email). A flow begun from a
	// signed-in session attaches the still-unbound provider identity to that
	// account; a subject already bound to another account is refused with
	// ErrConflict.
	CompleteOAuth(ctx context.Context, request OAuthComplete) (Session, error)
	// PublicAuthUser projects the account's real bound identity.
	PublicAuthUser(ctx context.Context, userID string) (PublicAuthUser, error)
	// Profile reads the account projection (self only at the surface).
	Profile(ctx context.Context, userID string) (Profile, error)
	// UpdateAvatar validates and normalizes the image, bumps the avatar metadata and
	// returns the re-encoded PNG for the storage adapter.
	UpdateAvatar(ctx context.Context, userID string, data []byte) (Profile, error)
	// SelectAvatarPreset switches the account avatar to one of the closed preset
	// set. An unknown preset is ErrInvalid; the uploaded image leaves the
	// projection, and the versioned avatar object is removed on the surface side.
	SelectAvatarPreset(ctx context.Context, userID, preset string) (Profile, error)
	// ResetAvatar restores the default preset avatar (DefaultAvatarPreset); it is
	// the default preset selection and clears the uploaded image the same way.
	ResetAvatar(ctx context.Context, userID string) (Profile, error)
	// Logout revokes every session of the account. fingerprint is the request
	// evidence recorded on the logout event; its SessionRef names the session
	// that requested the logout.
	Logout(ctx context.Context, userID string, fingerprint RequestFingerprint) error
}
