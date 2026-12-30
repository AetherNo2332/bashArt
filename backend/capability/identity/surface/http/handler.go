// Package http is the HTTP surface of the identity capability. It projects
// api.Authenticator onto wire JSON, maps classified errors to statuses and turns
// the exported cookie policy into a real cookie. It holds no business rule: every
// decision belongs to the capability, and the account of the request always comes
// from the resolved session, never from a request field.
package http

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/session"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/httpx"
)

const (
	maxJSONBody   = 1 << 20
	maxAvatarBody = 5 << 20
	avatarMIME    = "image/png"

	// oauthStateCookieName binds one browser to the one-shot OAuth state. The
	// __Host- prefix forces Secure + Path=/ + no Domain in every browser, so a
	// sibling subdomain cannot plant or overwrite it.
	oauthStateCookieName = "__Host-bashart-oidc-state"
	oauthStateCookiePath = "/"
	// oauthStateCookieMaxAge is the fixed browser lifetime (10 minutes). The
	// cookie value also carries the server-side expiry of the state row, so an
	// expired cookie is rejected even if a client ignores Max-Age.
	oauthStateCookieMaxAge = 600
)

// AvatarStore is the surface's own port for the avatar bytes. Identity validates,
// normalizes and versions the image; storing the bytes is an object-storage
// concern injected here by assembly.
type AvatarStore interface {
	Put(ctx context.Context, userID string, version int64, png []byte) error
	Load(ctx context.Context, userID string) ([]byte, bool, error)
	// Delete removes the versioned avatar object stored for one account. A
	// missing object is a no-op. version is the old projection version the object
	// key was derived from; the surface reads it before the write bumps the
	// projection.
	Delete(ctx context.Context, userID string, version int64) error
}

// PublicSettingsSource is the surface's own port for the public login
// configuration. The capability owns every policy fact; this surface only
// projects the snapshot onto the wire and maps classified failures.
type PublicSettingsSource interface {
	PublicSettings(ctx context.Context) (api.PublicAuthSettings, error)
}

// Deps is the surface's complete dependency statement.
type Deps struct {
	Auth   api.Authenticator
	Issuer api.PrincipalIssuer
	// Avatars is required for the avatar endpoints only.
	Avatars AvatarStore
	// PublicSettings projects GET /identity/settings and is required: a missing
	// port must fail wiring instead of serving an invented configuration.
	PublicSettings PublicSettingsSource
	// Admin is the administrator directory port. Required for the /admin/users
	// routes; a missing port fails wiring.
	Admin api.AdminDirectory
	// Policy is the administrator read/write port of the identity rate-limit
	// policy document. Required for the /identity/admin/policy routes; a missing
	// port fails wiring.
	Policy api.IdentityPolicyAdmin
	// Activity is the administrator read-only login-activity metrics port.
	// Optional for wiring: when nil the /identity/admin/activity endpoint
	// answers 503 rather than fabricating an empty projection.
	Activity api.ActivityMetricsReader
	// Overview is the administrator read-only account-fact totals port.
	// Optional for wiring: when nil the /identity/admin/overview endpoint
	// answers 503 rather than fabricating an empty projection.
	Overview api.UserOverviewReader
	// Authorize resolves the live session behind the admin gate and releases the
	// acting account id. It is injected by assembly; a request field can never name
	// the actor.
	Authorize func(ctx context.Context, r *http.Request) (string, error)
	// Now is the clock used for the OAuth state-cookie expiry check; nil means
	// time.Now. It exists so the cookie lifetime is judged by the same clock as
	// the state row (the module's injected Now).
	Now func() time.Time
}

// Handler serves the /identity routes.
type Handler struct {
	auth           api.Authenticator
	issuer         api.PrincipalIssuer
	avatars        AvatarStore
	settingsSource PublicSettingsSource
	admin          api.AdminDirectory
	policy         api.IdentityPolicyAdmin
	activity       api.ActivityMetricsReader
	overview       api.UserOverviewReader
	authorize      func(ctx context.Context, r *http.Request) (string, error)
	now            func() time.Time
}

