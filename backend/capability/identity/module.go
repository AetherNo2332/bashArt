package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/avatar"
	"bashart/backend/capability/identity/credentials"
	"bashart/backend/capability/identity/oauth"
	"bashart/backend/capability/identity/policy"
	"bashart/backend/capability/identity/principal"
	"bashart/backend/capability/identity/scopeauthz"
	"bashart/backend/capability/identity/session"
	"bashart/backend/capability/identity/verification"
	"bashart/backend/capability/identity/workergrant"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/errclass"
)

// Account constants. They are values, not configuration: a role is one of two
// strings, a status is "active" or it is not.
const (
	roleAdmin      = "admin"
	roleMember     = "member"
	roleUser       = "user"
	statusActive   = "active"
	statusDisabled = "disabled"
	userGroup      = "default"
)

// purposeVerifyEmail mirrors verification/internal.PurposeVerifyEmail. The
// verification facade is at its G1 export budget (10/10 symbols), so the
// literal is repeated here instead of becoming an eleventh exported constant;
// the module tests exercise it end-to-end through verification Issue/Redeem.
const purposeVerifyEmail = "verify_email"

// profileReauthenticationTTL is the window in which a session re-authenticated
// within the last five minutes authorizes a profile credential change for an
// account that has no password to ask for.
const profileReauthenticationTTL = 5 * time.Minute

// Attempt budgets. They live in the shared KV, keyed by scope + the value the
// caller presented (never by whether an account exists), so every instance
// enforces the same budget and the limit itself cannot enumerate accounts.
// A counter is bumped on entry; a count above the limit is api.ErrRateLimited.
// The register, email-code and login budgets read their limit from the identity
// rate-limit policy (its defaults mirror the legacy request-group policy);
// the password and reset budgets stay local to this capability.
// The email-code and login budgets are additionally keyed by the requesting
// peer address (policy email_code_per_hour / login_ip_per_ten_minutes), which is
// the dimension the legacy surface enforced per client IP.
const (
	loginAttemptWindow     = 10 * time.Minute
	registerAttemptWindow  = time.Hour
	emailCodeAttemptWindow = time.Hour
	passwordAttemptLimit   int64 = 10
	passwordAttemptWindow        = 15 * time.Minute
	resetAttemptLimit      int64 = 5
	resetAttemptWindow           = 15 * time.Minute
)

// dummyPasswordHash is a real bcrypt hash of a password nobody knows. It is used
// to spend the same time on "unknown account" as on "wrong password", so login
// cannot be used to enumerate usernames.
const dummyPasswordHash = "$2a$10$HYKSq7pzJ.XP5tPCxQ7Ya.drYy3Qc9sx6/IdeYpc6XtFraTtU2b62"

// Module is the identity aggregate: it implements the four api contracts and
// composes the invariant subpackages. It holds only immutable references.
type Module struct {
	deps       api.Deps
	rates      *policy.T
	avatar     *avatar.T
	grants     *workergrant.T
	principals *principal.Factory
	sessions   *session.T
	passwords  *credentials.T
	scopes     *scopeauthz.T
	codes      *verification.T
	federation *oauth.T
}

var (
	_ api.Authenticator         = (*Module)(nil)
	_ api.PrincipalIssuer       = (*Module)(nil)
	_ api.TargetAuthorizer      = (*Module)(nil)
	_ api.WorkerGrantManager    = (*Module)(nil)
	_ api.IdentityPolicyAdmin   = (*Module)(nil)
	_ api.DirectoryReader       = (*Module)(nil)
	_ api.ActivityMetricsReader = (*Module)(nil)
	_ api.UserOverviewReader    = (*Module)(nil)
)

// New is the only constructor of the identity capability. Every port and every
// injected func is validated here, so a wiring mistake fails at construction
// instead of at the first login.
func New(deps api.Deps) (*Module, error) {
	if err := requireDeps(deps); err != nil {
		return nil, err
	}
	rnd := deps.Rand
	if rnd == nil {
		rnd = rand.Reader
	}
	now := deps.Now
	module := &Module{deps: deps}
	var err error
	if module.rates, err = policy.New(policy.Deps{Store: deps.RatePolicy}); err != nil {
		return nil, wiringError(err)
	}
	if module.passwords, err = credentials.New(credentials.Deps{}); err != nil {
		return nil, wiringError(err)
	}
	if module.principals, err = principal.New(principal.Deps{Now: now}); err != nil {
		return nil, wiringError(err)
	}
	if module.scopes, err = scopeauthz.New(scopeauthz.Deps{
		Kinds: deps.Scopes,
		Now:   now,
		Users: deps.Directory,
	}); err != nil {
		return nil, wiringError(err)
	}
	if module.sessions, err = session.New(session.Deps{
		Ports: sessionPorts{Directory: deps.Directory, Sessions: deps.Sessions},
		Now:   now,
		NewID: deps.NewID,
		Rand:  rnd,
	}); err != nil {
		return nil, wiringError(err)
	}
	if module.codes, err = verification.New(verification.Deps{
		Ports: verificationPorts{Codes: deps.Codes, KV: deps.KV, Mail: deps.Mail},
		Now:   now,
		NewID: deps.NewID,
		Rand:  rnd,
	}); err != nil {
		return nil, wiringError(err)
	}
	if module.federation, err = oauth.New(oauth.Deps{
		States:         deps.States,
		Fetch:          deps.Fetch,
		HasAdmin:       deps.Directory.HasAdmin,
		Providers:      deps.Providers,
		ProviderSource: deps.OAuthProviderSource,
		Now:            now,
		NewID:          deps.NewID,
		Rand:           rnd,
	}); err != nil {
		return nil, wiringError(err)
	}
	if module.avatar, err = avatar.New(avatar.Deps{}); err != nil {
		return nil, wiringError(err)
	}
	if module.grants, err = workergrant.New(workergrant.Deps{
		Keys:         grantKeys(deps.GrantKeys),
		AcceptedKeys: grantKeys(deps.AcceptedGrantKeys),
		Replay:       deps.KV,
		Now:          now,
		Rand:         rnd,
	}); err != nil {
		return nil, wiringError(err)
	}
	return module, nil
}

// ResolveSession turns a session token into a principal.
func (m *Module) ResolveSession(ctx context.Context, rawToken string) (api.Principal, error) {
	resolved, err := m.sessions.Resolve(ctx, rawToken)
	if err != nil {
		return api.Principal{}, err
	}
	subject, err := m.principals.ForUser(resolved.User)
	if err != nil {
		return api.Principal{}, err
	}
	subject.SessionID = resolved.ID
	return subject, nil
}

// TaskPrincipal mints a principal for a background task acting for userID.
func (m *Module) TaskPrincipal(ctx context.Context, userID string) (api.Principal, error) {
	user, err := m.deps.Directory.UserByID(ctx, strings.TrimSpace(userID))
	if err != nil {
		return api.Principal{}, accountReadFailure(err)
	}
	return m.principals.ForUser(user)
}

// Authorize is the fail-closed target decision.
func (m *Module) Authorize(ctx context.Context, subject api.Principal, request api.AccessRequest) error {
	return m.scopes.Authorize(ctx, subject, request)
}

// IssueRunLease mints a run-lease grant.
func (m *Module) IssueRunLease(ctx context.Context, request api.GrantRequest) (api.Grant, error) {
	request.Kind = workergrant.RunLeaseKind
	return m.grants.Issue(ctx, request)
}

// VerifyRunLease authenticates a run-lease grant.
func (m *Module) VerifyRunLease(ctx context.Context, raw string, body []byte) (api.Claims, error) {
	claims, err := m.grants.Verify(ctx, raw, body)
	if err != nil {
		return api.Claims{}, err
	}
	if claims.Kind != workergrant.RunLeaseKind {
		return api.Claims{}, fmt.Errorf("%w: not a run lease", api.ErrDenied)
	}
	return claims, nil
}

// IssueTaskGrant mints a task grant.
func (m *Module) IssueTaskGrant(ctx context.Context, request api.GrantRequest) (api.Grant, error) {
	request.Kind = workergrant.TaskGrantKind
	return m.grants.Issue(ctx, request)
}

// VerifyTaskGrant authenticates a task grant.
func (m *Module) VerifyTaskGrant(ctx context.Context, raw string, body []byte) (api.Claims, error) {
	claims, err := m.grants.Verify(ctx, raw, body)
	if err != nil {
		return api.Claims{}, err
	}
	if claims.Kind != workergrant.TaskGrantKind {
		return api.Claims{}, fmt.Errorf("%w: not a task grant", api.ErrDenied)
	}
	return claims, nil
}

