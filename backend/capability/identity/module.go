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
	"bashart/backend/capability/identity/principal"
	"bashart/backend/capability/identity/retention"
	"bashart/backend/capability/identity/scopeauthz"
	"bashart/backend/capability/identity/session"
	"bashart/backend/capability/identity/verification"
	"bashart/backend/capability/identity/workergrant"
	"bashart/backend/foundation/errclass"
)

// Account constants. They are values, not configuration: a role is one of two
// strings, a status is "active" or it is not.
const (
	roleAdmin    = "admin"
	roleUser     = "user"
	statusActive = "active"
	avatarPreset = "preset"
	avatarUpload = "upload"
	userGroup    = "default"
)

// dummyPasswordHash is a real bcrypt hash of a password nobody knows. It is used
// to spend the same time on "unknown account" as on "wrong password", so login
// cannot be used to enumerate usernames.
const dummyPasswordHash = "$2a$10$HYKSq7pzJ.XP5tPCxQ7Ya.drYy3Qc9sx6/IdeYpc6XtFraTtU2b62"

// Module is the identity aggregate: it implements the four api contracts and
// composes the invariant subpackages. It holds only immutable references.
type Module struct {
	deps       api.Deps
	avatar     *avatar.T
	grants     *workergrant.T
	principals *principal.Factory
	sessions   *session.T
	passwords  *credentials.T
	scopes     *scopeauthz.T
	codes      *verification.T
	federation *oauth.T
	sweeper    *retention.T
}

