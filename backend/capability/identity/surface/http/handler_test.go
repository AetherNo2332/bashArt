package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/session"
)

type fakeAuth struct {
	registerErr     error
	loginErr        error
	presetErr       error
	lastUserID      string
	lastSessionID   string
	lastAvatar      []byte
	lastPreset      string
	lastEmailCode   string
	lastTerms       bool
	lastCurrentPass string
	profile         api.Profile
	lastFingerprint api.RequestFingerprint
	lastOAuth       api.OAuthComplete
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
	return f.RegisterVerifiedWithReferral(context.Background(), "", "", "", "", code, acceptedTerms, "", api.RequestFingerprint{})
}

func (f *fakeAuth) RegisterVerifiedWithReferral(_ context.Context, _, _, _, _, code string, acceptedTerms bool, referralCode string, fingerprint api.RequestFingerprint) (api.Session, error) {
	f.lastEmailCode = code
	f.lastTerms = acceptedTerms
	f.lastFingerprint = fingerprint
	if f.registerErr != nil {
		return api.Session{}, f.registerErr
	}
	return f.session("u1"), nil
}

func (f *fakeAuth) Login(_ context.Context, _, _ string, fingerprint api.RequestFingerprint) (api.Session, error) {
	f.lastFingerprint = fingerprint
	if f.loginErr != nil {
		return api.Session{}, f.loginErr
	}
	return f.session("u1"), nil
}

func (f *fakeAuth) RequestCode(_ context.Context, target, channel, purpose string, fingerprint api.RequestFingerprint) (api.Challenge, error) {
	f.lastFingerprint = fingerprint
	return api.Challenge{ID: "c1", Target: target, Channel: channel, Purpose: purpose}, nil
}

func (f *fakeAuth) RequestAccountCode(_ context.Context, userID, sessionID, target, channel, purpose, currentPassword string, fingerprint api.RequestFingerprint) (api.Challenge, error) {
	f.lastUserID = userID
	f.lastSessionID = sessionID
	f.lastCurrentPass = currentPassword
	f.lastFingerprint = fingerprint
	return api.Challenge{ID: "c2", Target: target, Channel: channel, Purpose: purpose}, nil
}

