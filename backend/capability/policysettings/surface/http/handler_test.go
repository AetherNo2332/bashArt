package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/policysettings"
	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/api/contracttest"
	"bashart/backend/foundation/errclass"
)

type fakeStore struct {
	setting  api.Setting
	found    bool
	getErr   error
	setErr   error
	snapErr  error
	actor    string
	key      string
	value    json.RawMessage
	expected int64
	setCalls int
}

func (f *fakeStore) Get(_ context.Context, key string) (api.Setting, bool, error) {
	f.key = key
	if f.getErr != nil {
		return api.Setting{}, false, f.getErr
	}
	return f.setting, f.found, nil
}

func (f *fakeStore) Set(_ context.Context, actorID, key string, rawJSON json.RawMessage, expectedRevision int64) (api.Setting, error) {
	f.setCalls++
	f.actor = actorID
	f.key = key
	f.value = rawJSON
	f.expected = expectedRevision
	if f.setErr != nil {
		return api.Setting{}, f.setErr
	}
	return api.Setting{Key: key, Value: rawJSON, UpdatedBy: actorID, Revision: expectedRevision + 1}, nil
}

func (f *fakeStore) Snapshot(_ context.Context, _ []string) (api.PolicysettingsSnapshot, error) {
	if f.snapErr != nil {
		return api.PolicysettingsSnapshot{}, f.snapErr
	}
	return api.PolicysettingsSnapshot{Values: map[string]json.RawMessage{}}, nil
}

// allowAdmin is the authorization port for tests: the session is already
// resolved before the handler sees it, so the port only hands back the actor.
func allowAdmin(context.Context, *http.Request) (string, error) { return "admin", nil }

func newHandler(t *testing.T, store api.Store) *Handler {
	t.Helper()
	handler, err := New(Deps{Store: store, Authorize: allowAdmin})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return handler
}

func TestNew_RequiresStore(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("nil store accepted")
	}
}

func TestNew_RequiresAuthorize(t *testing.T) {
	if _, err := New(Deps{Store: &fakeStore{}}); err == nil {
		t.Fatal("nil authorize port accepted")
	}
}

func TestServeHTTP_RequiresAdmin(t *testing.T) {
	cases := []struct {
		name      string
		authorize func(context.Context, *http.Request) (string, error)
	}{
		{"authorization rejected", func(context.Context, *http.Request) (string, error) {
			return "", errors.New("administrator authorization is required")
		}},
		{"empty actor", func(context.Context, *http.Request) (string, error) {
			return "  ", nil
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{found: true, getErr: errors.New("store must not be reached before authorization")}
			handler, err := New(Deps{Store: store, Authorize: tc.authorize})
			if err != nil {
				t.Fatalf("new: %v", err)
			}
			for _, req := range []*http.Request{
				httptest.NewRequest(http.MethodGet, "/admin/settings?key="+api.KeyAutoRefundEnabled, nil),
				httptest.NewRequest(http.MethodPut, "/admin/settings/"+api.KeyAutoRefundEnabled, strings.NewReader(`true`)),
			} {
				// A legacy actor header is not a credential.
				req.Header.Set("X-Actor-Id", "admin")
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, req)
				if response.Code != http.StatusForbidden {
					t.Fatalf("%s: status = %d, want 403 (body=%s)", req.Method, response.Code, response.Body.String())
				}
				if !strings.Contains(response.Body.String(), "policysettings.forbidden") {
					t.Fatalf("%s: body = %s", req.Method, response.Body.String())
				}
			}
			if store.setCalls != 0 || store.key != "" {
				t.Fatalf("unauthorized request reached store: calls=%d key=%q", store.setCalls, store.key)
			}
		})
	}
}

