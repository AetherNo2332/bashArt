// Package http is the HTTP surface of the identity capability. It projects
// api.Authenticator onto wire JSON, maps classified errors to statuses and turns
// the exported cookie policy into a real cookie. It holds no business rule: every
// decision belongs to the capability, and the account of the request always comes
// from the resolved session, never from a request field.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/session"
	"bashart/backend/foundation/errclass"
)

const (
	maxJSONBody   = 1 << 20
	maxAvatarBody = 5 << 20
	avatarMIME    = "image/png"
)

// AvatarStore is the surface's own port for the avatar bytes. Identity validates,
// normalizes and versions the image; storing the bytes is an object-storage
// concern injected here by assembly.
type AvatarStore interface {
	Put(ctx context.Context, userID string, version int64, png []byte) error
	Load(ctx context.Context, userID string) ([]byte, bool, error)
}

// Deps is the surface's complete dependency statement.
type Deps struct {
	Auth   api.Authenticator
	Issuer api.PrincipalIssuer
	// Avatars is required for the avatar endpoints only.
	Avatars AvatarStore
}

// Handler serves the /identity routes.
type Handler struct {
	auth    api.Authenticator
	issuer  api.PrincipalIssuer
	avatars AvatarStore
}

// New validates the ports.
func New(deps Deps) (*Handler, error) {
	if deps.Auth == nil || deps.Issuer == nil {
		return nil, errors.New("identity/http: Deps.Auth and Deps.Issuer are required")
	}
	return &Handler{auth: deps.Auth, issuer: deps.Issuer, avatars: deps.Avatars}, nil
}

// ServeHTTP routes one identity request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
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
	case "/identity/oauth/begin":
		h.post(w, r, h.beginOAuth)
	case "/identity/oauth/complete":
		h.post(w, r, h.completeOAuth)
	default:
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

func (h *Handler) register(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Username    string `json:"username"`
		Email       string `json:"email"`
		Password    string `json:"password"`
		DisplayName string `json:"display_name"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return err
	}
	account, err := h.auth.Register(r.Context(), body.Username, body.Email, body.Password, body.DisplayName)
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
	account, err := h.auth.Login(r.Context(), body.Login, body.Password)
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
	if err := h.auth.Logout(r.Context(), principal.UserID); err != nil {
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
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return err
	}
	if err := h.auth.ChangeEmail(r.Context(), principal.UserID, body.Email, body.Code); err != nil {
		return err
	}
	clearSessionCookie(w)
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
		Target  string `json:"target"`
		Channel string `json:"channel"`
		Purpose string `json:"purpose"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return err
	}
	challenge, err := h.auth.RequestCode(r.Context(), body.Target, body.Channel, body.Purpose)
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
	account, err := h.auth.LoginWithCode(r.Context(), body.Target, body.Channel, body.Code)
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

func (h *Handler) beginOAuth(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Provider      string `json:"provider"`
		NextPath      string `json:"next_path"`
		AcceptedTerms bool   `json:"accepted_terms"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return err
	}
	auth, err := h.auth.BeginOAuth(r.Context(), api.OAuthBegin{
		Provider:      body.Provider,
		NextPath:      body.NextPath,
		AcceptedTerms: body.AcceptedTerms,
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, auth)
	return nil
}

func (h *Handler) completeOAuth(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Provider string `json:"provider"`
		Code     string `json:"code"`
		State    string `json:"state"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return err
	}
	account, err := h.auth.CompleteOAuth(r.Context(), api.OAuthComplete{
		Provider: body.Provider,
		Code:     body.Code,
		State:    body.State,
	})
	if err != nil {
		return err
	}
	return writeSession(w, http.StatusOK, account)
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
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return fmt.Errorf("%w: invalid JSON body", api.ErrInvalid)
	}
	if err := decoder.Decode(new(struct{})); err != io.EOF {
		return fmt.Errorf("%w: trailing content after JSON body", api.ErrInvalid)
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
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
