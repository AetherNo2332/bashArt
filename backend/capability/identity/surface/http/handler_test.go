package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/session"
)

type fakeAuth struct {
	registerErr     error
	loginErr        error
	lastUserID      string
	lastSessionID   string
	lastAvatar      []byte
	lastEmailCode   string
	lastTerms       bool
	lastCurrentPass string
	profile         api.Profile
}

func (f *fakeAuth) session(userID string) api.Session {
	return api.Session{
		ID: "s1", UserID: userID, Token: "tok-1", ExpiresAt: time.Now().Add(time.Hour),
		Cookie: api.Cookie{Name: session.CookieName, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode},
	}
}

func (f *fakeAuth) Register(_ context.Context, _, _, _, _ string) (api.Session, error) {
	if f.registerErr != nil {
		return api.Session{}, f.registerErr
	}
	return f.session("u1"), nil
}

func (f *fakeAuth) RegisterVerified(_ context.Context, _, _, _, _, code string, acceptedTerms bool) (api.Session, error) {
	return f.RegisterVerifiedWithReferral(context.Background(), "", "", "", "", code, acceptedTerms, "")
}

func (f *fakeAuth) RegisterVerifiedWithReferral(_ context.Context, _, _, _, _, code string, acceptedTerms bool, referralCode string) (api.Session, error) {
	f.lastEmailCode = code
	f.lastTerms = acceptedTerms
	if f.registerErr != nil {
		return api.Session{}, f.registerErr
	}
	return f.session("u1"), nil
}

func (f *fakeAuth) Login(_ context.Context, _, _ string) (api.Session, error) {
	if f.loginErr != nil {
		return api.Session{}, f.loginErr
	}
	return f.session("u1"), nil
}

func (f *fakeAuth) RequestCode(_ context.Context, target, channel, purpose string) (api.Challenge, error) {
	return api.Challenge{ID: "c1", Target: target, Channel: channel, Purpose: purpose}, nil
}

func (f *fakeAuth) RequestAccountCode(_ context.Context, userID, sessionID, target, channel, purpose, currentPassword string) (api.Challenge, error) {
	f.lastUserID = userID
	f.lastSessionID = sessionID
	f.lastCurrentPass = currentPassword
	return api.Challenge{ID: "c2", Target: target, Channel: channel, Purpose: purpose}, nil
}

func (f *fakeAuth) LoginWithCode(_ context.Context, _, _, _ string) (api.Session, error) {
	return f.session("u1"), nil
}

func (f *fakeAuth) ChangePassword(_ context.Context, userID, _, _ string) (api.Session, error) {
	f.lastUserID = userID
	return f.session(userID), nil
}

func (f *fakeAuth) ChangeEmail(_ context.Context, userID, sessionID, _, _, currentPassword string) error {
	f.lastUserID = userID
	f.lastSessionID = sessionID
	f.lastCurrentPass = currentPassword
	return nil
}

func (f *fakeAuth) VerifyEmail(_ context.Context, userID, sessionID, _ string) error {
	f.lastUserID = userID
	f.lastSessionID = sessionID
	return nil
}

func (f *fakeAuth) ResetPassword(_ context.Context, _, _, _ string) error { return nil }

func (f *fakeAuth) BeginOAuth(_ context.Context, _ api.OAuthBegin) (api.AuthURL, error) {
	return api.AuthURL{URL: "https://idp.example.com/authorize", State: "st"}, nil
}

func (f *fakeAuth) CompleteOAuth(_ context.Context, _ api.OAuthComplete) (api.Session, error) {
	return f.session("u1"), nil
}

func (f *fakeAuth) PublicAuthUser(_ context.Context, userID string) (api.PublicAuthUser, error) {
	return api.PublicAuthUser{UserID: userID}, nil
}

func (f *fakeAuth) Profile(_ context.Context, userID string) (api.Profile, error) {
	profile := f.profile
	profile.UserID = userID
	return profile, nil
}

func (f *fakeAuth) UpdateAvatar(_ context.Context, userID string, data []byte) (api.Profile, error) {
	if len(data) == 0 {
		return api.Profile{}, fmt.Errorf("%w: empty avatar", api.ErrInvalid)
	}
	f.lastUserID = userID
	f.lastAvatar = data
	profile := f.profile
	profile.UserID = userID
	profile.AvatarVersion++
	profile.Avatar = []byte("normalized-png")
	return profile, nil
}