func TestServeHTTP_ReadsOneSetting(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	store := &fakeStore{
		found: true,
		setting: api.Setting{
			Key:       api.KeyAutoRefundEnabled,
			Value:     json.RawMessage(`true`),
			UpdatedBy: "admin-1",
			CreatedAt: at,
			UpdatedAt: at,
			Revision:  3,
		},
	}
	handler := newHandler(t, store)

	for _, target := range []string{
		"/admin/settings?key=" + api.KeyAutoRefundEnabled,
		"/admin/settings/" + api.KeyAutoRefundEnabled,
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, target, nil))
		if response.Code != http.StatusOK {
			t.Fatalf("%s: status = %d body=%s", target, response.Code, response.Body.String())
		}
		body := response.Body.String()
		if !strings.Contains(body, `"value":true`) || !strings.Contains(body, `"updated_by":"admin-1"`) || !strings.Contains(body, `"revision":3`) {
			t.Fatalf("%s: body = %s", target, body)
		}
		if store.key != api.KeyAutoRefundEnabled {
			t.Fatalf("key = %q", store.key)
		}
		if content := response.Header().Get("Content-Type"); !strings.HasPrefix(content, "application/json") {
			t.Fatalf("content-type = %q", content)
		}
	}
}

func TestServeHTTP_ReadReportsMissingSettingAs404(t *testing.T) {
	handler := newHandler(t, &fakeStore{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/admin/settings?key="+api.KeyAllowUserS3, nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "policysettings.missing") {
		t.Fatalf("body = %s", response.Body.String())
	}
}

func TestServeHTTP_ReadWithoutKeyIsBadRequest(t *testing.T) {
	handler := newHandler(t, &fakeStore{})
	for _, target := range []string{"/admin/settings", "/admin/settings/", "/admin/settings?key=%20"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, target, nil))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d", target, response.Code)
		}
	}
}

func TestServeHTTP_WritesOneSetting(t *testing.T) {
	store := &fakeStore{}
	handler, err := New(Deps{Store: store, Authorize: func(context.Context, *http.Request) (string, error) {
		return "admin-9", nil
	}})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	request := httptest.NewRequest(http.MethodPut, "/admin/settings/"+api.KeyAllowUserS3, strings.NewReader(`{"nested":true}`))
	// The legacy actor header must not override the authorized session actor.
	request.Header.Set("X-Actor-Id", "admin")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if store.setCalls != 1 || store.actor != "admin-9" || store.key != api.KeyAllowUserS3 {
		t.Fatalf("calls=%d actor=%q key=%q", store.setCalls, store.actor, store.key)
	}
	if string(store.value) != `{"nested":true}` {
		t.Fatalf("value = %q: the surface must forward the body verbatim", string(store.value))
	}
	if store.expected != 0 {
		t.Fatalf("expected_revision defaulted to %d, want 0 (create only)", store.expected)
	}
	if !strings.Contains(response.Body.String(), `"revision":1`) || !strings.Contains(response.Body.String(), `"status":"stored"`) {
		t.Fatalf("body = %s, want status stored and revision 1", response.Body.String())
	}
}