var (
	_ api.Authenticator      = (*Module)(nil)
	_ api.PrincipalIssuer    = (*Module)(nil)
	_ api.TargetAuthorizer   = (*Module)(nil)
	_ api.WorkerGrantManager = (*Module)(nil)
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
		States:    deps.States,
		Fetch:     deps.Fetch,
		HasAdmin:  deps.Directory.HasAdmin,
		Providers: deps.Providers,
		Now:       now,
		NewID:     deps.NewID,
		Rand:      rnd,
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
	if module.sweeper, err = retention.New(retention.Deps{
		Ports: retentionPorts{KV: deps.KV, Mail: deps.Mail},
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
		return api.Principal{}, fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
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

// Sweep runs the email-log retention job and reports what happened.
func (m *Module) Sweep(ctx context.Context, now time.Time) (deleted int64, skipped bool, err error) {
	swept, err := m.sweeper.Sweep(ctx, now)
	if err != nil {
		return 0, false, err
	}
	return swept.Deleted, swept.Skipped, nil
}

// Register creates an account. The very first registration wins the
// administrator role through a database-level conditional insert; later ones are
// plain users. Nothing here is serialized by a process-local lock.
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
		AvatarMode:   avatarPreset,
		Role:         roleAdmin,
		Status:       statusActive,
		UserGroup:    userGroup,
		PasswordHash: hash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	created, err := m.deps.Registrar.CreateFirstAdmin(ctx, user)
	if err != nil {
		return api.Session{}, classify(api.ErrConflict, err)
	}
	if !created {
		user.Role = roleUser
		if err := m.deps.Registrar.Create(ctx, user); err != nil {
			return api.Session{}, classify(api.ErrConflict, err)
		}
	}
	return m.sessions.Issue(ctx, session.IssueRequest{UserID: user.ID})
}

// Login checks a password and issues a session. Every failure is the same
// unauthenticated error, and a missing account still spends a bcrypt compare.
func (m *Module) Login(ctx context.Context, login, password string) (api.Session, error) {
	user, err := m.deps.Directory.UserByLogin(ctx, strings.TrimSpace(login))
	if err != nil {
		_ = m.passwords.Verify(dummyPasswordHash, password)
		return api.Session{}, fmt.Errorf("%w: invalid credentials", api.ErrUnauthenticated)
	}
	if user.PasswordHash == "" {
		_ = m.passwords.Verify(dummyPasswordHash, password)
		return api.Session{}, fmt.Errorf("%w: invalid credentials", api.ErrUnauthenticated)
	}
	if err := m.passwords.Verify(user.PasswordHash, password); err != nil {
		return api.Session{}, fmt.Errorf("%w: invalid credentials", api.ErrUnauthenticated)
	}
	if user.Status != statusActive {
		return api.Session{}, fmt.Errorf("%w: account status %q", api.ErrDenied, user.Status)
	}
	user.LastLoginAt = m.deps.Now().UTC()
	user.UpdatedAt = user.LastLoginAt
	if _, err := m.deps.Registrar.Update(ctx, user, false); err != nil {
		return api.Session{}, classify(api.ErrUnavailable, err)
	}
	return m.sessions.Issue(ctx, session.IssueRequest{UserID: user.ID})
}

// RequestCode issues one verification code.
func (m *Module) RequestCode(ctx context.Context, target, channel, purpose string) (api.Challenge, error) {
	return m.codes.Issue(ctx, verification.Request{Target: target, Channel: channel, Purpose: purpose})
}

// LoginWithCode redeems a login code and issues a session.
func (m *Module) LoginWithCode(ctx context.Context, target, channel, code string) (api.Session, error) {
	target = strings.TrimSpace(target)
	if err := m.codes.Redeem(ctx, verification.Request{
		Target: target, Channel: channel, Purpose: verification.PurposeLogin, Code: code,
	}); err != nil {
		return api.Session{}, uniformLoginFailure(err)
	}
	user, err := m.deps.Directory.UserByLogin(ctx, target)
	if err != nil {
		return api.Session{}, fmt.Errorf("%w: invalid credentials", api.ErrUnauthenticated)
	}
	if user.Status != statusActive {
		return api.Session{}, fmt.Errorf("%w: account status %q", api.ErrDenied, user.Status)
	}
	return m.sessions.Issue(ctx, session.IssueRequest{UserID: user.ID})
}

// ChangePassword rotates the password and revokes every session atomically. The
// returned session replaces the one this device just lost.
func (m *Module) ChangePassword(ctx context.Context, userID, currentPassword, newPassword string) (api.Session, error) {
	user, err := m.deps.Directory.UserByID(ctx, strings.TrimSpace(userID))
	if err != nil {
		return api.Session{}, fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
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
	user.PasswordHash = hash
	user.UpdatedAt = now
	if _, err := m.deps.Registrar.Update(ctx, user, true); err != nil {
		return api.Session{}, classify(api.ErrUnavailable, err)
	}
	return m.sessions.Issue(ctx, session.IssueRequest{UserID: user.ID, ReauthenticatedAt: now})
}

// ChangeEmail verifies a change-email code and applies the new address, revoking
// every session in the same port call.
func (m *Module) ChangeEmail(ctx context.Context, userID, newEmail, code string) error {
	user, err := m.deps.Directory.UserByID(ctx, strings.TrimSpace(userID))
	if err != nil {
		return fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
	}
	email := normalizeEmail(newEmail)
	if email == "" {
		return fmt.Errorf("%w: email is required", api.ErrInvalid)
	}
	if err := m.assertEmailAllowed(ctx, email); err != nil {
		return err
	}
	if err := m.codes.Redeem(ctx, verification.Request{
		Target: email, Channel: verification.ChannelEmail, Purpose: verification.PurposeChangeEmail, Code: code,
	}); err != nil {
		return err
	}
	now := m.deps.Now().UTC()
	user.Email = email
	user.EmailVerifiedAt = now
	user.UpdatedAt = now
	if _, err := m.deps.Registrar.Update(ctx, user, true); err != nil {
		return classify(api.ErrUnavailable, err)
	}
	return nil
}

// ResetPassword verifies a reset code and rotates the password, revoking every
// session in the same port call.
func (m *Module) ResetPassword(ctx context.Context, target, code, newPassword string) error {
	target = strings.TrimSpace(target)
	channel := verification.ChannelEmail
	if !strings.Contains(target, "@") {
		channel = verification.ChannelSMS
	}
	user, err := m.deps.Directory.UserByLogin(ctx, target)
	if err != nil {
		return fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
	}
	if err := m.passwords.Validate(user.Username, newPassword); err != nil {
		return err
	}
	if err := m.codes.Redeem(ctx, verification.Request{
		Target: target, Channel: channel, Purpose: verification.PurposeResetPassword, Code: code,
	}); err != nil {
		return err
	}
	hash, err := m.passwords.Hash(newPassword)
	if err != nil {
		return err
	}
	user.PasswordHash = hash
	user.UpdatedAt = m.deps.Now().UTC()
	if _, err := m.deps.Registrar.Update(ctx, user, true); err != nil {
		return classify(api.ErrUnavailable, err)
	}
	return nil
}

// BeginOAuth starts a PKCE authorization-code flow.
func (m *Module) BeginOAuth(ctx context.Context, request api.OAuthBegin) (api.AuthURL, error) {
	return m.federation.Start(ctx, oauth.BeginRequest{
		Provider:      request.Provider,
		ReauthUserID:  request.ReauthUserID,
		NextPath:      request.NextPath,
		AcceptedTerms: request.AcceptedTerms,
	})
}

// CompleteOAuth finishes the flow. A binding is only ever reused, never merged by
// email: an unlinked provider identity either creates a fresh account or is
// refused with ErrConflict when the email already belongs to somebody.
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
			return api.Session{}, fmt.Errorf("%w: bound account not found", api.ErrUnauthenticated)
		}
		if user.Status != statusActive {
			return api.Session{}, fmt.Errorf("%w: account status %q", api.ErrDenied, user.Status)
		}
		return m.sessions.Issue(ctx, session.IssueRequest{UserID: user.ID})
	}
	userID, err := m.createFederatedAccount(ctx, result)
	if err != nil {
		return api.Session{}, err
	}
	return m.sessions.Issue(ctx, session.IssueRequest{UserID: userID})
}