// New validates the ports.
func New(deps Deps) (*Handler, error) {
	if deps.Auth == nil || deps.Issuer == nil || deps.PublicSettings == nil {
		return nil, errors.New("identity/http: Deps.Auth, Deps.Issuer and Deps.PublicSettings are required")
	}
	if deps.Admin == nil || deps.Authorize == nil {
		return nil, errors.New("identity/http: Deps.Admin and Deps.Authorize are required for the admin directory")
	}
	if deps.Policy == nil {
		return nil, errors.New("identity/http: Deps.Policy is required for the admin policy endpoints")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &Handler{auth: deps.Auth, issuer: deps.Issuer, avatars: deps.Avatars,
		settingsSource: deps.PublicSettings, admin: deps.Admin, policy: deps.Policy,
		activity:  deps.Activity, overview: deps.Overview,
		authorize: deps.Authorize, now: now}, nil
}

// ServeHTTP routes one identity request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/identity/settings":
		h.serve(w, r, http.MethodGet, h.publicSettings)
	case "/identity/register":
		h.post(w, r, h.register)
	case "/identity/login":
		h.post(w, r, h.login)
	case "/identity/logout":
		h.post(w, r, h.logout)
	case "/identity/password":
		h.post(w, r, h.changePassword)
	case "/identity/email":
		h.post(w, r, h.changeEmail)
	case "/identity/email/verify":
		h.post(w, r, h.verifyEmail)
	case "/identity/reset":
		h.post(w, r, h.resetPassword)
	case "/identity/codes":
		h.post(w, r, h.requestCode)
	case "/identity/codes/login":
		h.post(w, r, h.loginWithCode)
	case "/identity/profile":
		h.serve(w, r, http.MethodGet, h.profile)
	case "/identity/avatar":
		switch r.Method {
		case http.MethodGet:
			h.serve(w, r, http.MethodGet, h.readAvatar)
		case http.MethodPost:
			h.serve(w, r, http.MethodPost, h.writeAvatar)
		default:
			methodNotAllowed(w, "GET, POST")
		}
	case "/identity/avatar/preset":
		h.post(w, r, h.selectPreset)
	case "/identity/avatar/default":
		h.post(w, r, h.resetAvatar)
	case "/identity/oauth/begin":
		h.post(w, r, h.beginOAuth)
	case "/identity/oauth/complete":
		h.post(w, r, h.completeOAuth)
	case "/identity/admin/policy", "/identity/admin/policy/reset":
		h.adminPolicyRoutes(w, r)
	case "/identity/admin/activity":
		h.adminActivityRoutes(w, r)
	case "/identity/admin/overview":
		h.adminOverviewRoutes(w, r)
	default:
		if strings.HasPrefix(r.URL.Path, adminUsersPrefix) {
			h.adminRoutes(w, r)
			return
		}
		writeError(w, http.StatusNotFound, "identity.route", "unknown identity route")
	}
}

func (h *Handler) post(w http.ResponseWriter, r *http.Request, handler func(http.ResponseWriter, *http.Request) error) {
	h.serve(w, r, http.MethodPost, handler)
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request, method string, handler func(http.ResponseWriter, *http.Request) error) {
	if r.Method != method {
		methodNotAllowed(w, method)
		return
	}
	if err := handler(w, r); err != nil {
		writeClassified(w, err)
	}
}