func TestServeHTTP_WriteForwardsExpectedRevision(t *testing.T) {
	store := &fakeStore{}
	handler := newHandler(t, store)
	request := httptest.NewRequest(http.MethodPut, "/admin/settings/"+api.KeyAllowUserS3+"?expected_revision=2", strings.NewReader(`true`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if store.setCalls != 1 || store.expected != 2 {
		t.Fatalf("expected_revision forwarded = %d (calls=%d), want 2", store.expected, store.setCalls)
	}
	if !strings.Contains(response.Body.String(), `"revision":3`) {
		t.Fatalf("body = %s, want revision 3", response.Body.String())
	}
}

func TestServeHTTP_RejectsMalformedExpectedRevision(t *testing.T) {
	for _, raw := range []string{"x", "-1", "1.5", "+1"} {
		store := &fakeStore{}
		handler := newHandler(t, store)
		request := httptest.NewRequest(http.MethodPut, "/admin/settings/"+api.KeyAllowUserS3+"?expected_revision="+raw, strings.NewReader(`true`))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("expected_revision=%q: status = %d, want 400 (body=%s)", raw, response.Code, response.Body.String())
		}
		if store.setCalls != 0 {
			t.Fatalf("expected_revision=%q reached the store", raw)
		}
	}
}

func TestServeHTTP_WriteConflictIs409(t *testing.T) {
	store := &fakeStore{setErr: api.ErrRevisionConflict}
	handler := newHandler(t, store)
	request := httptest.NewRequest(http.MethodPut, "/admin/settings/"+api.KeyAllowUserS3+"?expected_revision=1", strings.NewReader(`true`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 (body=%s)", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"code":"policysettings.conflict"`) {
		t.Fatalf("body = %s", response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "revision is stale") {
		t.Fatalf("body = %s", response.Body.String())
	}
}

func TestServeHTTP_WriteWithoutKeyIsBadRequest(t *testing.T) {
	handler := newHandler(t, &fakeStore{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPut, "/admin/settings", strings.NewReader(`true`)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", response.Code)
	}
}

func TestServeHTTP_WriteRejectsOversizedBody(t *testing.T) {
	handler := newHandler(t, &fakeStore{})
	body := strings.NewReader(`"` + strings.Repeat("a", maxRequestBody) + `"`)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPut, "/admin/settings/"+api.KeyAllowUserS3, body))
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d", response.Code)
	}
}

func TestServeHTTP_MapsClassifiedErrors(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		method string
		target string
		status int
		code   string
	}{
		{name: "invalid key", err: api.ErrInvalidKey, method: http.MethodGet, target: "/admin/settings?key=k", status: http.StatusBadRequest, code: "policysettings.key"},
		{name: "unknown key", err: api.ErrUnknownKey, method: http.MethodPut, target: "/admin/settings/k", status: http.StatusBadRequest, code: "policysettings.unknown_key"},
		{name: "missing key", err: api.ErrMissingKey, method: http.MethodGet, target: "/admin/settings?key=k", status: http.StatusNotFound, code: "policysettings.missing"},
		{name: "invalid value", err: api.ErrInvalidValue, method: http.MethodPut, target: "/admin/settings/k", status: http.StatusBadRequest, code: "policysettings.value"},
		{name: "invalid actor", err: api.ErrInvalidActor, method: http.MethodPut, target: "/admin/settings/k", status: http.StatusBadRequest, code: "policysettings.actor"},
		{name: "revision conflict", err: api.ErrRevisionConflict, method: http.MethodPut, target: "/admin/settings/k", status: http.StatusConflict, code: "policysettings.conflict"},
		{name: "store down", err: api.ErrStoreUnavailable, method: http.MethodGet, target: "/admin/settings?key=k", status: http.StatusServiceUnavailable, code: "policysettings.unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// The sentinel itself must carry the wire code and the class whose
			// HTTPStatus is the status the handler emits.
			if got := errclass.Code(tc.err); got != tc.code {
				t.Fatalf("sentinel errclass.Code = %q, want wire code %q", got, tc.code)
			}
			if got := errclass.ClassOf(tc.err).HTTPStatus(); got != tc.status {
				t.Fatalf("sentinel %s HTTP status = %d, want wire status %d", errclass.ClassOf(tc.err), got, tc.status)
			}
			store := &fakeStore{found: true, getErr: tc.err, setErr: tc.err}
			handler := newHandler(t, store)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(tc.method, tc.target, strings.NewReader(`true`)))
			if response.Code != tc.status {
				t.Fatalf("status = %d, want %d (body=%s)", response.Code, tc.status, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), tc.code) {
				t.Fatalf("body = %s, want code %s", response.Body.String(), tc.code)
			}
		})
	}
}