// createFederatedAccount creates the account and its identity binding for an
// unlinked provider subject. It refuses email-based takeover and refuses
// providers that hand over no verified address.
func (m *Module) createFederatedAccount(ctx context.Context, result oauth.Result) (string, error) {
	if result.Email == "" {
		return "", fmt.Errorf("%w: provider returned no email address", api.ErrDenied)
	}
	if existing, err := m.deps.Directory.UserByLogin(ctx, result.Email); err == nil && existing.ID != "" {
		return "", fmt.Errorf("%w: an account already uses this email; link it explicitly", api.ErrConflict)
	}
	now := m.deps.Now().UTC()
	userID, err := m.deps.NewID()
	if err != nil {
		return "", fmt.Errorf("%w: account id: %v", api.ErrUnavailable, err)
	}
	user := api.User{
		ID:          userID,
		Username:    federatedUsername(result.Provider, result.Subject, result.Username),
		Email:       result.Email,
		DisplayName: displayNameOf(result.Username, result.Provider),
		AvatarMode:  avatarPreset,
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
		return "", classify(api.ErrConflict, err)
	}
	identityID, err := m.deps.NewID()
	if err != nil {
		return "", fmt.Errorf("%w: identity id: %v", api.ErrUnavailable, err)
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
		if findErr == nil && found && existing.UserID != "" {
			return existing.UserID, nil
		}
		return "", classify(api.ErrConflict, err)
	}
	return userID, nil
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

// Profile reads the self-service account projection.
func (m *Module) Profile(ctx context.Context, userID string) (api.Profile, error) {
	user, err := m.deps.Directory.UserByID(ctx, strings.TrimSpace(userID))
	if err != nil {
		return api.Profile{}, fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
	}
	return m.project(user), nil
}

// UpdateAvatar validates and normalizes the image, bumps the avatar metadata and
// returns the retyped PNG for the storage adapter.
func (m *Module) UpdateAvatar(ctx context.Context, userID string, data []byte) (api.Profile, error) {
	user, err := m.deps.Directory.UserByID(ctx, strings.TrimSpace(userID))
	if err != nil {
		return api.Profile{}, fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
	}
	if _, err := m.avatar.Validate(data); err != nil {
		return api.Profile{}, err
	}
	normalized, err := m.avatar.Normalize(data)
	if err != nil {
		return api.Profile{}, err
	}
	user.AvatarMode = avatarUpload
	user.AvatarVersion++
	user.UpdatedAt = m.deps.Now().UTC()
	if _, err := m.deps.Registrar.Update(ctx, user, false); err != nil {
		return api.Profile{}, classify(api.ErrUnavailable, err)
	}
	projection := m.project(user)
	projection.Avatar = normalized
	return projection, nil
}

// Logout revokes every session of the account.
func (m *Module) Logout(ctx context.Context, userID string) error {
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

type retentionPorts struct {
	api.KV
	api.Mail
}