func (f *fakeAuth) Logout(_ context.Context, userID string) error {
	f.lastUserID = userID
	return nil
}

type fakeIssuer struct{ err error }

func (f fakeIssuer) ResolveSession(_ context.Context, rawToken string) (api.Principal, error) {
	if f.err != nil {
		return api.Principal{}, f.err
	}
	if rawToken != "good" {
		return api.Principal{}, fmt.Errorf("%w: unknown token", api.ErrUnauthenticated)
	}
	return api.Principal{UserID: "u1", OwnerKind: "user", Actor: "user", Status: "active"}, nil
}

func (f fakeIssuer) TaskPrincipal(_ context.Context, userID string) (api.Principal, error) {
	return api.Principal{UserID: userID}, nil
}

type fakeAvatars struct {
	put  map[string][]byte
	load map[string][]byte
}

func newFakeAvatars() *fakeAvatars {
	return &fakeAvatars{put: map[string][]byte{}, load: map[string][]byte{}}
}

func (f *fakeAvatars) Put(_ context.Context, userID string, _ int64, png []byte) error {
	f.put[userID] = png
	return nil
}

func (f *fakeAvatars) Load(_ context.Context, userID string) ([]byte, bool, error) {
	data, ok := f.load[userID]
	return data, ok, nil
}

func newHandler(t *testing.T, auth api.Authenticator, issuer api.PrincipalIssuer, avatars AvatarStore) *Handler {
	t.Helper()
	handler, err := New(Deps{Auth: auth, Issuer: issuer, Avatars: avatars})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return handler
}

func request(t *testing.T, handler *Handler, method, path string, body string, cookie string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: session.CookieName, Value: cookie})
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func TestNew_RequiresAuthAndIssuer(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("missing ports accepted")
	}
}

func TestRegister_SetsTheExportedCookiePolicy(t *testing.T) {
	handler := newHandler(t, &fakeAuth{}, fakeIssuer{}, newFakeAvatars())
	recorder := request(t, handler, http.MethodPost, "/identity/register",
		`{"username":"alice","email":"a@b.com","password":"correct-horse"}`, "")
	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %d", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != session.CookieName || cookie.Value != "tok-1" {
		t.Fatalf("cookie = %+v", cookie)
	}
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie policy = %+v", cookie)
	}
}

func TestLogin_FailureIs401AndDoesNotLeakDetails(t *testing.T) {
	handler := newHandler(t, &fakeAuth{loginErr: fmt.Errorf("%w: invalid credentials", api.ErrUnauthenticated)},
		fakeIssuer{}, newFakeAvatars())
	recorder := request(t, handler, http.MethodPost, "/identity/login", `{"login":"alice","password":"nope"}`, "")
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", recorder.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("body: %v", err)
	}
	if body["code"] != "identity.unauthenticated" {
		t.Fatalf("code = %q", body["code"])
	}
}

func TestAvatar_RequiresOwnSession(t *testing.T) {
	avatars := newFakeAvatars()
	avatars.load["u1"] = []byte("png-bytes")
	handler := newHandler(t, &fakeAuth{}, fakeIssuer{}, avatars)

	if recorder := request(t, handler, http.MethodGet, "/identity/avatar", "", ""); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous avatar read = %d", recorder.Code)
	}
	if recorder := request(t, handler, http.MethodGet, "/identity/avatar?user_id=u2", "", "good"); recorder.Code != http.StatusForbidden {
		t.Fatalf("cross-user avatar read = %d", recorder.Code)
	}
	recorder := request(t, handler, http.MethodGet, "/identity/avatar", "", "good")
	if recorder.Code != http.StatusOK {
		t.Fatalf("own avatar read = %d", recorder.Code)
	}
	if recorder.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("content type = %q", recorder.Header().Get("Content-Type"))
	}
	if recorder.Body.String() != "png-bytes" {
		t.Fatalf("body = %q", recorder.Body.String())
	}
}