func TestServeHTTP_WrappedSentinelsKeepTheirClassifiedResponse(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		method string
		target string
		status int
		code   string
	}{
		{
			name:   "wrapped invalid value",
			err:    fmt.Errorf("%w: %q is not a boolean", api.ErrInvalidValue, "k"),
			method: http.MethodPut,
			target: "/admin/settings/k",
			status: http.StatusBadRequest,
			code:   "policysettings.value",
		},
		{
			name:   "wrapped store unavailable",
			err:    fmt.Errorf("read setting: %w", api.ErrStoreUnavailable),
			method: http.MethodGet,
			target: "/admin/settings?key=k",
			status: http.StatusServiceUnavailable,
			code:   "policysettings.unavailable",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{found: true, getErr: tc.err, setErr: tc.err}
			handler := newHandler(t, store)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(tc.method, tc.target, strings.NewReader(`true`)))
			if response.Code != tc.status {
				t.Fatalf("status = %d, want %d (body=%s)", response.Code, tc.status, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), `"code":"`+tc.code+`"`) {
				t.Fatalf("body = %s, want code %s", response.Body.String(), tc.code)
			}
		})
	}
}

func TestServeHTTP_UnknownFailureDoesNotLeakDetail(t *testing.T) {
	handler := newHandler(t, &fakeStore{getErr: errors.New("pq: relation system_settings does not exist")})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/admin/settings?key=k", nil))
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", response.Code)
	}
	if strings.Contains(response.Body.String(), "system_settings") {
		t.Fatalf("internal detail leaked: %s", response.Body.String())
	}
}

func TestServeHTTP_MethodNotAllowed(t *testing.T) {
	handler := newHandler(t, &fakeStore{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodDelete, "/admin/settings", nil))
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", response.Code)
	}
	if allow := response.Header().Get("Allow"); allow != "GET, PUT" {
		t.Fatalf("allow = %q", allow)
	}
}