func (f *fakeAuth) LoginWithCode(_ context.Context, _, _, _ string, fingerprint api.RequestFingerprint) (api.Session, error) {
	f.lastFingerprint = fingerprint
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

func (f *fakeAuth) CompleteOAuth(_ context.Context, request api.OAuthComplete) (api.Session, error) {
	f.lastOAuth = request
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

func (f *fakeAuth) SelectAvatarPreset(_ context.Context, userID, preset string) (api.Profile, error) {
	if f.presetErr != nil {
		return api.Profile{}, f.presetErr
	}
	f.lastUserID = userID
	f.lastPreset = preset
	profile := f.profile
	profile.UserID = userID
	profile.AvatarMode = api.AvatarModePreset
	profile.AvatarPreset = preset
	profile.AvatarVersion++
	return profile, nil
}

func (f *fakeAuth) ResetAvatar(ctx context.Context, userID string) (api.Profile, error) {
	return f.SelectAvatarPreset(ctx, userID, string(api.DefaultAvatarPreset))
}

func (f *fakeAuth) Logout(_ context.Context, userID string, fingerprint api.RequestFingerprint) error {
	f.lastUserID = userID
	f.lastFingerprint = fingerprint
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
	return api.Principal{UserID: "u1", SessionID: "s1", OwnerKind: "user", Actor: "user", Status: "active"}, nil
}

func (f fakeIssuer) TaskPrincipal(_ context.Context, userID string) (api.Principal, error) {
	return api.Principal{UserID: userID}, nil
}

type fakeAvatars struct {
	put     map[string][]byte
	load    map[string][]byte
	deleted []fakeAvatarDelete
}

type fakeAvatarDelete struct {
	userID  string
	version int64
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

func (f *fakeAvatars) Delete(_ context.Context, userID string, version int64) error {
	f.deleted = append(f.deleted, fakeAvatarDelete{userID: userID, version: version})
	delete(f.put, userID)
	delete(f.load, userID)
	return nil
}

// fakeSettings is the surface's fake port: it returns a snapshot the test
// controls, proving the handler projects the DTO without adding policy of its
// own. The real policy derivation is exercised at the module level.
type fakeSettings struct {
	settings api.PublicAuthSettings
	err      error
}

func (f *fakeSettings) PublicSettings(_ context.Context) (api.PublicAuthSettings, error) {
	return f.settings, f.err
}

func defaultPublicSettings() api.PublicAuthSettings {
	return api.PublicAuthSettings{
		Available:                     true,
		FirstUser:                     false,
		AllowRegister:                 true,
		RequireEmailOnRegister:        true,
		RequireVerificationOnRegister: true,
		EmailRecoveryEnabled:          true,
		LoginMethods:                  []string{"password"},
		AgreementTitle:                "",
		AgreementContent:              "",
		OIDCProviders:                 []api.OidcProviderView{},
		LinuxDOEnabled:                false,
	}
}

func newHandler(t *testing.T, auth api.Authenticator, issuer api.PrincipalIssuer, avatars AvatarStore) *Handler {
	t.Helper()
	return newHandlerWithSettings(t, auth, issuer, avatars, &fakeSettings{settings: defaultPublicSettings()})
}

func newHandlerWithSettings(t *testing.T, auth api.Authenticator, issuer api.PrincipalIssuer, avatars AvatarStore, settings PublicSettingsSource) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Auth: auth, Issuer: issuer, Avatars: avatars, PublicSettings: settings,
		Admin: fakeAdmin{}, Policy: fakeIdentityPolicyAdmin{},
		Authorize: func(context.Context, *http.Request) (string, error) { return "admin-1", nil },
	})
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

func TestNew_RequiresPublicSettings(t *testing.T) {
	if _, err := New(Deps{Auth: &fakeAuth{}, Issuer: fakeIssuer{}}); err == nil {
		t.Fatal("missing PublicSettings port accepted")
	}
}

// fakeAdmin is the no-op administrator directory used by the surface tests that
// do not exercise the /admin/users routes.
type fakeAdmin struct{}

func (fakeAdmin) List(context.Context, api.AdminUserQuery) (api.AdminUserPage, error) {
	return api.AdminUserPage{}, nil
}
func (fakeAdmin) Detail(context.Context, string) (api.AdminUserDetail, error) {
	return api.AdminUserDetail{}, nil
}
func (fakeAdmin) Create(context.Context, string, api.AdminUserCreateRequest) (api.AdminUserDetail, error) {
	return api.AdminUserDetail{}, nil
}
func (fakeAdmin) Update(context.Context, string, string, api.AdminUserUpdateRequest) error {
	return nil
}
func (fakeAdmin) Disable(context.Context, string, string) error { return nil }
func (fakeAdmin) BulkDisable(context.Context, string, []string) (api.BulkDisableResult, error) {
	return api.BulkDisableResult{}, nil
}

// fakeIdentityPolicyAdmin is the no-op administrator policy port used by the surface
// tests that do not exercise the /identity/admin/policy routes.
type fakeIdentityPolicyAdmin struct{}

func (fakeIdentityPolicyAdmin) GetPolicy(context.Context) (api.IdentityPolicy, int64, error) {
	return api.IdentityPolicy{}, 0, nil
}
func (fakeIdentityPolicyAdmin) SavePolicy(context.Context, string, api.IdentityPolicy, int64) (int64, error) {
	return 0, nil
}
func (fakeIdentityPolicyAdmin) ResetPolicy(context.Context, string, int64) (int64, error) {
	return 0, nil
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
	auth := &fakeAuth{profile: api.Profile{AvatarMode: api.AvatarModeUpload}}
	handler := newHandler(t, auth, fakeIssuer{}, avatars)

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

// TestAvatar_PresetSelectsAndDeletesTheStoredObject pins that a preset selection
// goes through the session-resolved account, calls the capability preset write,
// and deletes the old versioned object; the stored bytes are cleared from the
// fake store.
func TestAvatar_PresetSelectsAndDeletesTheStoredObject(t *testing.T) {
	avatars := newFakeAvatars()
	avatars.load["u1"] = []byte("old-png")
	auth := &fakeAuth{profile: api.Profile{AvatarMode: api.AvatarModeUpload, AvatarVersion: 3}}
	handler := newHandler(t, auth, fakeIssuer{}, avatars)

	recorder := request(t, handler, http.MethodPost, "/identity/avatar/preset", `{"preset":"rocket"}`, "good")
	if recorder.Code != http.StatusOK {
		t.Fatalf("preset select = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if auth.lastUserID != "u1" || auth.lastPreset != "rocket" {
		t.Fatalf("auth last user/preset = %q/%q", auth.lastUserID, auth.lastPreset)
	}
	if len(avatars.deleted) != 1 {
		t.Fatalf("deleted objects = %d, want 1: %+v", len(avatars.deleted), avatars.deleted)
	}
	if avatars.deleted[0] != (fakeAvatarDelete{userID: "u1", version: 3}) {
		t.Fatalf("delete = %+v", avatars.deleted[0])
	}
	if _, ok := avatars.load["u1"]; ok {
		t.Fatal("stored bytes were not cleared")
	}
}

// TestAvatar_PresetRejectsUnknownAtTheCapability maps an invalid preset classified
// by the capability to a 400 without touching the storage port.
func TestAvatar_PresetRejectsUnknownAtTheCapability(t *testing.T) {
	avatars := newFakeAvatars()
	auth := &fakeAuth{presetErr: fmt.Errorf("%w: unknown avatar preset", api.ErrInvalid)}
	handler := newHandler(t, auth, fakeIssuer{}, avatars)

	recorder := request(t, handler, http.MethodPost, "/identity/avatar/preset", `{"preset":"not-a-preset"}`, "good")
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("unknown preset = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if len(avatars.deleted) != 0 {
		t.Fatalf("refused preset still deleted an object: %+v", avatars.deleted)
	}
}

// TestAvatar_ResetRestoresDefaultAndDeletesTheStoredObject pins the default reset
// endpoint: the capability reset is called, the default preset is projected,
// and the old object is deleted under the old version.
func TestAvatar_ResetRestoresDefaultAndDeletesTheStoredObject(t *testing.T) {
	avatars := newFakeAvatars()
	avatars.load["u1"] = []byte("old-png")
	auth := &fakeAuth{profile: api.Profile{AvatarMode: api.AvatarModeUpload, AvatarVersion: 2}}
	handler := newHandler(t, auth, fakeIssuer{}, avatars)

	recorder := request(t, handler, http.MethodPost, "/identity/avatar/default", "", "good")
	if recorder.Code != http.StatusOK {
		t.Fatalf("reset = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if auth.lastPreset != string(api.DefaultAvatarPreset) {
		t.Fatalf("last preset = %q, want %q", auth.lastPreset, api.DefaultAvatarPreset)
	}
	if len(avatars.deleted) != 1 || avatars.deleted[0] != (fakeAvatarDelete{userID: "u1", version: 2}) {
		t.Fatalf("delete records = %+v", avatars.deleted)
	}
}

// TestAvatar_PresetModeDoesNotServeStoredBytes pins the read guard: an account
// on preset mode gets a 404 even if an old stored object lingers in the store.
func TestAvatar_PresetModeDoesNotServeStoredBytes(t *testing.T) {
	avatars := newFakeAvatars()
	avatars.load["u1"] = []byte("old-png")
	auth := &fakeAuth{profile: api.Profile{AvatarMode: api.AvatarModePreset}}
	handler := newHandler(t, auth, fakeIssuer{}, avatars)

	recorder := request(t, handler, http.MethodGet, "/identity/avatar", "", "good")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("preset-mode read = %d body=%s", recorder.Code, recorder.Body.String())
	}
}

// TestAvatar_PresetRoutesRequireOwnSession pins that both new write routes need
// a resolved session.
func TestAvatar_PresetRoutesRequireOwnSession(t *testing.T) {
	handler := newHandler(t, &fakeAuth{}, fakeIssuer{}, newFakeAvatars())
	if recorder := request(t, handler, http.MethodPost, "/identity/avatar/preset", `{"preset":"cat"}`, ""); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous preset select = %d", recorder.Code)
	}
	if recorder := request(t, handler, http.MethodPost, "/identity/avatar/default", "", ""); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous reset = %d", recorder.Code)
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

// TestSettings_ReturnsThePublicSnapshot pins the locked wire contract: the
// route is public and every member arrives with its exact snake_case key.
func TestSettings_ReturnsThePublicSnapshot(t *testing.T) {
	want := defaultPublicSettings()
	handler := newHandlerWithSettings(t, &fakeAuth{}, fakeIssuer{}, nil, &fakeSettings{settings: want})

	recorder := request(t, handler, http.MethodGet, "/identity/settings", "", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("content type = %q", got)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(recorder.Body.Bytes(), &raw); err != nil {
		t.Fatalf("body: %v (%s)", err, recorder.Body.String())
	}
	wantKeys := []string{
		"available", "first_user", "allow_register",
		"require_email_on_register", "require_verification_on_register",
		"email_recovery_enabled", "login_methods", "login_mode", "agreement_title",
		"agreement_content", "oidc_providers", "linux_do_enabled",
	}
	if len(raw) != len(wantKeys) {
		t.Fatalf("wire keys = %d, want exactly %d: %s", len(raw), len(wantKeys), recorder.Body.String())
	}
	for _, key := range wantKeys {
		if _, ok := raw[key]; !ok {
			t.Fatalf("missing wire key %q: %s", key, recorder.Body.String())
		}
	}
	if string(raw["available"]) != "true" {
		t.Fatalf("available = %s, want true", raw["available"])
	}

	var got api.PublicAuthSettings
	if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("snapshot = %+v, want %+v", got, want)
	}
}

func TestSettings_FirstUserIsProjected(t *testing.T) {
	settings := defaultPublicSettings()
	settings.FirstUser = true
	settings.AllowRegister = true
	handler := newHandlerWithSettings(t, &fakeAuth{}, fakeIssuer{}, nil, &fakeSettings{settings: settings})

	recorder := request(t, handler, http.MethodGet, "/identity/settings", "", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	var got api.PublicAuthSettings
	if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.FirstUser || !got.AllowRegister {
		t.Fatalf("bootstrap snapshot = %+v, want first_user and allow_register both true", got)
	}
}

func TestSettings_ProvidersAreProjected(t *testing.T) {
	settings := defaultPublicSettings()
	settings.OIDCProviders = []api.OidcProviderView{
		{ID: "corp-oidc", Label: "corp-oidc"},
		{ID: "partner-idp", Label: "partner-idp"},
	}
	settings.LinuxDOEnabled = true
	handler := newHandlerWithSettings(t, &fakeAuth{}, fakeIssuer{}, nil, &fakeSettings{settings: settings})

	recorder := request(t, handler, http.MethodGet, "/identity/settings", "", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	var raw struct {
		OIDCProviders  []map[string]json.RawMessage `json:"oidc_providers"`
		LinuxDOEnabled bool                         `json:"linux_do_enabled"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode raw: %v", err)
	}
	if len(raw.OIDCProviders) != 2 {
		t.Fatalf("oidc_providers = %d, want 2: %s", len(raw.OIDCProviders), recorder.Body.String())
	}
	for _, provider := range raw.OIDCProviders {
		if len(provider) != 2 {
			t.Fatalf("provider wire keys = %v, want only id and label", provider)
		}
		if _, ok := provider["id"]; !ok {
			t.Fatalf("provider missing id: %v", provider)
		}
		if _, ok := provider["label"]; !ok {
			t.Fatalf("provider missing label: %v", provider)
		}
	}
	if !raw.LinuxDOEnabled {
		t.Fatalf("linux_do_enabled = false, want true: %s", recorder.Body.String())
	}
}

func TestSettings_PortFailureIsUnavailable(t *testing.T) {
	handler := newHandlerWithSettings(t, &fakeAuth{}, fakeIssuer{}, nil,
		&fakeSettings{err: fmt.Errorf("%w: directory read failed", api.ErrUnavailable)})

	recorder := request(t, handler, http.MethodGet, "/identity/settings", "", "")
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("body: %v", err)
	}
	if body["code"] != "identity.unavailable" {
		t.Fatalf("code = %q", body["code"])
	}
	if body["message"] != "service unavailable" {
		t.Fatalf("message = %q", body["message"])
	}
}

func TestSettings_NonGetIsMethodNotAllowed(t *testing.T) {
	handler := newHandlerWithSettings(t, &fakeAuth{}, fakeIssuer{}, nil, &fakeSettings{settings: defaultPublicSettings()})

	recorder := request(t, handler, http.MethodPost, "/identity/settings", "", "")
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", recorder.Code)
	}
	if allow := recorder.Header().Get("Allow"); allow != http.MethodGet {
		t.Fatalf("Allow = %q, want GET", allow)
	}
}

// requestWithClient sends one request with an explicit peer address, User-Agent
// and cookies so the fingerprint extraction can be asserted end to end through
// the handler.
func requestWithClient(t *testing.T, handler *Handler, method, path, body, remoteAddr, userAgent string, headers map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = remoteAddr
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

// TestAuthEvents_CarryPeerFingerprintNotForwardedHeaders pins the transport
// evidence the HTTP surface hands to the capability: IP comes from RemoteAddr
// (X-Forwarded-For / X-Real-IP are ignored), User-Agent is the request header,
// and logout carries the resolved session id as SessionRef.
func TestAuthEvents_CarryPeerFingerprintNotForwardedHeaders(t *testing.T) {
	auth := &fakeAuth{}
	handler := newHandler(t, auth, fakeIssuer{}, newFakeAvatars())
	spoofed := map[string]string{
		"X-Forwarded-For": "198.51.100.7",
		"X-Real-IP":       "198.51.100.8",
	}

	rec := requestWithClient(t, handler, http.MethodPost, "/identity/login",
		`{"login":"alice","password":"pw"}`, "203.0.113.9:54321", "BashartTest/1.0", spoofed)
	if rec.Code != http.StatusOK {
		t.Fatalf("login status = %d body=%s", rec.Code, rec.Body)
	}
	if auth.lastFingerprint.IP != "203.0.113.9" || auth.lastFingerprint.UserAgent != "BashartTest/1.0" {
		t.Fatalf("login fingerprint = %+v, want peer ip and user agent", auth.lastFingerprint)
	}
	if auth.lastFingerprint.SessionRef != "" {
		t.Fatalf("login fingerprint session ref = %q, want empty before a session exists", auth.lastFingerprint.SessionRef)
	}

	rec = requestWithClient(t, handler, http.MethodPost, "/identity/logout", "", "203.0.113.10:1234",
		"BashartTest/2.0", nil, &http.Cookie{Name: session.CookieName, Value: "good"})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d body=%s", rec.Code, rec.Body)
	}
	if auth.lastFingerprint.IP != "203.0.113.10" || auth.lastFingerprint.UserAgent != "BashartTest/2.0" ||
		auth.lastFingerprint.SessionRef != "s1" {
		t.Fatalf("logout fingerprint = %+v, want peer ip, user agent and resolved session ref", auth.lastFingerprint)
	}

	rec = requestWithClient(t, handler, http.MethodPost, "/identity/register",
		`{"username":"alice","email":"a@b.com","password":"correct-horse","accepted_terms":true}`,
		"203.0.113.11:1234", "BashartTest/3.0", nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register status = %d body=%s", rec.Code, rec.Body)
	}
	if auth.lastFingerprint.IP != "203.0.113.11" || auth.lastFingerprint.UserAgent != "BashartTest/3.0" {
		t.Fatalf("register fingerprint = %+v", auth.lastFingerprint)
	}

	rec = requestWithClient(t, handler, http.MethodPost, "/identity/codes/login",
		`{"target":"alice@example.com","channel":"email","code":"123456"}`,
		"203.0.113.12:1234", "BashartTest/4.0", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code login status = %d body=%s", rec.Code, rec.Body)
	}
	if auth.lastFingerprint.IP != "203.0.113.12" || auth.lastFingerprint.UserAgent != "BashartTest/4.0" {
		t.Fatalf("code login fingerprint = %+v", auth.lastFingerprint)
	}

	// The code-send endpoint carries the same peer evidence: the capability
	// charges the per-IP email_code_per_hour budget from it.
	rec = requestWithClient(t, handler, http.MethodPost, "/identity/codes",
		`{"target":"alice@example.com","channel":"email","purpose":"login"}`,
		"203.0.113.14:1234", "BashartTest/6.0", spoofed)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("code send status = %d body=%s", rec.Code, rec.Body)
	}
	if auth.lastFingerprint.IP != "203.0.113.14" || auth.lastFingerprint.UserAgent != "BashartTest/6.0" {
		t.Fatalf("code send fingerprint = %+v", auth.lastFingerprint)
	}

	stateCookie := &http.Cookie{
		Name:  "__Host-bashart-oidc-state",
		Value: fmt.Sprintf("st.%d", time.Now().Add(time.Minute).Unix()),
	}
	rec = requestWithClient(t, handler, http.MethodPost, "/identity/oauth/complete",
		`{"provider":"oidc","code":"code-1","state":"st"}`,
		"203.0.113.13:1234", "BashartTest/5.0", spoofed, stateCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("oauth complete status = %d body=%s", rec.Code, rec.Body)
	}
	if auth.lastOAuth.Fingerprint.IP != "203.0.113.13" || auth.lastOAuth.Fingerprint.UserAgent != "BashartTest/5.0" {
		t.Fatalf("oauth fingerprint = %+v", auth.lastOAuth.Fingerprint)
	}
}

func TestPeerIP_UsesRemoteAddrHostOnly(t *testing.T) {
	cases := []struct {
		remote string
		want   string
	}{
		{"203.0.113.9:54321", "203.0.113.9"},
		{"[2001:db8::1]:443", "2001:db8::1"},
		{"203.0.113.9", "203.0.113.9"},
		{"  203.0.113.9:80  ", "203.0.113.9"},
		{"", ""},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, "/identity/login", nil)
		req.RemoteAddr = tc.remote
		if got := peerIP(req); got != tc.want {
			t.Fatalf("peerIP(%q) = %q, want %q", tc.remote, got, tc.want)
		}
	}
}