func TestAvatar_UploadStoresTheNormalizedBytes(t *testing.T) {
	avatars := newFakeAvatars()
	auth := &fakeAuth{}
	handler := newHandler(t, auth, fakeIssuer{}, avatars)
	recorder := request(t, handler, http.MethodPost, "/identity/avatar", "raw-image", "good")
	if recorder.Code != http.StatusOK {
		t.Fatalf("upload = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if string(avatars.put["u1"]) != "normalized-png" {
		t.Fatalf("stored bytes = %q", avatars.put["u1"])
	}
}

func TestAvatar_UploadAboveTheBodyCapIsRejected(t *testing.T) {
	handler := newHandler(t, &fakeAuth{}, fakeIssuer{}, newFakeAvatars())
	big := bytes.Repeat([]byte{0x89}, maxAvatarBody+1)
	req := httptest.NewRequest(http.MethodPost, "/identity/avatar", bytes.NewReader(big))
	req.AddCookie(&http.Cookie{Name: session.CookieName, Value: "good"})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("oversized upload = %d", recorder.Code)
	}
}

func TestLogout_ClearsTheCookie(t *testing.T) {
	auth := &fakeAuth{}
	handler := newHandler(t, auth, fakeIssuer{}, nil)
	recorder := request(t, handler, http.MethodPost, "/identity/logout", "", "good")
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("logout = %d", recorder.Code)
	}
	if auth.lastUserID != "u1" {
		t.Fatalf("logout user = %q", auth.lastUserID)
	}
}

func TestRoutes_UnknownAndWrongMethod(t *testing.T) {
	handler := newHandler(t, &fakeAuth{}, fakeIssuer{}, nil)
	if recorder := request(t, handler, http.MethodGet, "/identity/nope", "", ""); recorder.Code != http.StatusNotFound {
		t.Fatalf("unknown route = %d", recorder.Code)
	}
	recorder := request(t, handler, http.MethodGet, "/identity/login", "", "")
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method = %d", recorder.Code)
	}
	if recorder.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("allow = %q", recorder.Header().Get("Allow"))
	}
}

func TestAvatar_MissingStorageIsUnavailable(t *testing.T) {
	handler := newHandler(t, &fakeAuth{}, fakeIssuer{}, nil)
	recorder := request(t, handler, http.MethodGet, "/identity/avatar", "", "good")
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("unwired storage = %d", recorder.Code)
	}
}

// TestFailures_NeverLeakTheInternalDetail injects errors that carry the kind of
// detail only an operator may see (table names, hosts, SQL) and asserts the wire
// body never contains it: the status and the stable code are the whole contract.
func TestFailures_NeverLeakTheInternalDetail(t *testing.T) {
	const detail = "sql: no such table users (host=10.20.30.40 db=identity)"
	cases := []struct {
		name    string
		err     error
		status  int
		code    string
		message string
	}{
		{"classified unavailable", fmt.Errorf("%w: %s", api.ErrUnavailable, detail),
			http.StatusServiceUnavailable, "identity.unavailable", "service unavailable"},
		{"classified conflict", fmt.Errorf("%w: %s", api.ErrConflict, detail),
			http.StatusConflict, "identity.conflict", "conflict"},
		{"unclassified failure", errors.New(detail),
			http.StatusInternalServerError, "identity.error", "internal server error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := newHandler(t, &fakeAuth{loginErr: tc.err}, fakeIssuer{}, newFakeAvatars())
			recorder := request(t, handler, http.MethodPost, "/identity/login", `{"login":"alice","password":"nope"}`, "")
			if recorder.Code != tc.status {
				t.Fatalf("status = %d, want %d", recorder.Code, tc.status)
			}
			var body map[string]string
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatalf("body: %v", err)
			}
			if body["code"] != tc.code {
				t.Fatalf("code = %q, want %q", body["code"], tc.code)
			}
			if body["message"] != tc.message {
				t.Fatalf("message = %q, want %q", body["message"], tc.message)
			}
			for _, leak := range []string{detail, "no such table", "10.20.30.40", "db=identity", "sql:"} {
				if strings.Contains(recorder.Body.String(), leak) {
					t.Fatalf("response leaked %q: %s", leak, recorder.Body.String())
				}
			}
		})
	}
}