// publicSettings serves the unauthenticated login configuration. No session is
// resolved: the snapshot is deliberately public, and every fact comes from the
// injected port. A classified port failure maps through writeClassified, so a
// resource error becomes 503 identity.unavailable.
func (h *Handler) publicSettings(w http.ResponseWriter, r *http.Request) error {
	settings, err := h.settingsSource.PublicSettings(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, settings)
	return nil
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Username      string `json:"username"`
		Email         string `json:"email"`
		Password      string `json:"password"`
		DisplayName   string `json:"display_name"`
		EmailCode     string `json:"email_code"`
		AcceptedTerms bool   `json:"accepted_terms"`
		ReferralCode  string `json:"referral_code"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return err
	}
	account, err := h.auth.RegisterVerifiedWithReferral(r.Context(), body.Username, body.Email, body.Password,
		body.DisplayName, body.EmailCode, body.AcceptedTerms, body.ReferralCode, clientFingerprint(r))
	if err != nil {
		return err
	}
	return writeSession(w, http.StatusCreated, account)
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return err
	}
	account, err := h.auth.Login(r.Context(), body.Login, body.Password, clientFingerprint(r))
	if err != nil {
		return err
	}
	return writeSession(w, http.StatusOK, account)
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) error {
	principal, err := h.principal(r)
	if err != nil {
		return err
	}
	fingerprint := clientFingerprint(r)
	fingerprint.SessionRef = principal.SessionID
	if err := h.auth.Logout(r.Context(), principal.UserID, fingerprint); err != nil {
		return err
	}
	clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) changePassword(w http.ResponseWriter, r *http.Request) error {
	principal, err := h.principal(r)
	if err != nil {
		return err
	}
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return err
	}
	account, err := h.auth.ChangePassword(r.Context(), principal.UserID, body.CurrentPassword, body.NewPassword)
	if err != nil {
		return err
	}
	return writeSession(w, http.StatusOK, account)
}

func (h *Handler) changeEmail(w http.ResponseWriter, r *http.Request) error {
	principal, err := h.principal(r)
	if err != nil {
		return err
	}
	var body struct {
		Email           string `json:"email"`
		Code            string `json:"code"`
		CurrentPassword string `json:"current_password"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return err
	}
	if err := h.auth.ChangeEmail(r.Context(), principal.UserID, principal.SessionID, body.Email, body.Code, body.CurrentPassword); err != nil {
		return err
	}
	clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) verifyEmail(w http.ResponseWriter, r *http.Request) error {
	principal, err := h.principal(r)
	if err != nil {
		return err
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return err
	}
	if err := h.auth.VerifyEmail(r.Context(), principal.UserID, principal.SessionID, body.Code); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) resetPassword(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Target      string `json:"target"`
		Code        string `json:"code"`
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return err
	}
	if err := h.auth.ResetPassword(r.Context(), body.Target, body.Code, body.NewPassword); err != nil {
		return err
	}
	clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) requestCode(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Target          string `json:"target"`
		Channel         string `json:"channel"`
		Purpose         string `json:"purpose"`
		CurrentPassword string `json:"current_password"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return err
	}
	// Account-bound purposes carry the caller's session: change_email needs a
	// re-authenticated caller, and verify_email with a session cookie targets the
	// signed-in account's own address. Without a cookie verify_email is the
	// anonymous pre-registration code and goes through RequestCode.
	if body.Purpose == "change_email" || (body.Purpose == "verify_email" && hasSessionCookie(r)) {
		principal, err := h.principal(r)
		if err != nil {
			return err
		}
		challenge, err := h.auth.RequestAccountCode(r.Context(), principal.UserID, principal.SessionID,
			body.Target, body.Channel, body.Purpose, body.CurrentPassword, clientFingerprint(r))
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusAccepted, challenge)
		return nil
	}
	challenge, err := h.auth.RequestCode(r.Context(), body.Target, body.Channel, body.Purpose, clientFingerprint(r))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusAccepted, challenge)
	return nil
}

func (h *Handler) loginWithCode(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Target  string `json:"target"`
		Channel string `json:"channel"`
		Code    string `json:"code"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return err
	}
	account, err := h.auth.LoginWithCode(r.Context(), body.Target, body.Channel, body.Code, clientFingerprint(r))
	if err != nil {
		return err
	}
	return writeSession(w, http.StatusOK, account)
}

func (h *Handler) profile(w http.ResponseWriter, r *http.Request) error {
	principal, err := h.principal(r)
	if err != nil {
		return err
	}
	projection, err := h.auth.Profile(r.Context(), principal.UserID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, projection)
	return nil
}