// TestServeHTTP_ReadLinuxDOConfigNeverEchoesClientSecret covers the read half
// of A4: the admin GET projects a Linux.do row only as has_client_secret, never
// as the stored client_secret, on both the query and path key forms. A
// malformed or non-object row is dropped rather than echoed.
func TestServeHTTP_ReadLinuxDOConfigNeverEchoesClientSecret(t *testing.T) {
	const stored = `{"client_auth_method":"client_secret_post","client_id":"cid-1",` +
		`"client_secret":"super-secret-value","authorization_url":"https://connect.linux.do/oauth2/authorize",` +
		`"token_url":"https://connect.linux.do/oauth2/token","user_info_url":"https://connect.linux.do/api/user",` +
		`"redirect_url":"https://app.example.com/identity/oauth/linuxdo/callback","scopes":"read"}`
	cases := []struct {
		name        string
		value       string
		wantHas     bool
		forbidValue string
		wantClient  string
	}{
		{name: "secret set", value: stored, wantHas: true, forbidValue: "super-secret-value", wantClient: "cid-1"},
		{name: "empty secret", value: `{"client_id":"cid-2","client_secret":""}`, wantHas: false, forbidValue: `"client_secret"`, wantClient: "cid-2"},
		{name: "whitespace secret", value: `{"client_id":"cid-3","client_secret":"   "}`, wantHas: false, forbidValue: `"client_secret"`, wantClient: "cid-3"},
		{name: "malformed row", value: `{"client_secret":"leaked-in-truncated-json"`, wantHas: false, forbidValue: "leaked-in-truncated-json"},
		{name: "non-object row", value: `["leaked-in-array"]`, wantHas: false, forbidValue: "leaked-in-array"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{
				found: true,
				setting: api.Setting{
					Key:       api.KeyLinuxDOConfig,
					Value:     json.RawMessage(tc.value),
					UpdatedBy: "admin-1",
					Revision:  4,
				},
			}
			handler := newHandler(t, store)
			for _, target := range []string{
				"/admin/settings?key=" + api.KeyLinuxDOConfig,
				"/admin/settings/" + api.KeyLinuxDOConfig,
			} {
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, target, nil))
				if response.Code != http.StatusOK {
					t.Fatalf("%s: status = %d body=%s", target, response.Code, response.Body.String())
				}
				body := response.Body.String()
				if tc.forbidValue != "" && strings.Contains(body, tc.forbidValue) {
					t.Fatalf("%s: response leaked %q: %s", target, tc.forbidValue, body)
				}
				if tc.wantHas && strings.Contains(body, `"client_secret"`) {
					t.Fatalf("%s: response still carries a client_secret key: %s", target, body)
				}
				var wire struct {
					Key      string         `json:"key"`
					Value    map[string]any `json:"value"`
					Revision int64          `json:"revision"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &wire); err != nil {
					t.Fatalf("%s: decode response: %v (body=%s)", target, err, body)
				}
				if wire.Key != api.KeyLinuxDOConfig || wire.Revision != 4 {
					t.Fatalf("%s: key/revision = %q/%d", target, wire.Key, wire.Revision)
				}
				if has, ok := wire.Value["has_client_secret"].(bool); !ok || has != tc.wantHas {
					t.Fatalf("%s: has_client_secret = %v (present=%v), want %v", target, wire.Value["has_client_secret"], ok, tc.wantHas)
				}
				if tc.wantClient != "" && wire.Value["client_id"] != tc.wantClient {
					t.Fatalf("%s: client_id = %v, want %q (non-secret fields must survive redaction)", target, wire.Value["client_id"], tc.wantClient)
				}
			}
		})
	}
}

// catalogStore is a fake Store that also exposes the read-only key catalogue.
type catalogStore struct {
	*fakeStore
	descriptors  []api.KeyDescriptor
	catalogCalls int
}

func (c *catalogStore) KeyCatalog() []api.KeyDescriptor {
	c.catalogCalls++
	return c.descriptors
}

// TestServeHTTP_CatalogRequiresAdmin: the catalogue is an administrator-only
// read; a rejected or empty authorization never reaches the catalogue or the
// store.
func TestServeHTTP_CatalogRequiresAdmin(t *testing.T) {
	cases := []struct {
		name      string
		authorize func(context.Context, *http.Request) (string, error)
	}{
		{"authorization rejected", func(context.Context, *http.Request) (string, error) {
			return "", errors.New("administrator authorization is required")
		}},
		{"empty actor", func(context.Context, *http.Request) (string, error) {
			return "  ", nil
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &catalogStore{
				fakeStore:   &fakeStore{found: true, getErr: errors.New("store must not be reached before authorization")},
				descriptors: []api.KeyDescriptor{{Key: "flag", Kind: "bool", Builtin: true}},
			}
			handler, err := New(Deps{Store: store, Authorize: tc.authorize})
			if err != nil {
				t.Fatalf("new: %v", err)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/admin/settings/catalog", nil))
			if response.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403 (body=%s)", response.Code, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), "policysettings.forbidden") {
				t.Fatalf("body = %s", response.Body.String())
			}
			if store.catalogCalls != 0 || store.setCalls != 0 || store.key != "" {
				t.Fatalf("unauthorized request reached the store: catalogCalls=%d setCalls=%d key=%q", store.catalogCalls, store.setCalls, store.key)
			}
		})
	}
}

// TestServeHTTP_CatalogListsBuiltinAndInjectedKeysWithoutValues covers the
// read-only catalogue endpoint end to end over a real Module: built-in keys and
// Deps.Keys-injected keys are both listed with their kind/default/owner tags,
// and planted policy rows (including storage.system and linuxdo_oauth secrets)
// never appear in the response.
func TestServeHTTP_CatalogListsBuiltinAndInjectedKeysWithoutValues(t *testing.T) {
	memory := contracttest.NewMemory()
	deps := memory.Deps()
	deps.Keys = []api.KeySpec{
		{Key: "workbench.image.enabled", Kind: "bool", Default: json.RawMessage(`false`)},
		{Key: "custom.flag", Kind: "bool", Default: json.RawMessage(`true`), Owner: "task"},
	}
	module, err := policysettings.New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	memory.Plant("storage.system", json.RawMessage(`{"bucket":"secret-bucket","access_key_secret":"enc:v1:super-secret"}`))
	memory.Plant(api.KeyLinuxDOConfig, json.RawMessage(`{"client_id":"cid","client_secret":"linuxdo-secret"}`))
	memory.Plant(api.KeyAutoRefundEnabled, json.RawMessage(`true`))
	handler := newHandler(t, module)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/admin/settings/catalog", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if content := response.Header().Get("Content-Type"); !strings.HasPrefix(content, "application/json") {
		t.Fatalf("content-type = %q", content)
	}
	body := response.Body.String()
	for _, forbidden := range []string{"super-secret", "linuxdo-secret", "secret-bucket", "enc:v1:"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("catalogue response leaked %q: %s", forbidden, body)
		}
	}
	var rawBody map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &rawBody); err != nil {
		t.Fatalf("decode raw response: %v (body=%s)", err, body)
	}
	if _, leaked := rawBody["value"]; leaked {
		t.Fatalf("catalogue response carries a top-level value field: %s", body)
	}
	var rawKeys []map[string]json.RawMessage
	if err := json.Unmarshal(rawBody["keys"], &rawKeys); err != nil {
		t.Fatalf("decode raw keys: %v (body=%s)", err, body)
	}
	for i, rawKey := range rawKeys {
		if _, leaked := rawKey["value"]; leaked {
			t.Fatalf("catalogue key descriptor %d carries a value field: %s", i, body)
		}
	}
	var wire struct {
		Keys []api.KeyDescriptor `json:"keys"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &wire); err != nil {
		t.Fatalf("decode response: %v (body=%s)", err, body)
	}
	if len(wire.Keys) != len(module.KeyCatalog()) {
		t.Fatalf("keys = %d, want %d", len(wire.Keys), len(module.KeyCatalog()))
	}
	byKey := make(map[string]api.KeyDescriptor, len(wire.Keys))
	for _, descriptor := range wire.Keys {
		if _, dup := byKey[descriptor.Key]; dup {
			t.Fatalf("key %q listed more than once", descriptor.Key)
		}
		byKey[descriptor.Key] = descriptor
	}
	for _, key := range []string{
		api.KeyAutoRefundEnabled, api.KeyEmailDomainWhitelist, api.KeyAllowUserS3,
		api.KeySMSEmailRegistration, api.KeyWorkbenchEnabled, api.KeyFeatureAvailability,
		api.KeyDrawingEngine, api.KeyResponseInterception,
		api.KeyRequireEmailOnRegister, api.KeyVerificationCodeEnabled, api.KeyLoginMode,
		api.KeyAgreementTitle, api.KeyAgreementContent, api.KeyLinuxDOEnabled,
		api.KeyLinuxDOConfig, api.KeySiteAppearance,
		"storage.system", "storage.setting.",
	} {
		descriptor, ok := byKey[key]
		if !ok {
			t.Fatalf("built-in key %q missing from the catalogue response", key)
		}
		if !descriptor.Builtin {
			t.Fatalf("built-in key %q reported builtin=false", key)
		}
	}
	if descriptor := byKey["storage.setting."]; !descriptor.Prefix || descriptor.Kind != "storage" || descriptor.Default != nil {
		t.Fatalf("prefix descriptor = %+v", descriptor)
	}
	if descriptor := byKey["storage.system"]; descriptor.Prefix || descriptor.Kind != "storage" || descriptor.Default != nil {
		t.Fatalf("storage.system descriptor = %+v", descriptor)
	}
	for key, wantOwner := range map[string]string{
		api.KeyAutoRefundEnabled:       "billing",
		api.KeyEmailDomainWhitelist:    "mail",
		api.KeyAllowUserS3:             "assets",
		api.KeySMSEmailRegistration:    "identity",
		api.KeyWorkbenchEnabled:        "workbench",
		api.KeyFeatureAvailability:     "policysettings",
		api.KeyDrawingEngine:           "policysettings",
		api.KeyResponseInterception:    "policysettings",
		api.KeyRequireEmailOnRegister:  "identity",
		api.KeyVerificationCodeEnabled: "identity",
		api.KeyLoginMode:               "identity",
		api.KeyAgreementTitle:          "identity",
		api.KeyAgreementContent:        "identity",
		api.KeyLinuxDOEnabled:          "identity",
		api.KeyLinuxDOConfig:           "identity",
		api.KeySiteAppearance:          "policysettings",
		"storage.system":               "assets",
		"storage.setting.":             "assets",
	} {
		if got := byKey[key].Owner; got != wantOwner {
			t.Fatalf("owner of %q = %q, want %q", key, got, wantOwner)
		}
	}
	// The seed default is reported from the KeySpec, never the planted row.
	if descriptor := byKey[api.KeyAutoRefundEnabled]; string(descriptor.Default) != `false` {
		t.Fatalf("auto_refund_enabled default = %s, want false", descriptor.Default)
	}
	if descriptor := byKey[api.KeyLinuxDOConfig]; descriptor.Default != nil {
		t.Fatalf("linuxdo_oauth default = %s, want none", descriptor.Default)
	}
	// Injected keys are listed with builtin=false and their declared owner (if any).
	if descriptor := byKey["workbench.image.enabled"]; descriptor.Builtin || descriptor.Owner != "" || descriptor.Kind != "bool" || string(descriptor.Default) != `false` {
		t.Fatalf("injected descriptor = %+v", descriptor)
	}
	if descriptor := byKey["custom.flag"]; descriptor.Builtin || descriptor.Owner != "task" || string(descriptor.Default) != `true` {
		t.Fatalf("injected owner descriptor = %+v", descriptor)
	}
	// A trailing slash addresses the same catalogue endpoint.
	slash := httptest.NewRecorder()
	handler.ServeHTTP(slash, httptest.NewRequest(http.MethodGet, "/admin/settings/catalog/", nil))
	if slash.Code != http.StatusOK || !strings.Contains(slash.Body.String(), `"keys"`) {
		t.Fatalf("catalog/: status = %d body=%s", slash.Code, slash.Body.String())
	}
	// An explicit ?key= still reads that key instead of the catalogue.
	query := httptest.NewRecorder()
	handler.ServeHTTP(query, httptest.NewRequest(http.MethodGet, "/admin/settings/catalog?key="+api.KeyAutoRefundEnabled, nil))
	if query.Code != http.StatusOK || !strings.Contains(query.Body.String(), `"value":true`) {
		t.Fatalf("catalog?key=: status = %d body=%s", query.Code, query.Body.String())
	}
}

// TestServeHTTP_CatalogPathReadsRealKeyWhenRegistered: if a key named "catalog"
// is registered, GET /admin/settings/catalog keeps reading that real key and PUT
// keeps writing it, so a real key read never degrades.
func TestServeHTTP_CatalogPathReadsRealKeyWhenRegistered(t *testing.T) {
	memory := contracttest.NewMemory()
	deps := memory.Deps()
	deps.Keys = []api.KeySpec{{Key: "catalog", Kind: "bool", Default: json.RawMessage(`false`)}}
	module, err := policysettings.New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	ctx := context.Background()
	if _, err := module.Set(ctx, "admin-1", "catalog", json.RawMessage(`true`), 0); err != nil {
		t.Fatalf("set real catalog key: %v", err)
	}
	handler := newHandler(t, module)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/admin/settings/catalog", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	if strings.Contains(body, `"keys":`) {
		t.Fatalf("registered catalog key was shadowed by the catalogue endpoint: %s", body)
	}
	var wire struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &wire); err != nil {
		t.Fatalf("decode response: %v (body=%s)", err, body)
	}
	if wire.Key != "catalog" || string(wire.Value) != `true` {
		t.Fatalf("real key read = %+v", wire)
	}

	write := httptest.NewRecorder()
	handler.ServeHTTP(write, httptest.NewRequest(http.MethodPut, "/admin/settings/catalog?expected_revision=1", strings.NewReader(`false`)))
	if write.Code != http.StatusOK || !strings.Contains(write.Body.String(), `"status":"stored"`) {
		t.Fatalf("PUT real catalog key: status = %d body=%s", write.Code, write.Body.String())
	}
}