// Register is the trusted in-process registration entry kept for the
// composition/bootstrap callers: it creates an account directly without the
// self-service admission checks. The very first registration wins the
// administrator role through a database-level conditional insert; later ones are
// plain users. Nothing here is serialized by a process-local lock. The HTTP
// surface uses RegisterVerified, which enforces terms, the registration switch
// and the email verification code.
func (m *Module) Register(ctx context.Context, username, email, password, displayName string) (api.Session, error) {
	username = strings.TrimSpace(username)
	email = normalizeEmail(email)
	if err := m.passwords.Validate(username, password); err != nil {
		return api.Session{}, err
	}
	if email == "" {
		// users.email has a unique index, so an account without an address could
		// never be the second one: the address is part of registration.
		return api.Session{}, fmt.Errorf("%w: email is required", api.ErrInvalid)
	}
	if err := m.assertEmailAllowed(ctx, email); err != nil {
		return api.Session{}, err
	}
	hash, err := m.passwords.Hash(password)
	if err != nil {
		return api.Session{}, err
	}
	id, err := m.deps.NewID()
	if err != nil {
		return api.Session{}, fmt.Errorf("%w: account id: %v", api.ErrUnavailable, err)
	}
	now := m.deps.Now().UTC()
	user := api.User{
		ID:           id,
		Username:     username,
		Email:        email,
		DisplayName:  displayNameOf(displayName, username),
		AvatarMode:   api.AvatarModePreset,
		Role:         roleAdmin,
		Status:       statusActive,
		UserGroup:    userGroup,
		PasswordHash: hash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	created, err := m.deps.Registrar.CreateFirstAdmin(ctx, user)
	if err != nil {
		return api.Session{}, writeError(err)
	}
	if !created {
		user.Role = roleUser
		if err := m.deps.Registrar.Create(ctx, user); err != nil {
			return api.Session{}, writeError(err)
		}
	}
	m.signupHookBestEffort(ctx, user)
	account, err := m.sessions.Issue(ctx, session.IssueRequest{UserID: user.ID, Snapshot: user})
	if err != nil {
		return api.Session{}, err
	}
	m.recordLoginActivity(ctx, user.ID)
	return account, nil
}

// RegisterVerified is self-service registration: the terms agreement is always
// required and, once an account exists, so is an open registration switch. The
// effective registration policy (from the injected policy source; a missing
// source fails closed to email+verification required) decides whether an email
// address is required and whether the verify_email code must be redeemed, for
// the first-account bootstrap as well as every later registration. A redeemed
// code marks the address verified.
func (m *Module) RegisterVerified(ctx context.Context, username, email, password, displayName, code string, acceptedTerms bool) (api.Session, error) {
	return m.registerVerified(ctx, username, email, password, displayName, code, acceptedTerms, "", api.RequestFingerprint{})
}

// RegisterVerifiedWithReferral is RegisterVerified plus the affiliate code the
// registration carried. The binding is attempted after the account exists and
// is best-effort: a binding failure never fails or rolls back the registration.
func (m *Module) RegisterVerifiedWithReferral(ctx context.Context, username, email, password, displayName, code string, acceptedTerms bool, referralCode string, fingerprint api.RequestFingerprint) (api.Session, error) {
	return m.registerVerified(ctx, username, email, password, displayName, code, acceptedTerms, referralCode, fingerprint)
}

// registerVerified is the single self-service admission path. The effective
// registration policy decides whether the email address is required and whether
// a verify_email code must be redeemed — for the first-account bootstrap as well
// as every later registration. Terms, throttling, referral binding and the audit
// event are policy independent. The registration switch still separates the
// first account (always admitted) from later self-registrations.
func (m *Module) registerVerified(ctx context.Context, username, email, password, displayName, code string, acceptedTerms bool, referralCode string, fingerprint api.RequestFingerprint) (api.Session, error) {
	username = strings.TrimSpace(username)
	email = normalizeEmail(email)
	if !acceptedTerms {
		return api.Session{}, fmt.Errorf("%w: terms must be accepted", api.ErrInvalid)
	}
	if err := m.passwords.Validate(username, password); err != nil {
		return api.Session{}, err
	}
	policy, err := m.effectiveRegistrationPolicy(ctx)
	if err != nil {
		return api.Session{}, err
	}
	if policy.RequireEmail && email == "" {
		return api.Session{}, fmt.Errorf("%w: email is required", api.ErrInvalid)
	}
	if email != "" {
		if err := m.assertEmailAllowed(ctx, email); err != nil {
			return api.Session{}, err
		}
	}
	// The attempt budget is keyed by the presented identifier. An account
	// registered without an email address is keyed by its username so optional
	// email does not collapse every addressless registration into one budget.
	subject := email
	if subject == "" {
		subject = username
	}
	limits, err := m.ratePolicy(ctx)
	if err != nil {
		return api.Session{}, err
	}
	if err := m.allowAttempt(ctx, "register", subject, limits.RegisterPerHour, registerAttemptWindow); err != nil {
		return api.Session{}, err
	}
	hash, err := m.passwords.Hash(password)
	if err != nil {
		return api.Session{}, err
	}
	id, err := m.deps.NewID()
	if err != nil {
		return api.Session{}, fmt.Errorf("%w: account id: %v", api.ErrUnavailable, err)
	}
	now := m.deps.Now().UTC()
	user := api.User{
		ID:           id,
		Username:     username,
		Email:        email,
		DisplayName:  displayNameOf(displayName, username),
		AvatarMode:   api.AvatarModePreset,
		Role:         roleAdmin,
		Status:       statusActive,
		UserGroup:    userGroup,
		PasswordHash: hash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	count, err := m.deps.Directory.UserCount(ctx)
	if err != nil {
		return api.Session{}, fmt.Errorf("%w: account count: %v", api.ErrUnavailable, err)
	}
	if count == 0 {
		// Bootstrap: the first account always becomes the administrator. The
		// same effective policy governs its email and verification code; a code
		// supplied alongside it is redeemed before the insert so a bad code
		// never leaves a half-created account behind.
		verified, err := m.redeemRegistrationCode(ctx, email, code, policy)
		if err != nil {
			return api.Session{}, err
		}
		if verified {
			user.EmailVerifiedAt = now
		}
		created, err := m.deps.Registrar.CreateFirstAdmin(ctx, user)
		if err != nil {
			return api.Session{}, writeError(err)
		}
		if created {
			m.bindPromoterBestEffort(ctx, user.ID, referralCode)
			m.signupHookBestEffort(ctx, user)
			account, err := m.sessions.Issue(ctx, session.IssueRequest{UserID: user.ID, Snapshot: user})
			if err != nil {
				return api.Session{}, err
			}
			m.recordEvent(ctx, user.ID, api.ActionRegister, auditmodel.TargetTypeIdentityUser, user.ID, "account registered",
				accountSnapshot(user), &user, withSessionRef(fingerprint, account.ID), "",
				map[string]string{auditmodel.MetadataMethod: "password", auditmodel.MetadataResult: auditmodel.ResultSuccess})
			m.recordLoginActivity(ctx, user.ID)
			return account, nil
		}
		// Another instance created the first account between the count and the
		// conditional insert. The bootstrap code (if any) was already consumed, so
		// the caller must request a fresh one and go through the gated path.
		return api.Session{}, fmt.Errorf("%w: registration changed concurrently; request a new code", api.ErrConflict)
	}
	enabled, err := m.registrationEnabled(ctx)
	if err != nil {
		return api.Session{}, err
	}
	if !enabled {
		return api.Session{}, fmt.Errorf("%w: self-registration is disabled", api.ErrDenied)
	}
	verified, err := m.redeemRegistrationCode(ctx, email, code, policy)
	if err != nil {
		return api.Session{}, err
	}
	user.Role = roleUser
	if verified {
		user.EmailVerifiedAt = now
	}
	if err := m.deps.Registrar.Create(ctx, user); err != nil {
		return api.Session{}, writeError(err)
	}
	m.bindPromoterBestEffort(ctx, user.ID, referralCode)
	m.signupHookBestEffort(ctx, user)
	account, err := m.sessions.Issue(ctx, session.IssueRequest{UserID: user.ID, Snapshot: user})
	if err != nil {
		return api.Session{}, err
	}
	m.recordEvent(ctx, user.ID, api.ActionRegister, auditmodel.TargetTypeIdentityUser, user.ID, "account registered",
		accountSnapshot(user), &user, withSessionRef(fingerprint, account.ID), "",
		map[string]string{auditmodel.MetadataMethod: "password", auditmodel.MetadataResult: auditmodel.ResultSuccess})
	m.recordLoginActivity(ctx, user.ID)
	return account, nil
}

// effectiveRegistrationPolicy resolves the policy that governs both admission
// and the public settings projection, so the two can never disagree. A missing
// policy source fails closed to the strict policy (email and verification both
// required); a policy read failure is api.ErrUnavailable, never a guessed
// default. Requiring verification implies requiring an email address: the
// verify_email code is bound to that address.
func (m *Module) effectiveRegistrationPolicy(ctx context.Context) (api.RegistrationPolicy, error) {
	if m.deps.Policy == nil {
		return api.RegistrationPolicy{RequireEmail: true, RequireVerification: true}, nil
	}
	policy, err := m.deps.Policy.RegistrationPolicy(ctx)
	if err != nil {
		return api.RegistrationPolicy{}, fmt.Errorf("%w: registration policy unavailable", api.ErrUnavailable)
	}
	if policy.RequireVerification {
		policy.RequireEmail = true
	}
	return policy, nil
}

// redeemRegistrationCode applies the verification half of the effective
// registration policy. A policy that requires verification demands a code on a
// non-empty address; when verification is not required an absent code is
// accepted, while a supplied code is still redeemed (and a bad one refused) so
// a caller that sends one is not silently misled. The boolean reports whether
// the address was verified by a redeemed code.
func (m *Module) redeemRegistrationCode(ctx context.Context, email, code string, policy api.RegistrationPolicy) (bool, error) {
	if policy.RequireVerification && code == "" {
		return false, fmt.Errorf("%w: email verification code is required", api.ErrInvalid)
	}
	if code == "" {
		return false, nil
	}
	if email == "" {
		return false, fmt.Errorf("%w: email is required to redeem a verification code", api.ErrInvalid)
	}
	if err := m.codes.Redeem(ctx, verification.Request{
		Target: email, Channel: verification.ChannelEmail, Purpose: purposeVerifyEmail, Code: code,
	}); err != nil {
		return false, err
	}
	return true, nil
}

// bindPromoterBestEffort forwards the registration affiliate code to the
// injected narrow port. It never fails the registration: the account already
// exists, and a failed binding can still be repaired later through the
// authenticated bind endpoint.
func (m *Module) bindPromoterBestEffort(ctx context.Context, userID, code string) {
	if m.deps.PromoterBinder == nil || strings.TrimSpace(code) == "" {
		return
	}
	_ = m.deps.PromoterBinder.BindReferral(ctx, userID, code)
}

// Login checks a password and issues a session. Every failure is the same
// unauthenticated error, and a missing account still spends a bcrypt compare.
func (m *Module) Login(ctx context.Context, login, password string, fingerprint api.RequestFingerprint) (api.Session, error) {
	login = strings.TrimSpace(login)
	// The login field accepts a username, an email address or a phone number.
	// Usernames never contain "@", so an address-shaped login is the email the
	// registration flow normalized to lower case; look it up the same way.
	if strings.Contains(login, "@") {
		login = normalizeEmail(login)
	}
	limits, err := m.ratePolicy(ctx)
	if err != nil {
		return api.Session{}, err
	}
	if err := m.allowPeerAttempt(ctx, "login_ip", fingerprint.IP, limits.LoginIPPerTenMinutes, loginAttemptWindow); err != nil {
		return api.Session{}, err
	}
	if err := m.allowAttempt(ctx, "login", strings.ToLower(login), limits.LoginAccountPerTenMinutes, loginAttemptWindow); err != nil {
		return api.Session{}, err
	}
	user, err := m.deps.Directory.UserByLogin(ctx, login)
	if err != nil {
		if errors.Is(err, api.ErrUnauthenticated) {
			_ = m.passwords.Verify(dummyPasswordHash, password)
			m.recordEvent(ctx, anonymousActor, api.ActionLoginFailure, auditmodel.TargetTypeIdentitySession, "", "login failed: unknown account",
				login, nil, fingerprint, "unknown_account",
				map[string]string{auditmodel.MetadataMethod: "password", auditmodel.MetadataResult: auditmodel.ResultFailure})
			return api.Session{}, fmt.Errorf("%w: invalid credentials", api.ErrUnauthenticated)
		}
		return api.Session{}, fmt.Errorf("%w: account lookup failed", api.ErrUnavailable)
	}
	if user.PasswordHash == "" {
		_ = m.passwords.Verify(dummyPasswordHash, password)
		m.recordEvent(ctx, user.ID, api.ActionLoginFailure, auditmodel.TargetTypeIdentitySession, "", "login failed: passwordless account",
			accountSnapshot(user), &user, fingerprint, "passwordless",
			map[string]string{auditmodel.MetadataMethod: "password", auditmodel.MetadataResult: auditmodel.ResultFailure})
		return api.Session{}, fmt.Errorf("%w: invalid credentials", api.ErrUnauthenticated)
	}
	if err := m.passwords.Verify(user.PasswordHash, password); err != nil {
		m.recordEvent(ctx, user.ID, api.ActionLoginFailure, auditmodel.TargetTypeIdentitySession, "", "login failed: bad credentials",
			accountSnapshot(user), &user, fingerprint, "bad_credentials",
			map[string]string{auditmodel.MetadataMethod: "password", auditmodel.MetadataResult: auditmodel.ResultFailure})
		return api.Session{}, fmt.Errorf("%w: invalid credentials", api.ErrUnauthenticated)
	}
	if user.Status != statusActive {
		m.recordEvent(ctx, user.ID, api.ActionLoginFailure, auditmodel.TargetTypeIdentitySession, "", "login failed: account suspended",
			accountSnapshot(user), &user, fingerprint, "suspended",
			map[string]string{auditmodel.MetadataMethod: "password", auditmodel.MetadataResult: auditmodel.ResultFailure})
		return api.Session{}, fmt.Errorf("%w: account status %q", api.ErrDenied, user.Status)
	}
	// The account row read above is the credential snapshot this login proved.
	// Both the row write and the session insert are conditional on it, so a
	// password/email/status change that lands concurrently wins instead of
	// being overwritten by this stale read.
	snapshot := user
	user.LastLoginAt = m.deps.Now().UTC()
	user.UpdatedAt = user.LastLoginAt
	if _, err := m.deps.Registrar.Update(ctx, user, snapshot, false); err != nil {
		if errors.Is(err, api.ErrConflict) {
			return api.Session{}, fmt.Errorf("%w: credentials changed concurrently", api.ErrUnauthenticated)
		}
		return api.Session{}, classify(api.ErrUnavailable, err)
	}
	account, err := m.sessions.Issue(ctx, session.IssueRequest{UserID: user.ID, Snapshot: snapshot})
	if err != nil {
		if errors.Is(err, api.ErrConflict) {
			return api.Session{}, fmt.Errorf("%w: credentials changed concurrently", api.ErrUnauthenticated)
		}
		return api.Session{}, err
	}
	m.recordEvent(ctx, user.ID, api.ActionLoginSuccess, auditmodel.TargetTypeIdentitySession, account.ID, "login success",
		accountSnapshot(user), &user, withSessionRef(fingerprint, account.ID), "",
		map[string]string{auditmodel.MetadataMethod: "password", auditmodel.MetadataResult: auditmodel.ResultSuccess})
	m.recordLoginActivity(ctx, user.ID)
	return account, nil
}

// RequestCode issues one verification code for an anonymous flow.
//
// "change_email" is refused here unconditionally: those codes are bound to an
// account, a session and a credential snapshot and need a re-authenticated
// caller, so only RequestAccountCode can mint them. "reset_password" resolves
// the account first: an unknown, suspended or passwordless account gets the
// same challenge-shaped answer and the same shared throttle as a real one, but
// nothing is stored and no message leaves the process. "verify_email" is the
// pre-registration code and follows the registration switch and address rules.
// Every purpose is charged to the requesting peer's email_code_per_hour budget
// before it is dispatched, so no send path is reachable without paying it.
func (m *Module) RequestCode(ctx context.Context, target, channel, purpose string, fingerprint api.RequestFingerprint) (api.Challenge, error) {
	limits, err := m.ratePolicy(ctx)
	if err != nil {
		return api.Challenge{}, err
	}
	if err := m.allowPeerAttempt(ctx, "email_code", fingerprint.IP, limits.EmailCodePerHour, emailCodeAttemptWindow); err != nil {
		return api.Challenge{}, err
	}
	switch purpose {
	case verification.PurposeChangeEmail:
		return api.Challenge{}, fmt.Errorf("%w: change-email codes require an authenticated request", api.ErrUnauthenticated)
	case verification.PurposeResetPassword:
		return m.requestResetCode(ctx, target, channel)
	case purposeVerifyEmail:
		return m.requestRegistrationCode(ctx, target, channel)
	default:
		// The only remaining registered purpose is "login". An email target is
		// normalized exactly like registration stores it, so the issued code is
		// bound to the same canonical address LoginWithCode redeems.
		target = strings.TrimSpace(target)
		if channel == verification.ChannelEmail {
			target = normalizeEmail(target)
		}
		return m.codes.Issue(ctx, verification.Request{Target: target, Channel: channel, Purpose: purpose})
	}
}

// RequestAccountCode issues a code bound to the signed-in account and the
// caller's own session. "change_email" requires the current password (or a
// session re-authenticated within five minutes when the account has none);
// "verify_email" verifies the account's own unverified address and needs no
// second factor. The generated row copies the user id, session id and the
// credential snapshot (hash of the stored password hash), and Redeem refuses it
// unless the caller presents the very same binding. The send is charged to the
// caller's peer email_code_per_hour budget, like every anonymous send path.
func (m *Module) RequestAccountCode(ctx context.Context, userID, sessionID, target, channel, purpose, currentPassword string, fingerprint api.RequestFingerprint) (api.Challenge, error) {
	limits, err := m.ratePolicy(ctx)
	if err != nil {
		return api.Challenge{}, err
	}
	if err := m.allowPeerAttempt(ctx, "email_code", fingerprint.IP, limits.EmailCodePerHour, emailCodeAttemptWindow); err != nil {
		return api.Challenge{}, err
	}
	user, current, err := m.accountSession(ctx, userID, sessionID)
	if err != nil {
		return api.Challenge{}, err
	}
	switch purpose {
	case verification.PurposeChangeEmail:
		if err := m.authorizeProfileChange(user, current, currentPassword); err != nil {
			return api.Challenge{}, err
		}
		if channel != verification.ChannelEmail {
			return api.Challenge{}, fmt.Errorf("%w: email is required", api.ErrInvalid)
		}
		email := normalizeEmail(target)
		if email == "" {
			return api.Challenge{}, fmt.Errorf("%w: email is required", api.ErrInvalid)
		}
		if err := m.codes.ValidateEmail(email); err != nil {
			return api.Challenge{}, err
		}
		if email == user.Email {
			return api.Challenge{}, fmt.Errorf("%w: the new email must differ from the current address", api.ErrInvalid)
		}
		if err := m.assertEmailAllowed(ctx, email); err != nil {
			return api.Challenge{}, err
		}
		if err := m.assertEmailAvailable(ctx, email, user.ID); err != nil {
			return api.Challenge{}, err
		}
		return m.codes.Issue(ctx, verification.Request{
			UserID:         user.ID,
			SessionID:      current.ID,
			CredentialHash: credentialHash(user.PasswordHash),
			Target:         email,
			Channel:        verification.ChannelEmail,
			Purpose:        verification.PurposeChangeEmail,
		})
	case purposeVerifyEmail:
		if channel != verification.ChannelEmail {
			return api.Challenge{}, fmt.Errorf("%w: email is required", api.ErrInvalid)
		}
		email := normalizeEmail(target)
		if email == "" {
			email = user.Email
		}
		if email == "" || email != user.Email {
			return api.Challenge{}, fmt.Errorf("%w: verification codes are only issued for the account's own address", api.ErrInvalid)
		}
		if !user.EmailVerifiedAt.IsZero() {
			return api.Challenge{}, fmt.Errorf("%w: email is already verified", api.ErrInvalid)
		}
		return m.codes.Issue(ctx, verification.Request{
			UserID:         user.ID,
			SessionID:      current.ID,
			CredentialHash: credentialHash(user.PasswordHash),
			Target:         email,
			Channel:        verification.ChannelEmail,
			Purpose:        purposeVerifyEmail,
		})
	default:
		return api.Challenge{}, fmt.Errorf("%w: purpose %q is not an account-bound code", api.ErrInvalid, purpose)
	}
}

// LoginWithCode redeems a login code and issues a session. The peer address is
// charged to the login_ip_per_ten_minutes budget first, so a single address
// cannot walk the code space of many accounts; a spent budget is the same
// ErrRateLimited the password login returns.
func (m *Module) LoginWithCode(ctx context.Context, target, channel, code string, fingerprint api.RequestFingerprint) (api.Session, error) {
	target = strings.TrimSpace(target)
	// Email login targets are canonicalized the same way registration stores and
	// RequestCode binds them; an SMS phone target keeps its literal value.
	if channel == verification.ChannelEmail {
		target = normalizeEmail(target)
	}
	limits, err := m.ratePolicy(ctx)
	if err != nil {
		return api.Session{}, err
	}
	if err := m.allowPeerAttempt(ctx, "login_ip", fingerprint.IP, limits.LoginIPPerTenMinutes, loginAttemptWindow); err != nil {
		return api.Session{}, err
	}
	if err := m.codes.Redeem(ctx, verification.Request{
		Target: target, Channel: channel, Purpose: verification.PurposeLogin, Code: code,
	}); err != nil {
		return api.Session{}, uniformLoginFailure(err)
	}
	user, err := m.deps.Directory.UserByLogin(ctx, target)
	if err != nil {
		if errors.Is(err, api.ErrUnauthenticated) {
			return api.Session{}, fmt.Errorf("%w: invalid credentials", api.ErrUnauthenticated)
		}
		return api.Session{}, fmt.Errorf("%w: account lookup failed", api.ErrUnavailable)
	}
	if user.Status != statusActive {
		return api.Session{}, fmt.Errorf("%w: account status %q", api.ErrDenied, user.Status)
	}
	account, err := m.sessions.Issue(ctx, session.IssueRequest{UserID: user.ID, Snapshot: user})
	if err != nil {
		return api.Session{}, err
	}
	m.recordEvent(ctx, user.ID, api.ActionLoginSuccess, auditmodel.TargetTypeIdentitySession, account.ID, "login success",
		accountSnapshot(user), &user, withSessionRef(fingerprint, account.ID), "",
		map[string]string{auditmodel.MetadataMethod: channel, auditmodel.MetadataResult: auditmodel.ResultSuccess})
	m.recordLoginActivity(ctx, user.ID)
	return account, nil
}

// ChangePassword rotates the password and revokes every session atomically. The
// returned session replaces the one this device just lost.
func (m *Module) ChangePassword(ctx context.Context, userID, currentPassword, newPassword string) (api.Session, error) {
	user, err := m.deps.Directory.UserByID(ctx, strings.TrimSpace(userID))
	if err != nil {
		return api.Session{}, accountReadFailure(err)
	}
	if err := m.allowAttempt(ctx, "change_password", user.ID, passwordAttemptLimit, passwordAttemptWindow); err != nil {
		return api.Session{}, err
	}
	if err := m.passwords.Validate(user.Username, newPassword); err != nil {
		return api.Session{}, err
	}
	if err := m.passwords.Verify(user.PasswordHash, currentPassword); err != nil {
		return api.Session{}, fmt.Errorf("%w: invalid credentials", api.ErrUnauthenticated)
	}
	hash, err := m.passwords.Hash(newPassword)
	if err != nil {
		return api.Session{}, err
	}
	now := m.deps.Now().UTC()
	snapshot := user
	user.PasswordHash = hash
	user.UpdatedAt = now
	if _, err := m.deps.Registrar.Update(ctx, user, snapshot, true); err != nil {
		return api.Session{}, classify(api.ErrUnavailable, err)
	}
	return m.sessions.Issue(ctx, session.IssueRequest{UserID: user.ID, ReauthenticatedAt: now, Snapshot: user})
}

// ChangeEmail re-authenticates the caller, redeems the account+session+
// credential-bound change-email code and applies the new address, revoking every
// session in the same port call. The caller's own session is read from the
// session table, never from a value handed in by the transport.
func (m *Module) ChangeEmail(ctx context.Context, userID, sessionID, newEmail, code, currentPassword string) error {
	user, current, err := m.accountSession(ctx, userID, sessionID)
	if err != nil {
		return err
	}
	if err := m.authorizeProfileChange(user, current, currentPassword); err != nil {
		return err
	}
	email := normalizeEmail(newEmail)
	if email == "" {
		return fmt.Errorf("%w: email is required", api.ErrInvalid)
	}
	if err := m.codes.ValidateEmail(email); err != nil {
		return err
	}
	if email == user.Email {
		return fmt.Errorf("%w: the new email must differ from the current address", api.ErrInvalid)
	}
	if err := m.assertEmailAllowed(ctx, email); err != nil {
		return err
	}
	if err := m.assertEmailAvailable(ctx, email, user.ID); err != nil {
		return err
	}
	if err := m.codes.Redeem(ctx, verification.Request{
		UserID:         user.ID,
		SessionID:      current.ID,
		CredentialHash: credentialHash(user.PasswordHash),
		Target:         email,
		Channel:        verification.ChannelEmail,
		Purpose:        verification.PurposeChangeEmail,
		Code:           code,
	}); err != nil {
		return err
	}
	now := m.deps.Now().UTC()
	snapshot := user
	user.Email = email
	user.EmailVerifiedAt = now
	user.UpdatedAt = now
	if _, err := m.deps.Registrar.Update(ctx, user, snapshot, true); err != nil {
		return classify(api.ErrUnavailable, err)
	}
	return nil
}

// VerifyEmail redeems a "verify_email" code bound to the caller's own account
// and session and sets EmailVerifiedAt for the current address.
func (m *Module) VerifyEmail(ctx context.Context, userID, sessionID, code string) error {
	user, current, err := m.accountSession(ctx, userID, sessionID)
	if err != nil {
		return err
	}
	if user.Email == "" {
		return fmt.Errorf("%w: the account has no email address to verify", api.ErrInvalid)
	}
	if !user.EmailVerifiedAt.IsZero() {
		return fmt.Errorf("%w: email is already verified", api.ErrInvalid)
	}
	if err := m.codes.Redeem(ctx, verification.Request{
		UserID:         user.ID,
		SessionID:      current.ID,
		CredentialHash: credentialHash(user.PasswordHash),
		Target:         user.Email,
		Channel:        verification.ChannelEmail,
		Purpose:        purposeVerifyEmail,
		Code:           code,
	}); err != nil {
		return err
	}
	now := m.deps.Now().UTC()
	snapshot := user
	user.EmailVerifiedAt = now
	user.UpdatedAt = now
	if _, err := m.deps.Registrar.Update(ctx, user, snapshot, false); err != nil {
		return classify(api.ErrUnavailable, err)
	}
	return nil
}

// ResetPassword redeems an account+credential-bound reset code first and only
// then looks the account up; a wrong, spent, expired or unbound code and an
// unknown, suspended or passwordless account all answer with the same ErrInvalid
// ("invalid reset code"). The attempt budget is a KV counter keyed by the
// presented target, bumped before any lookup, so a real account and a target
// with no account reach ErrRateLimited at the same attempt and the limit is not
// an enumeration oracle. A successful redemption rotates the password and
// revokes every session in one CAS write.
func (m *Module) ResetPassword(ctx context.Context, target, code, newPassword string) error {
	target = strings.TrimSpace(target)
	channel := verification.ChannelEmail
	if !strings.Contains(target, "@") {
		channel = verification.ChannelSMS
	}
	if channel == verification.ChannelEmail {
		target = normalizeEmail(target)
	}
	// Validate and hash the new password before touching the code or the
	// attempt budget so a weak password does not spend either.
	hash, err := m.passwords.Hash(newPassword)
	if err != nil {
		return err
	}
	if err := m.allowAttempt(ctx, "reset", target, resetAttemptLimit, resetAttemptWindow); err != nil {
		return err
	}
	// Read the newest reset row before any account lookup: the row's own
	// binding (user id + credential snapshot) is what Redeem verifies, so the
	// account table is not consulted until the code has actually been spent.
	latest, found, err := m.deps.Codes.Latest(ctx, target, verification.PurposeResetPassword)
	if err != nil {
		return fmt.Errorf("%w: reset code lookup failed", api.ErrUnavailable)
	}
	if !found || latest.UserID == "" || latest.CredentialHash == "" {
		// No row (unknown / suspended / passwordless target) or a legacy unbound
		// row: the identical invalid answer, after the same attempt was counted.
		return fmt.Errorf("%w: invalid reset code", api.ErrInvalid)
	}
	if err := m.codes.Redeem(ctx, verification.Request{
		UserID:         latest.UserID,
		CredentialHash: latest.CredentialHash,
		Target:         latest.Target,
		Channel:        latest.Channel,
		Purpose:        verification.PurposeResetPassword,
		Code:           code,
	}); err != nil {
		// A code row that ran out of attempts is the same uniform answer as no
		// code at all; the KV counter above is the only rate-limit signal, and it
		// is keyed by the presented target, so it cannot single out real accounts.
		if errors.Is(err, api.ErrInvalid) || errors.Is(err, api.ErrRateLimited) {
			return fmt.Errorf("%w: invalid reset code", api.ErrInvalid)
		}
		return err
	}
	// The code is spent. Only now look the account up; every post-redeem
	// mismatch is the same invalid answer and leaves the password untouched.
	user, err := m.deps.Directory.UserByLogin(ctx, target)
	if err != nil {
		if errors.Is(err, api.ErrUnauthenticated) {
			return fmt.Errorf("%w: invalid reset code", api.ErrInvalid)
		}
		return fmt.Errorf("%w: account lookup failed", api.ErrUnavailable)
	}
	if user.ID != latest.UserID || user.Status != statusActive || user.PasswordHash == "" ||
		credentialHash(user.PasswordHash) != latest.CredentialHash {
		return fmt.Errorf("%w: invalid reset code", api.ErrInvalid)
	}
	snapshot := user
	user.PasswordHash = hash
	user.UpdatedAt = m.deps.Now().UTC()
	if _, err := m.deps.Registrar.Update(ctx, user, snapshot, true); err != nil {
		if errors.Is(err, api.ErrConflict) {
			return fmt.Errorf("%w: invalid reset code", api.ErrInvalid)
		}
		return classify(api.ErrUnavailable, err)
	}
	return nil
}

// BeginOAuth starts a PKCE authorization-code flow.
func (m *Module) BeginOAuth(ctx context.Context, request api.OAuthBegin) (api.AuthURL, error) {
	return m.federation.Start(ctx, oauth.BeginRequest{
		Provider:        request.Provider,
		ReauthUserID:    request.ReauthUserID,
		ReauthSessionID: request.ReauthSessionID,
		NextPath:        request.NextPath,
		AcceptedTerms:   request.AcceptedTerms,
	})
}

// CompleteOAuth finishes the flow. A binding is only ever reused, never merged by
// email: an unlinked provider identity either creates a fresh account (anonymous
// flow) or, when the flow began from a signed-in session, attaches to that
// existing account after re-authentication. A subject already bound to another
// account is refused with ErrConflict: there is no merge, takeover or relink.
func (m *Module) CompleteOAuth(ctx context.Context, request api.OAuthComplete) (api.Session, error) {
	result, err := m.federation.Exchange(ctx, oauth.ExchangeRequest{
		Provider: request.Provider,
		Code:     request.Code,
		State:    request.State,
	})
	if err != nil {
		return api.Session{}, err
	}
	binding, found, err := m.deps.Identities.FindByProvider(ctx, result.Provider, result.Subject)
	if err != nil {
		return api.Session{}, classify(api.ErrUnavailable, err)
	}
	if found {
		user, err := m.deps.Directory.UserByID(ctx, binding.UserID)
		if err != nil {
			return api.Session{}, accountReadFailure(err)
		}
		if user.Status != statusActive {
			return api.Session{}, fmt.Errorf("%w: account status %q", api.ErrDenied, user.Status)
		}
		reauthenticatedAt, err := m.reauthenticationOf(ctx, result, user.ID)
		if err != nil {
			return api.Session{}, err
		}
		account, err := m.sessions.Issue(ctx, session.IssueRequest{
			UserID: user.ID, Snapshot: user, ReauthenticatedAt: reauthenticatedAt,
		})
		if err != nil {
			return api.Session{}, err
		}
		m.recordEvent(ctx, user.ID, api.ActionOAuthLogin, auditmodel.TargetTypeIdentitySession, account.ID, "OAuth login success",
			accountSnapshot(user), &user, withSessionRef(request.Fingerprint, account.ID), "",
			map[string]string{auditmodel.MetadataMethod: result.Provider, auditmodel.MetadataResult: auditmodel.ResultSuccess})
		m.recordLoginActivity(ctx, user.ID)
		return account, nil
	}
	if result.ReauthUserID == "" || result.ReauthSessionID == "" {
		created, err := m.createFederatedAccount(ctx, result)
		if err != nil {
			return api.Session{}, err
		}
		account, err := m.sessions.Issue(ctx, session.IssueRequest{UserID: created.ID, Snapshot: created})
		if err != nil {
			return api.Session{}, err
		}
		m.recordEvent(ctx, created.ID, api.ActionOAuthLogin, auditmodel.TargetTypeIdentityUser, created.ID, "OAuth account registered",
			accountSnapshot(created), &created, withSessionRef(request.Fingerprint, account.ID), "",
			map[string]string{auditmodel.MetadataMethod: result.Provider, auditmodel.MetadataResult: auditmodel.ResultSuccess})
		m.recordLoginActivity(ctx, created.ID)
		return account, nil
	}
	bound, err := m.attachFederatedIdentity(ctx, result, request.CurrentPassword, request.Fingerprint)
	if err != nil {
		return api.Session{}, err
	}
	account, err := m.sessions.Issue(ctx, session.IssueRequest{
		UserID: bound.ID, Snapshot: bound, ReauthenticatedAt: m.deps.Now().UTC(),
	})
	if err != nil {
		return api.Session{}, err
	}
	return account, nil
}

// reauthenticationOf returns the timestamp that opens the five-minute
// passwordless reauthentication window when this OAuth flow began from a
// signed-in session of the very same account. An anonymous flow, another
// account's flow or a session that no longer exists opens nothing.
func (m *Module) reauthenticationOf(ctx context.Context, result oauth.Result, userID string) (time.Time, error) {
	if result.ReauthUserID == "" || result.ReauthUserID != userID || result.ReauthSessionID == "" {
		return time.Time{}, nil
	}
	current, err := m.deps.Sessions.ByID(ctx, result.ReauthSessionID)
	if err != nil {
		if errors.Is(err, api.ErrUnauthenticated) {
			return time.Time{}, nil
		}
		return time.Time{}, fmt.Errorf("%w: session lookup failed", api.ErrUnavailable)
	}
	now := m.deps.Now().UTC()
	if current.UserID != userID {
		return time.Time{}, nil
	}
	if !current.ExpiresAt.IsZero() && !now.Before(current.ExpiresAt) {
		return time.Time{}, nil
	}
	return now, nil
}

// createFederatedAccount creates the account and its identity binding for an
// unlinked provider subject. It refuses email-based takeover, refuses a
// provider address that is not verified, and applies the same admission rules
// as password registration: accepted terms and an open registration switch.
func (m *Module) createFederatedAccount(ctx context.Context, result oauth.Result) (api.User, error) {
	if result.Email == "" {
		return api.User{}, fmt.Errorf("%w: provider returned no email address", api.ErrDenied)
	}
	if result.EmailVerifiedAttested && !result.EmailVerified {
		// Only a signature-verified OIDC id_token attests the address. An
		// unverified id_token claim must never mint an account. The plain
		// OAuth2 userinfo path (Linux.do) has no signed email_verified claim at
		// all and keeps the pre-T2.4 semantics: the account is created, and
		// EmailVerifiedAt is set only when the provider profile says verified.
		return api.User{}, fmt.Errorf("%w: provider email is not verified", api.ErrDenied)
	}
	if !result.AcceptedTerms {
		return api.User{}, fmt.Errorf("%w: terms must be accepted", api.ErrInvalid)
	}
	enabled, err := m.registrationEnabled(ctx)
	if err != nil {
		return api.User{}, err
	}
	if !enabled {
		return api.User{}, fmt.Errorf("%w: self-registration is disabled", api.ErrDenied)
	}
	email := normalizeEmail(result.Email)
	if email == "" {
		return api.User{}, fmt.Errorf("%w: provider returned no email address", api.ErrDenied)
	}
	existing, err := m.deps.Directory.UserByLogin(ctx, email)
	if err != nil && !errors.Is(err, api.ErrUnauthenticated) {
		return api.User{}, fmt.Errorf("%w: account lookup failed", api.ErrUnavailable)
	}
	if err == nil && existing.ID != "" {
		return api.User{}, fmt.Errorf("%w: an account already uses this email; link it explicitly", api.ErrConflict)
	}
	now := m.deps.Now().UTC()
	userID, err := m.deps.NewID()
	if err != nil {
		return api.User{}, fmt.Errorf("%w: account id: %v", api.ErrUnavailable, err)
	}
	user := api.User{
		ID:          userID,
		Username:    federatedUsername(result.Provider, result.Subject, result.Username),
		Email:       email,
		DisplayName: displayNameOf(result.DisplayName, result.Username),
		AvatarMode:  api.AvatarModePreset,
		Role:        roleUser,
		Status:      statusActive,
		UserGroup:   userGroup,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if result.EmailVerified {
		user.EmailVerifiedAt = now
	}
	if err := m.deps.Registrar.Create(ctx, user); err != nil {
		return api.User{}, writeError(err)
	}
	m.signupHookBestEffort(ctx, user)
	identityID, err := m.deps.NewID()
	if err != nil {
		return api.User{}, fmt.Errorf("%w: identity id: %v", api.ErrUnavailable, err)
	}
	binding := api.Identity{
		ID:               identityID,
		UserID:           userID,
		Provider:         result.Provider,
		Subject:          result.Subject,
		ProviderUsername: result.Username,
		AvatarURL:        result.AvatarURL,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := m.deps.Identities.Upsert(ctx, binding); err != nil {
		// Another instance bound the same subject first: reuse that account
		// instead of failing the login (the link is unique, so this is safe).
		existing, found, findErr := m.deps.Identities.FindByProvider(ctx, result.Provider, result.Subject)
		if findErr != nil {
			return api.User{}, fmt.Errorf("%w: identity binding lookup failed", api.ErrUnavailable)
		}
		if found && existing.UserID != "" {
			existingUser, readErr := m.deps.Directory.UserByID(ctx, existing.UserID)
			if readErr != nil {
				return api.User{}, accountReadFailure(readErr)
			}
			return existingUser, nil
		}
		if errors.Is(err, api.ErrConflict) {
			return api.User{}, fmt.Errorf("%w: identity binding changed concurrently", api.ErrConflict)
		}
		// A raw driver or unknown failure is an unavailable store, never a
		// conflict: only an explicit uniqueness classification is a conflict.
		return api.User{}, fmt.Errorf("%w: identity binding could not be stored", api.ErrUnavailable)
	}
	return user, nil
}

// attachFederatedIdentity is the rebind completion branch: a flow that began
// from a signed-in session attaches the still-unbound provider identity to
// that existing account. It never creates a second account, never merges two
// accounts and never moves a binding off another account.
//
// Re-authentication gate (the same rule as the profile credential changes): a
// password account must present the current password; a passwordless account
// must hold a session re-authenticated within the profile step-up window.
//
// Recoverable-path invariant: attaching a provider identity never removes the
// account's existing password, email or other provider bindings and never
// revokes its sessions; this branch only adds, so it cannot orphan an account.
// A future detach/replace operation must refuse to drop the last login
// credential (password, email or another provider) until another recoverable
// credential exists; this branch has no detach path to enforce that on.
func (m *Module) attachFederatedIdentity(ctx context.Context, result oauth.Result, currentPassword string, fingerprint api.RequestFingerprint) (api.User, error) {
	account, current, err := m.accountSession(ctx, result.ReauthUserID, result.ReauthSessionID)
	if err != nil {
		return api.User{}, err
	}
	if err := m.authorizeProfileChange(account, current, currentPassword); err != nil {
		return api.User{}, err
	}
	now := m.deps.Now().UTC()
	identityID, err := m.deps.NewID()
	if err != nil {
		return api.User{}, fmt.Errorf("%w: identity id: %v", api.ErrUnavailable, err)
	}
	binding := api.Identity{
		ID:               identityID,
		UserID:           account.ID,
		Provider:         result.Provider,
		Subject:          result.Subject,
		ProviderUsername: result.Username,
		AvatarURL:        result.AvatarURL,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := m.deps.Identities.Upsert(ctx, binding); err != nil {
		// A concurrent winner already bound the subject. Re-read: a binding that
		// won for another account is an explicit conflict, never a takeover; one
		// already on this account is idempotent success.
		existing, found, lookupErr := m.deps.Identities.FindByProvider(ctx, result.Provider, result.Subject)
		if lookupErr != nil {
			return api.User{}, fmt.Errorf("%w: identity binding lookup failed", api.ErrUnavailable)
		}
		if found {
			if existing.UserID != account.ID {
				return api.User{}, fmt.Errorf("%w: provider identity already bound to another account", api.ErrConflict)
			}
			return account, nil
		}
		if errors.Is(err, api.ErrConflict) {
			return api.User{}, fmt.Errorf("%w: identity binding changed concurrently", api.ErrConflict)
		}
		return api.User{}, fmt.Errorf("%w: identity binding could not be stored", api.ErrUnavailable)
	}
	m.recordEvent(ctx, account.ID, api.ActionOAuthBind, auditmodel.TargetTypeIdentityUser, account.ID,
		"bound "+result.Provider+" identity", accountSnapshot(account), &account,
		withSessionRef(fingerprint, current.ID), "",
		map[string]string{auditmodel.MetadataMethod: result.Provider, auditmodel.MetadataResult: auditmodel.ResultSuccess})
	return account, nil
}

// PublicAuthUser projects the account's real bound identity. With no binding the
// provider and subject stay empty: the account is never dressed up as federated.
func (m *Module) PublicAuthUser(ctx context.Context, userID string) (api.PublicAuthUser, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return api.PublicAuthUser{}, fmt.Errorf("%w: user id is required", api.ErrInvalid)
	}
	bindings, err := m.deps.Identities.ListByUser(ctx, userID)
	if err != nil {
		return api.PublicAuthUser{}, classify(api.ErrUnavailable, err)
	}
	projection := api.PublicAuthUser{UserID: userID}
	if len(bindings) > 0 {
		projection.Provider = bindings[0].Provider
		projection.Subject = bindings[0].Subject
	}
	return projection, nil
}

// PublicSettings projects the public login configuration for callers that have
// no session yet. Available is the only constant: the endpoint exists. Every
// other fact comes from the injected deps — the account count for the bootstrap
// state, the registration gate for the switch, the effective registration
// policy (the same helper admission uses, so settings and admission never
// disagree; both the first-account bootstrap and later registrations share it)
// and the provider table for the federated login choices. A directory read
// failure is a persistence error so the surface answers unavailable instead of
// publishing a guessed policy.
func (m *Module) PublicSettings(ctx context.Context) (api.PublicAuthSettings, error) {
	count, err := m.deps.Directory.UserCount(ctx)
	if err != nil {
		return api.PublicAuthSettings{}, fmt.Errorf("%w: account count: %v", api.ErrUnavailable, err)
	}
	firstUser := count == 0

	policy, err := m.effectiveRegistrationPolicy(ctx)
	if err != nil {
		return api.PublicAuthSettings{}, err
	}

	// The first account is always admitted (it bootstraps the administrator
	// without consulting the switch). After that the gate decides, and a
	// missing or failing gate reads as closed rather than failing the public
	// endpoint itself.
	allowRegister := firstUser
	if !firstUser && m.deps.RegistrationGate != nil {
		if enabled, gateErr := m.deps.RegistrationGate(ctx); gateErr == nil {
			allowRegister = enabled
		}
	}

	settings := api.PublicAuthSettings{
		Available:                     true,
		FirstUser:                     firstUser,
		AllowRegister:                 allowRegister,
		RequireEmailOnRegister:        policy.RequireEmail,
		RequireVerificationOnRegister: policy.RequireVerification,
		EmailRecoveryEnabled:          true,
		LoginMethods:                  []string{"password"},
		LoginMode:                     policy.LoginMode,
		AgreementTitle:                policy.AgreementTitle,
		AgreementContent:              policy.AgreementContent,
		LinuxDOEnabled:                policy.LinuxDOEnabled,
		OIDCProviders:                 make([]api.OidcProviderView, 0, len(m.deps.Providers)),
	}
	for _, provider := range m.deps.Providers {
		if provider.Issuer != "" || provider.JWKSURL != "" {
			settings.OIDCProviders = append(settings.OIDCProviders, api.OidcProviderView{
				ID: provider.Name, Label: provider.Name,
			})
		}
	}
	return settings, nil
}

// Profile reads the self-service account projection.
func (m *Module) Profile(ctx context.Context, userID string) (api.Profile, error) {
	user, err := m.deps.Directory.UserByID(ctx, strings.TrimSpace(userID))
	if err != nil {
		return api.Profile{}, accountReadFailure(err)
	}
	projection := m.project(user)
	bindings, err := m.deps.Identities.ListByUser(ctx, user.ID)
	if err != nil {
		return api.Profile{}, classify(api.ErrUnavailable, err)
	}
	if len(bindings) > 0 {
		projection.IdentityProvider = bindings[0].Provider
	}
	return projection, nil
}

// UpdateAvatar validates and normalizes the image, bumps the avatar metadata and
// returns the retyped PNG for the storage adapter.
func (m *Module) UpdateAvatar(ctx context.Context, userID string, data []byte) (api.Profile, error) {
	user, err := m.deps.Directory.UserByID(ctx, strings.TrimSpace(userID))
	if err != nil {
		return api.Profile{}, accountReadFailure(err)
	}
	if _, err := m.avatar.Validate(data); err != nil {
		return api.Profile{}, err
	}
	normalized, err := m.avatar.Normalize(data)
	if err != nil {
		return api.Profile{}, err
	}
	snapshot := user
	user.AvatarMode = api.AvatarModeUpload
	user.AvatarPreset = ""
	user.AvatarVersion++
	user.UpdatedAt = m.deps.Now().UTC()
	if _, err := m.deps.Registrar.Update(ctx, user, snapshot, false); err != nil {
		return api.Profile{}, classify(api.ErrUnavailable, err)
	}
	projection := m.project(user)
	projection.Avatar = normalized
	return projection, nil
}

// SelectAvatarPreset switches the account avatar to a built-in preset. The
// uploaded image leaves the projection; the surface adapter removes the
// versioned avatar object after the write commits.
func (m *Module) SelectAvatarPreset(ctx context.Context, userID, preset string) (api.Profile, error) {
	user, err := m.deps.Directory.UserByID(ctx, strings.TrimSpace(userID))
	if err != nil {
		return api.Profile{}, accountReadFailure(err)
	}
	preset = strings.TrimSpace(preset)
	if !api.AvatarPreset(preset).IsKnown() {
		return api.Profile{}, fmt.Errorf("%w: unknown avatar preset %q", api.ErrInvalid, preset)
	}
	snapshot := user
	user.AvatarMode = api.AvatarModePreset
	user.AvatarPreset = preset
	user.AvatarVersion++
	user.UpdatedAt = m.deps.Now().UTC()
	if _, err := m.deps.Registrar.Update(ctx, user, snapshot, false); err != nil {
		return api.Profile{}, classify(api.ErrUnavailable, err)
	}
	m.recordEvent(ctx, user.ID, api.ActionAvatarPreset, auditmodel.TargetTypeIdentityUser, user.ID,
		"avatar preset selected", accountSnapshot(user), &user, api.RequestFingerprint{}, "",
		map[string]string{auditmodel.MetadataMethod: preset, auditmodel.MetadataResult: auditmodel.ResultSuccess})
	return m.project(user), nil
}

// ResetAvatar restores the default preset avatar; it is the default preset
// selection and clears the uploaded image the same way.
func (m *Module) ResetAvatar(ctx context.Context, userID string) (api.Profile, error) {
	return m.SelectAvatarPreset(ctx, userID, string(api.DefaultAvatarPreset))
}

// Logout revokes every session of the account.
func (m *Module) Logout(ctx context.Context, userID string, fingerprint api.RequestFingerprint) error {
	m.recordEvent(ctx, userID, api.ActionLogout, auditmodel.TargetTypeIdentitySession, "", "logout",
		userID, nil, fingerprint, "",
		map[string]string{auditmodel.MetadataMethod: "session", auditmodel.MetadataResult: auditmodel.ResultSuccess})
	return m.sessions.RevokeAll(ctx, userID, "logout")
}

func (m *Module) project(user api.User) api.Profile {
	return api.Profile{
		UserID:        user.ID,
		Username:      user.Username,
		Email:         user.Email,
		EmailVerified: !user.EmailVerifiedAt.IsZero(),
		DisplayName:   user.DisplayName,
		Role:          user.Role,
		Status:        user.Status,
		AvatarMode:    user.AvatarMode,
		AvatarPreset:  user.AvatarPreset,
		AvatarVersion: user.AvatarVersion,
		IsPromoter:    user.IsPromoter,
		CreatedAt:     user.CreatedAt,
		LastLoginAt:   user.LastLoginAt,
	}
}

func (m *Module) assertEmailAllowed(ctx context.Context, email string) error {
	if err := m.codes.ValidateEmail(email); err != nil {
		return err
	}
	allowed, err := m.deps.Mail.EmailAllowed(ctx, email)
	if err != nil {
		return fmt.Errorf("%w: email policy unavailable", api.ErrUnavailable)
	}
	if !allowed {
		return fmt.Errorf("%w: email domain is not allowed", api.ErrDenied)
	}
	return nil
}

// assertEmailAvailable refuses an address that already belongs to another
// account. It is the readable early answer; the unique index on users.email
// stays the actual arbiter of a race.
func (m *Module) assertEmailAvailable(ctx context.Context, email, selfUserID string) error {
	existing, err := m.deps.Directory.UserByLogin(ctx, email)
	if err != nil {
		if errors.Is(err, api.ErrUnauthenticated) {
			return nil
		}
		return fmt.Errorf("%w: account lookup failed", api.ErrUnavailable)
	}
	if existing.ID != "" && existing.ID != selfUserID {
		return fmt.Errorf("%w: email is already registered", api.ErrConflict)
	}
	return nil
}

// registrationEnabled reads the sms_email_registration switch through the
// injected gate. An absent gate is fail-closed for every account after the
// first: a wiring omission must not silently reopen self-registration.
func (m *Module) registrationEnabled(ctx context.Context) (bool, error) {
	if m.deps.RegistrationGate == nil {
		return false, nil
	}
	enabled, err := m.deps.RegistrationGate(ctx)
	if err != nil {
		return false, fmt.Errorf("%w: registration policy unavailable", api.ErrUnavailable)
	}
	return enabled, nil
}

// requestRegistrationCode handles the anonymous pre-registration "verify_email"
// code. It is only issued while self-registration is possible for the address:
// first-account bootstrap or an open switch, an address not yet in use, and the
// effective registration policy actually requires a verification code. When the
// verification-code switch is off the request fails closed with ErrDenied, so a
// disabled system does not keep mailing registration codes.
func (m *Module) requestRegistrationCode(ctx context.Context, target, channel string) (api.Challenge, error) {
	if channel != verification.ChannelEmail {
		return api.Challenge{}, fmt.Errorf("%w: registration verification is email-only", api.ErrInvalid)
	}
	email := normalizeEmail(target)
	if err := m.codes.ValidateEmail(email); err != nil {
		return api.Challenge{}, err
	}
	count, err := m.deps.Directory.UserCount(ctx)
	if err != nil {
		return api.Challenge{}, fmt.Errorf("%w: account count: %v", api.ErrUnavailable, err)
	}
	if count > 0 {
		enabled, err := m.registrationEnabled(ctx)
		if err != nil {
			return api.Challenge{}, err
		}
		if !enabled {
			return api.Challenge{}, fmt.Errorf("%w: self-registration is disabled", api.ErrDenied)
		}
	}
	if err := m.assertEmailAvailable(ctx, email, ""); err != nil {
		return api.Challenge{}, err
	}
	policy, err := m.effectiveRegistrationPolicy(ctx)
	if err != nil {
		return api.Challenge{}, err
	}
	if !policy.RequireVerification {
		return api.Challenge{}, fmt.Errorf("%w: verification code is disabled", api.ErrDenied)
	}
	return m.codes.Issue(ctx, verification.Request{Target: email, Channel: verification.ChannelEmail, Purpose: purposeVerifyEmail})
}

// requestResetCode treats unknown, suspended and passwordless accounts exactly
// like a real account up to the point of storing or sending: the challenge shape
// and the shared throttle are identical, but nothing is persisted and no mail
// leaves the process.
func (m *Module) requestResetCode(ctx context.Context, target, channel string) (api.Challenge, error) {
	target = strings.TrimSpace(target)
	if channel == verification.ChannelEmail {
		target = normalizeEmail(target)
	}
	user, err := m.deps.Directory.UserByLogin(ctx, target)
	fake := false
	switch {
	case err != nil && errors.Is(err, api.ErrUnauthenticated):
		fake = true
	case err != nil:
		return api.Challenge{}, fmt.Errorf("%w: account lookup failed", api.ErrUnavailable)
	case user.Status != statusActive || user.PasswordHash == "":
		fake = true
	}
	if fake {
		return m.codes.Issue(ctx, verification.Request{
			Target: target, Channel: channel, Purpose: verification.PurposeResetPassword, Fake: true,
		})
	}
	return m.codes.Issue(ctx, verification.Request{
		UserID:         user.ID,
		CredentialHash: credentialHash(user.PasswordHash),
		Target:         target,
		Channel:        channel,
		Purpose:        verification.PurposeResetPassword,
	})
}

// accountSession resolves the caller's active account and its own stored
// session. A session id that is missing, expired or belongs to another account
// is one uniform ErrUnauthenticated; a suspended account is ErrDenied.
func (m *Module) accountSession(ctx context.Context, userID, sessionID string) (api.User, api.Session, error) {
	user, err := m.deps.Directory.UserByID(ctx, strings.TrimSpace(userID))
	if err != nil {
		if errors.Is(err, api.ErrUnauthenticated) {
			return api.User{}, api.Session{}, fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
		}
		return api.User{}, api.Session{}, fmt.Errorf("%w: account lookup failed", api.ErrUnavailable)
	}
	if user.Status != statusActive {
		return api.User{}, api.Session{}, fmt.Errorf("%w: account status %q", api.ErrDenied, user.Status)
	}
	current, err := m.deps.Sessions.ByID(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		if errors.Is(err, api.ErrUnauthenticated) {
			return api.User{}, api.Session{}, fmt.Errorf("%w: session not found", api.ErrUnauthenticated)
		}
		return api.User{}, api.Session{}, fmt.Errorf("%w: session lookup failed", api.ErrUnavailable)
	}
	now := m.deps.Now().UTC()
	if current.UserID != user.ID {
		return api.User{}, api.Session{}, fmt.Errorf("%w: session does not belong to the account", api.ErrUnauthenticated)
	}
	if !current.ExpiresAt.IsZero() && !now.Before(current.ExpiresAt) {
		return api.User{}, api.Session{}, fmt.Errorf("%w: session expired", api.ErrUnauthenticated)
	}
	return user, current, nil
}

// authorizeProfileChange is the re-authentication rule of the profile email
// flows: an account with a password must present it; an account without one
// must hold a session re-authenticated within profileReauthenticationTTL.
func (m *Module) authorizeProfileChange(user api.User, current api.Session, currentPassword string) error {
	if user.PasswordHash != "" {
		if err := m.passwords.Verify(user.PasswordHash, currentPassword); err != nil {
			return fmt.Errorf("%w: current password is incorrect", api.ErrUnauthenticated)
		}
		return nil
	}
	now := m.deps.Now().UTC()
	if current.ReauthenticatedAt.IsZero() || current.ReauthenticatedAt.After(now) ||
		!current.ReauthenticatedAt.Add(profileReauthenticationTTL).After(now) {
		return fmt.Errorf("%w: reauthentication required", api.ErrUnauthenticated)
	}
	return nil
}

// credentialHash is the credential snapshot a bound code carries. It covers the
// stored password hash only: a password rotation changes the snapshot and
// retires every outstanding change-email or reset code, while the bcrypt hash
// itself never leaves the account row for a verification record.
func credentialHash(passwordHash string) string {
	sum := sha256.Sum256([]byte(passwordHash))
	return hex.EncodeToString(sum[:])
}

// ratePolicy resolves the identity rate-limit policy. A missing or failing
// store falls back to the built-in legacy defaults inside the policy facade.
func (m *Module) ratePolicy(ctx context.Context) (api.IdentityPolicy, error) {
	limits, _, err := m.rates.Policy(ctx)
	if err != nil {
		return api.IdentityPolicy{}, fmt.Errorf("%w: rate policy unavailable", api.ErrUnavailable)
	}
	return limits, nil
}

// GetPolicy reads the current identity rate-limit policy and its revision.
func (m *Module) GetPolicy(ctx context.Context) (api.IdentityPolicy, int64, error) {
	return m.rates.Policy(ctx)
}

// SavePolicy validates, normalizes and persists one identity rate-limit policy
// document under CAS, returning the new revision.
func (m *Module) SavePolicy(ctx context.Context, actorID string, limits api.IdentityPolicy, expectedRevision int64) (int64, error) {
	return m.rates.SavePolicy(ctx, actorID, limits, expectedRevision)
}

// ResetPolicy restores the built-in default identity rate-limit policy under CAS.
func (m *Module) ResetPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return m.rates.ResetPolicy(ctx, actorID, expectedRevision)
}

// allowAttempt bumps the shared KV attempt counter of one scope+subject and
// refuses the request once the budget is spent. It fails closed when the counter
// is unavailable. The subject is always the value the caller presented (never
// an account id resolved from it), so the threshold itself reveals nothing.
func (m *Module) allowAttempt(ctx context.Context, scope, subject string, limit int64, window time.Duration) error {
	count, err := m.deps.KV.Increment(ctx, "bashart:identity:attempt:"+scope+":"+subject, window)
	if err != nil {
		return fmt.Errorf("%w: rate limiter unavailable", api.ErrUnavailable)
	}
	if count > limit {
		return fmt.Errorf("%w: too many attempts", api.ErrRateLimited)
	}
	return nil
}

// allowPeerAttempt applies one per-peer-address budget. An empty address means
// the caller had no transport request (an in-process caller, or a surface that
// recorded no peer): the dimension is skipped rather than collapsed into one
// shared "unknown" bucket that every process-local caller would drain. HTTP
// callers always carry a peer address (RemoteAddr), so the budget is real on
// the wire; the account- or target-scoped budgets still apply to in-process
// callers.
func (m *Module) allowPeerAttempt(ctx context.Context, scope, ip string, limit int64, window time.Duration) error {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return nil
	}
	return m.allowAttempt(ctx, scope, ip, limit, window)
}

// requireDeps validates the whole dependency statement before anything is built.
func requireDeps(deps api.Deps) error {
	missing := ""
	switch {
	case deps.Directory == nil:
		missing = "Directory"
	case deps.Registrar == nil:
		missing = "Registrar"
	case deps.Sessions == nil:
		missing = "Sessions"
	case deps.Identities == nil:
		missing = "Identities"
	case deps.Codes == nil:
		missing = "Codes"
	case deps.States == nil:
		missing = "States"
	case deps.KV == nil:
		missing = "KV"
	case deps.Mail == nil:
		missing = "Mail"
	case deps.Policy == nil:
		missing = "Policy"
	case deps.Audit == nil:
		missing = "Audit"
	case deps.Admin == nil:
		missing = "Admin"
	case deps.Now == nil:
		missing = "Now"
	case deps.NewID == nil:
		missing = "NewID"
	case deps.Fetch == nil:
		missing = "Fetch"
	case len(deps.Providers) == 0:
		missing = "Providers"
	case len(deps.Scopes) == 0:
		missing = "Scopes"
	case len(deps.GrantKeys) == 0:
		missing = "GrantKeys"
	}
	if missing == "" {
		return nil
	}
	return errclass.NewError(errclass.ClassInternal, "identity.wiring", "api.Deps."+missing+" is required")
}

func wiringError(err error) error {
	return errclass.Wrap(errclass.ClassInternal, "identity.wiring", "identity subpackage could not be built", err)
}

func classify(sentinel, cause error) error {
	if cause == nil {
		return nil
	}
	if isSentinel(cause) {
		return cause
	}
	return fmt.Errorf("%w: %v", sentinel, cause)
}

// accountReadFailure classifies a directory read failure. A missing account
// keeps the uniform unauthenticated answer callers already branch on; every
// other failure is a persistence error and must surface as unavailable instead
// of masquerading as a missing credential or account.
func accountReadFailure(err error) error {
	if errors.Is(err, api.ErrUnauthenticated) {
		return fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
	}
	return fmt.Errorf("%w: account lookup failed", api.ErrUnavailable)
}

// writeError preserves an adapter's classification of a write failure without
// inventing a conflict: only an explicit sentinel (in practice api.ErrConflict
// from a structured uniqueness violation) keeps its class; a raw or unknown
// persistence failure is unavailable.
func writeError(err error) error {
	if err == nil {
		return nil
	}
	if isSentinel(err) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrUnavailable, err)
}

func isSentinel(err error) bool {
	for _, known := range []error{
		api.ErrInvalid, api.ErrUnauthenticated, api.ErrDenied,
		api.ErrConflict, api.ErrRateLimited, api.ErrUnavailable,
	} {
		if errors.Is(err, known) {
			return true
		}
	}
	return false
}

func uniformLoginFailure(err error) error {
	if errors.Is(err, api.ErrRateLimited) || errors.Is(err, api.ErrUnavailable) {
		return err
	}
	return fmt.Errorf("%w: invalid credentials", api.ErrUnauthenticated)
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func displayNameOf(displayName, fallback string) string {
	name := strings.TrimSpace(displayName)
	if name == "" {
		return fallback
	}
	return name
}

// federatedUsername derives a stable, shape-valid username from the provider
// subject, so two subjects of one provider can never collide.
func federatedUsername(provider, subject, hint string) string {
	prefix := sanitizeUsername(hint)
	if len(prefix) < 2 {
		prefix = sanitizeUsername(provider)
	}
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	if prefix == "" {
		prefix = "u"
	}
	sum := sha256.Sum256([]byte(provider + "|" + subject))
	return prefix + "_" + hex.EncodeToString(sum[:4])
}

func sanitizeUsername(in string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(in) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '-':
			out.WriteRune(r)
		default:
			continue
		}
		if out.Len() >= 32 {
			break
		}
	}
	return out.String()
}

func grantKeys(secrets [][]byte) []workergrant.Key {
	if len(secrets) == 0 {
		return nil
	}
	out := make([]workergrant.Key, 0, len(secrets))
	for _, secret := range secrets {
		out = append(out, workergrant.Key{Secret: secret})
	}
	return out
}

// The three adapters below join the ports this capability receives separately into
// the single port surface each invariant subpackage declares. They are stateless
// embeddings: the module root is the one place that knows which api interface
// plays which narrow port (G3), so the subpackages keep one interface each.
type sessionPorts struct {
	api.Directory
	api.Sessions
}

type verificationPorts struct {
	api.Codes
	api.KV
	api.Mail
}