// readAvatar serves the caller's own avatar. The account is taken from the
// resolved session; a user_id query parameter that disagrees is refused rather
// than ignored, so a future refactor cannot silently widen the rule.
func (h *Handler) readAvatar(w http.ResponseWriter, r *http.Request) error {
	principal, err := h.principal(r)
	if err != nil {
		return err
	}
	if requested := r.URL.Query().Get("user_id"); requested != "" && requested != principal.UserID {
		return fmt.Errorf("%w: avatars are only readable by their owner", api.ErrDenied)
	}
	if h.avatars == nil {
		return fmt.Errorf("%w: avatar storage is not wired", api.ErrUnavailable)
	}
	profile, err := h.auth.Profile(r.Context(), principal.UserID)
	if err != nil {
		return err
	}
	if profile.AvatarMode != api.AvatarModeUpload {
		writeError(w, http.StatusNotFound, "identity.avatar_missing", "no avatar stored")
		return nil
	}
	png, found, err := h.avatars.Load(r.Context(), principal.UserID)
	if err != nil {
		return fmt.Errorf("%w: avatar storage failed", api.ErrUnavailable)
	}
	if !found {
		writeError(w, http.StatusNotFound, "identity.avatar_missing", "no avatar stored")
		return nil
	}
	w.Header().Set("Content-Type", avatarMIME)
	w.Header().Set("Content-Length", strconv.Itoa(len(png)))
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(png)
	return nil
}

func (h *Handler) writeAvatar(w http.ResponseWriter, r *http.Request) error {
	principal, err := h.principal(r)
	if err != nil {
		return err
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxAvatarBody))
	if err != nil {
		return fmt.Errorf("%w: avatar body is too large", api.ErrInvalid)
	}
	projection, err := h.auth.UpdateAvatar(r.Context(), principal.UserID, body)
	if err != nil {
		return err
	}
	if h.avatars != nil && len(projection.Avatar) > 0 {
		if err := h.avatars.Put(r.Context(), principal.UserID, projection.AvatarVersion, projection.Avatar); err != nil {
			return fmt.Errorf("%w: avatar storage failed", api.ErrUnavailable)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"avatar_version": projection.AvatarVersion})
	return nil
}

// selectPreset switches the account avatar to one of the closed preset set. The
// uploaded image is cleared on the capability write and the old versioned object
// is deleted through the storage port.
func (h *Handler) selectPreset(w http.ResponseWriter, r *http.Request) error {
	principal, err := h.principal(r)
	if err != nil {
		return err
	}
	var body struct {
		Preset string `json:"preset"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return err
	}
	old, err := h.auth.Profile(r.Context(), principal.UserID)
	if err != nil {
		return err
	}
	projection, err := h.auth.SelectAvatarPreset(r.Context(), principal.UserID, body.Preset)
	if err != nil {
		return err
	}
	if h.avatars != nil && old.AvatarVersion > 0 {
		if err := h.avatars.Delete(r.Context(), principal.UserID, old.AvatarVersion); err != nil {
			return fmt.Errorf("%w: avatar storage failed", api.ErrUnavailable)
		}
	}
	writeJSON(w, http.StatusOK, projection)
	return nil
}

// resetAvatar restores the default preset avatar; it is the default preset
// selection and clears the uploaded image the same way.
func (h *Handler) resetAvatar(w http.ResponseWriter, r *http.Request) error {
	principal, err := h.principal(r)
	if err != nil {
		return err
	}
	old, err := h.auth.Profile(r.Context(), principal.UserID)
	if err != nil {
		return err
	}
	projection, err := h.auth.ResetAvatar(r.Context(), principal.UserID)
	if err != nil {
		return err
	}
	if h.avatars != nil && old.AvatarVersion > 0 {
		if err := h.avatars.Delete(r.Context(), principal.UserID, old.AvatarVersion); err != nil {
			return fmt.Errorf("%w: avatar storage failed", api.ErrUnavailable)
		}
	}
	writeJSON(w, http.StatusOK, projection)
	return nil
}

func (h *Handler) beginOAuth(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Provider      string `json:"provider"`
		NextPath      string `json:"next_path"`
		AcceptedTerms bool   `json:"accepted_terms"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return err
	}
	begin := api.OAuthBegin{
		Provider:      body.Provider,
		NextPath:      body.NextPath,
		AcceptedTerms: body.AcceptedTerms,
	}
	// A signed-in caller starting OAuth is re-authenticating: bind the flow to
	// that account and its current stored session (the state row carries both).
	// An absent or stale cookie simply starts an anonymous login; reauth is
	// never inferred from a caller-supplied field.
	if cookie, err := r.Cookie(session.CookieName); err == nil && cookie.Value != "" {
		if principal, err := h.issuer.ResolveSession(r.Context(), cookie.Value); err == nil {
			begin.ReauthUserID = principal.UserID
			begin.ReauthSessionID = principal.SessionID
		}
	}
	auth, err := h.auth.BeginOAuth(r.Context(), begin)
	if err != nil {
		return err
	}
	setOAuthStateCookie(w, auth, h.now())
	writeJSON(w, http.StatusOK, auth)
	return nil
}