// TestServeHTTP_CatalogPathWithoutCatalogueFallsBackToKeyRead: a Store that
// does not implement CatalogReader keeps the plain /admin/settings/{key} read.
func TestServeHTTP_CatalogPathWithoutCatalogueFallsBackToKeyRead(t *testing.T) {
	store := &fakeStore{
		found: true,
		setting: api.Setting{
			Key:      "catalog",
			Value:    json.RawMessage(`true`),
			Revision: 2,
		},
	}
	handler := newHandler(t, store)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/admin/settings/catalog", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if store.key != "catalog" {
		t.Fatalf("key = %q, want catalog", store.key)
	}
	if !strings.Contains(response.Body.String(), `"value":true`) {
		t.Fatalf("body = %s", response.Body.String())
	}
}

// TestServeHTTP_CatalogMethodNotAllowed: the catalogue endpoint is read-only
// (Allow: GET), while other settings paths keep the GET, PUT surface.
func TestServeHTTP_CatalogMethodNotAllowed(t *testing.T) {
	store := &catalogStore{
		fakeStore:   &fakeStore{},
		descriptors: []api.KeyDescriptor{{Key: "flag", Kind: "bool", Builtin: true}},
	}
	handler := newHandler(t, store)
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(method, "/admin/settings/catalog", strings.NewReader(`true`)))
		if response.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s catalog: status = %d, want 405 (body=%s)", method, response.Code, response.Body.String())
		}
		if allow := response.Header().Get("Allow"); allow != "GET" {
			t.Fatalf("%s catalog: allow = %q, want GET", method, allow)
		}
		if !strings.Contains(response.Body.String(), "policysettings.method") {
			t.Fatalf("%s catalog: body = %s", method, response.Body.String())
		}
	}
	if store.setCalls != 0 {
		t.Fatalf("catalog method rejection reached the store: setCalls=%d", store.setCalls)
	}
	other := httptest.NewRecorder()
	handler.ServeHTTP(other, httptest.NewRequest(http.MethodDelete, "/admin/settings/flag", nil))
	if other.Code != http.StatusMethodNotAllowed {
		t.Fatalf("flag delete: status = %d, want 405", other.Code)
	}
	if allow := other.Header().Get("Allow"); allow != "GET, PUT" {
		t.Fatalf("flag delete: allow = %q, want GET, PUT", allow)
	}
}