func (h *Handler) completeOAuth(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Provider        string `json:"provider"`
		Code            string `json:"code"`
		State           string `json:"state"`
		CurrentPassword string `json:"current_password"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return err
	}
	if err := requireOAuthStateCookie(r, body.State, h.now()); err != nil {
		return err
	}
	account, err := h.auth.CompleteOAuth(r.Context(), api.OAuthComplete{
		Provider:        body.Provider,
		Code:            body.Code,
		State:           body.State,
		Fingerprint:     clientFingerprint(r),
		CurrentPassword: body.CurrentPassword,
	})
	if err != nil {
		return err
	}
	clearOAuthStateCookie(w)
	return writeSession(w, http.StatusOK, account)
}

// setOAuthStateCookie writes the browser-bound state cookie. Its value is
// "<state>.<unix expiry>": the state is a 256-bit random value from the module,
// the expiry is the state row's own ExpiresAt so the server can reject a stale
// cookie without trusting the browser to enforce Max-Age.
func setOAuthStateCookie(w http.ResponseWriter, auth api.AuthURL, now time.Time) {
	expiresAt := auth.ExpiresAt
	if expiresAt.IsZero() {
		expiresAt = now.Add(oauthStateCookieMaxAge * time.Second)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    auth.State + "." + strconv.FormatInt(expiresAt.Unix(), 10),
		Path:     oauthStateCookiePath,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   oauthStateCookieMaxAge,
	})
}

// requireOAuthStateCookie enforces the browser binding of completeOAuth: the
// cookie must exist, must not be past its embedded server-side expiry, and its
// state must match the presented state in constant time. Every failure is the
// same fail-closed ErrDenied (403), so missing/expired/mismatched states cannot
// be told apart by a caller.
func requireOAuthStateCookie(r *http.Request, state string, now time.Time) error {
	cookie, err := r.Cookie(oauthStateCookieName)
	if err != nil || cookie.Value == "" {
		return fmt.Errorf("%w: oauth state cookie is missing", api.ErrDenied)
	}
	split := strings.LastIndexByte(cookie.Value, '.')
	if split <= 0 || split == len(cookie.Value)-1 {
		return fmt.Errorf("%w: oauth state cookie is malformed", api.ErrDenied)
	}
	cookieState, rawExpiry := cookie.Value[:split], cookie.Value[split+1:]
	expiresUnix, err := strconv.ParseInt(rawExpiry, 10, 64)
	if err != nil {
		return fmt.Errorf("%w: oauth state cookie is malformed", api.ErrDenied)
	}
	if !now.Before(time.Unix(expiresUnix, 0)) {
		return fmt.Errorf("%w: oauth state cookie expired", api.ErrDenied)
	}
	if state == "" || subtle.ConstantTimeCompare([]byte(cookieState), []byte(state)) != 1 {
		return fmt.Errorf("%w: oauth state mismatch", api.ErrDenied)
	}
	return nil
}

func clearOAuthStateCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    "",
		Path:     oauthStateCookiePath,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (h *Handler) principal(r *http.Request) (api.Principal, error) {
	cookie, err := r.Cookie(session.CookieName)
	if err != nil || cookie.Value == "" {
		return api.Principal{}, fmt.Errorf("%w: no session cookie", api.ErrUnauthenticated)
	}
	principal, err := h.issuer.ResolveSession(r.Context(), cookie.Value)
	if err != nil {
		return api.Principal{}, err
	}
	return principal, nil
}

func hasSessionCookie(r *http.Request) bool {
	cookie, err := r.Cookie(session.CookieName)
	return err == nil && cookie.Value != ""
}

// clientFingerprint extracts the request evidence identity events carry. Only
// the peer address is trusted for IP: forwarding headers are caller-controlled
// and are not read here (the same rule billing applies to its redeem IP).
// User-Agent is the client's own header, recorded as evidence and bounded by
// the module before it reaches audit metadata.
func clientFingerprint(r *http.Request) api.RequestFingerprint {
	return api.RequestFingerprint{
		IP:        peerIP(r),
		UserAgent: r.UserAgent(),
	}
}

// peerIP returns the host portion of RemoteAddr. It never consults
// X-Forwarded-For or X-Real-IP.
func peerIP(r *http.Request) string {
	remote := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(remote); err == nil {
		return host
	}
	return remote
}

func writeSession(w http.ResponseWriter, status int, account api.Session) error {
	cookie := &http.Cookie{
		Name:     account.Cookie.Name,
		Value:    account.Token,
		Path:     account.Cookie.Path,
		Secure:   account.Cookie.Secure,
		HttpOnly: account.Cookie.HttpOnly,
		SameSite: account.Cookie.SameSite,
		MaxAge:   int(time.Until(account.ExpiresAt).Seconds()),
	}
	if cookie.MaxAge <= 0 {
		cookie.MaxAge = 1
	}
	http.SetCookie(w, cookie)
	writeJSON(w, status, map[string]any{
		"user_id":    account.UserID,
		"session_id": account.ID,
		"expires_at": account.ExpiresAt,
	})
	return nil
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     session.CookieName,
		Value:    "",
		Path:     session.CookiePath,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, into any) error {
	if err := httpx.DecodeJSON(w, r, into, maxJSONBody); err != nil {
		if errors.Is(err, httpx.ErrTrailingData) {
			return fmt.Errorf("%w: trailing content after JSON body", api.ErrInvalid)
		}
		return fmt.Errorf("%w: invalid JSON body", api.ErrInvalid)
	}
	return nil
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed, "identity.method", "method not allowed")
}

// writeClassified maps the capability's sentinels onto HTTP statuses and writes a
// stable body. The error itself never reaches the client: a driver or upstream
// message can name tables, accounts, hosts and SQL fragments, so only the
// classification code and a fixed message for that class leave the process. The
// detail stays available to the audit record, not to the response.
func writeClassified(w http.ResponseWriter, err error) {
	status, code := classifiedStatus(err)
	writeError(w, status, code, classifiedMessage(status))
}

// classifiedStatus is the single sentinel-to-transport mapping.
func classifiedStatus(err error) (int, string) {
	switch {
	case errors.Is(err, api.ErrInvalid):
		return http.StatusBadRequest, "identity.invalid"
	case errors.Is(err, api.ErrUnauthenticated):
		return http.StatusUnauthorized, "identity.unauthenticated"
	case errors.Is(err, api.ErrDenied):
		return http.StatusForbidden, "identity.denied"
	case errors.Is(err, api.ErrConflict):
		return http.StatusConflict, "identity.conflict"
	case errors.Is(err, api.ErrRateLimited):
		return http.StatusTooManyRequests, "identity.rate_limited"
	case errors.Is(err, api.ErrUnavailable):
		return http.StatusServiceUnavailable, "identity.unavailable"
	}
	code := errclass.Code(err)
	if code == "" {
		code = "identity.error"
	}
	return errclass.ClassOf(err).HTTPStatus(), code
}

// classifiedMessage is the only text a failed request may carry. It is fixed per
// status class, so two failures of one class stay indistinguishable on the wire.
func classifiedMessage(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "invalid request"
	case http.StatusUnauthorized:
		return "authentication required"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusNotFound:
		return "not found"
	case http.StatusConflict:
		return "conflict"
	case http.StatusPaymentRequired:
		return "quota exceeded"
	case http.StatusTooManyRequests:
		return "too many requests"
	case http.StatusServiceUnavailable:
		return "service unavailable"
	default:
		return "internal server error"
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	httpx.WriteError(w, status, code, message)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	httpx.WriteJSON(w, status, body)
}