func newResetModule(t *testing.T) (*policysettings.Module, *contracttest.Memory) {
	t.Helper()
	memory := contracttest.NewMemory()
	deps := memory.Deps()
	deps.Reset = memory
	module, err := policysettings.New(deps)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return module, memory
}

func TestServeHTTP_DELETEAppearanceResets(t *testing.T) {
	module, memory := newResetModule(t)
	memory.Plant(api.KeySiteAppearance, json.RawMessage(`{"brand_name":"Acme"}`))
	handler := newHandler(t, module)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodDelete, "/admin/settings/"+api.KeySiteAppearance, nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if _, ok := memory.Row(api.KeySiteAppearance); ok {
		t.Fatal("appearance row still present after DELETE")
	}
	audited := false
	for _, entry := range memory.Audit.Entries() {
		if entry.Action == "policysettings.reset" && entry.TargetID == api.KeySiteAppearance {
			audited = true
		}
	}
	if !audited {
		t.Fatal("DELETE reset did not record a reset audit entry")
	}
}

func TestServeHTTP_DELETEAppearanceMissingIs404(t *testing.T) {
	module, _ := newResetModule(t)
	handler := newHandler(t, module)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodDelete, "/admin/settings/"+api.KeySiteAppearance, nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
}

func TestServeHTTP_DELETEOtherKeyIs405(t *testing.T) {
	module, _ := newResetModule(t)
	handler := newHandler(t, module)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodDelete, "/admin/settings/"+api.KeyAutoRefundEnabled, nil))
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if allow := response.Header().Get("Allow"); allow != "GET, PUT" {
		t.Fatalf("allow = %q, want GET, PUT", allow)
	}
}
