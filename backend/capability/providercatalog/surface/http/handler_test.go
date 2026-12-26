package http_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/providercatalog"
	"bashart/backend/capability/providercatalog/api"
	"bashart/backend/capability/providercatalog/api/contracttest"
	surface "bashart/backend/capability/providercatalog/surface/http"
)

func newAdminHandler(t *testing.T, authorize func(context.Context, *http.Request) (string, error)) http.Handler {
	t.Helper()
	deps, _ := contracttest.NewDeps()
	mod, err := providercatalog.New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	handler, err := surface.New(surface.Deps{Catalog: mod, Authorize: authorize})
	if err != nil {
		t.Fatalf("surface.New: %v", err)
	}
	return handler
}

func allowAdmin(_ context.Context, _ *http.Request) (string, error) {
	return "admin-1", nil
}

func denyAdmin(_ context.Context, _ *http.Request) (string, error) {
	return "", errors.New("not an admin")
}

func doRequest(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func decodeBody(t *testing.T, w *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), dst); err != nil {
		t.Fatalf("decode %s: %v", w.Body.String(), err)
	}
}

func TestSurface_AuthorizationPrecedesMethodAndPath(t *testing.T) {
	h := newAdminHandler(t, denyAdmin)
	cases := []struct{ method, path string }{
		{http.MethodGet, "/admin/provider-catalog"},
		{http.MethodPost, "/admin/provider-catalog"},
		{http.MethodPost, "/admin/provider-catalog/refresh"},
		{http.MethodPost, "/admin/provider-catalog/alpha/verify"},
		{http.MethodPost, "/admin/provider-catalog/alpha/install"},
		{http.MethodDelete, "/admin/provider-catalog/does-not-exist/verify"},
		{http.MethodGet, "/admin/provider-catalog/unknown"},
	}
	for _, tc := range cases {
		w := doRequest(h, tc.method, tc.path, `{}`)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s = %d, want 403", tc.method, tc.path, w.Code)
		}
		var body map[string]string
		decodeBody(t, w, &body)
		if body["code"] != "providercatalog.forbidden" {
			t.Errorf("%s %s code = %q, want providercatalog.forbidden", tc.method, tc.path, body["code"])
		}
	}
}

func TestSurface_MethodGateAndFourExactRoutes(t *testing.T) {
	h := newAdminHandler(t, allowAdmin)
	methodCases := []struct{ method, path, allow string }{
		{http.MethodPost, "/admin/provider-catalog", "GET"},
		{http.MethodGet, "/admin/provider-catalog/refresh", "POST"},
		{http.MethodGet, "/admin/provider-catalog/alpha/verify", "POST"},
		{http.MethodGet, "/admin/provider-catalog/alpha/install", "POST"},
	}
	for _, tc := range methodCases {
		w := doRequest(h, tc.method, tc.path, "")
		if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != tc.allow {
			t.Errorf("%s %s = %d Allow=%q, want 405/%s", tc.method, tc.path, w.Code, w.Header().Get("Allow"), tc.allow)
		}
	}
	if w := doRequest(h, http.MethodGet, "/admin/provider-catalog/refresh/verify", ""); w.Code != http.StatusNotFound {
		t.Fatalf("unknown route = %d, want 404", w.Code)
	}

	// GET /admin/provider-catalog (wire keys must be snake_case)
	w := doRequest(h, http.MethodGet, "/admin/provider-catalog", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET catalog = %d %s", w.Code, w.Body.String())
	}
	var raw map[string]any
	decodeBody(t, w, &raw)
	if raw["source"] != providercatalog.SourceLive || raw["fetched_at"] == nil || raw["updated_at"] == nil {
		t.Fatalf("catalog envelope = %+v", raw)
	}
	providers := raw["providers"].([]any)
	if len(providers) != 1 {
		t.Fatalf("providers = %v, want 1 active provider", providers)
	}
	alpha := providers[0].(map[string]any)
	for _, key := range []string{"id", "name", "tags", "logo", "summary", "website", "starts_at", "ends_at", "permanent", "base_url", "key_guide", "models", "installed_count"} {
		if _, ok := alpha[key]; !ok {
			t.Errorf("provider missing snake_case key %q", key)
		}
	}
	keyGuide := alpha["key_guide"].(map[string]any)
	for _, key := range []string{"url", "steps", "key_pattern", "promo"} {
		if _, ok := keyGuide[key]; !ok {
			t.Errorf("key_guide missing snake_case key %q", key)
		}
	}
	model := alpha["models"].([]any)[0].(map[string]any)
	for _, key := range []string{"model_key", "provider_model_key", "display_name", "capability", "protocol", "description", "icon", "supported", "unsupported_reason", "price_tiers"} {
		if _, ok := model[key]; !ok {
			t.Errorf("model missing snake_case key %q", key)
		}
	}
	tier := model["price_tiers"].([]any)[0].(map[string]any)
	for _, key := range []string{"selector", "billing_mode", "cost_unit_microcredits", "cost_input_microcredits", "cost_output_microcredits", "cost_cached_microcredits", "cost_cache_write_microcredits"} {
		if _, ok := tier[key]; !ok {
			t.Errorf("price_tier missing snake_case key %q", key)
		}
	}
	if selector, ok := tier["selector"].(map[string]any); !ok || len(selector) != 0 {
		t.Errorf("null catalog selector wire = %#v, want empty object {}", tier["selector"])
	}
	imageModel := alpha["models"].([]any)[1].(map[string]any)
	imageTier := imageModel["price_tiers"].([]any)[0].(map[string]any)
	imageSelector, ok := imageTier["selector"].(map[string]any)
	if !ok || imageSelector["resolution"] != "1024x1024" || len(imageSelector) != 1 {
		t.Errorf("normalized selector wire = %#v, want {resolution:1024x1024}", imageTier["selector"])
	}

	// POST /admin/provider-catalog/refresh
	w = doRequest(h, http.MethodPost, "/admin/provider-catalog/refresh", "")
	if w.Code != http.StatusOK {
		t.Fatalf("refresh = %d %s", w.Code, w.Body.String())
	}
	decodeBody(t, w, &raw)
	if raw["source"] != providercatalog.SourceLive {
		t.Fatalf("refresh source = %v, want live", raw["source"])
	}

	// POST /admin/provider-catalog/{id}/verify
	w = doRequest(h, http.MethodPost, "/admin/provider-catalog/alpha/verify", `{"api_key":"sk-1"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("verify = %d %s", w.Code, w.Body.String())
	}
	var verify api.VerifyResult
	decodeBody(t, w, &verify)
	if verify.UpstreamModelCount != 3 || len(verify.AvailableModels) != 2 {
		t.Fatalf("verify result = %+v", verify)
	}

	// POST /admin/provider-catalog/{id}/install
	w = doRequest(h, http.MethodPost, "/admin/provider-catalog/alpha/install",
		`{"name":"My Alpha","api_key":"sk-1","markup_percent":10,"models":[{"model_key":"alpha/chat","markup_percent":null}],"enabled":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("install = %d %s", w.Code, w.Body.String())
	}
	var install api.InstallResult
	decodeBody(t, w, &install)
	if install.ChannelID != "CHANNEL-1" || install.InstalledModelCount != 1 {
		t.Fatalf("install result = %+v", install)
	}
}

type stubCatalog struct {
	err error
}

func (s stubCatalog) View(context.Context) (api.CatalogView, error) {
	return api.CatalogView{}, s.err
}
func (s stubCatalog) Refresh(context.Context) (api.CatalogView, error) {
	return api.CatalogView{}, s.err
}
func (s stubCatalog) Verify(context.Context, string, api.VerifyRequest) (api.VerifyResult, error) {
	return api.VerifyResult{}, s.err
}
func (s stubCatalog) Install(context.Context, string, string, api.InstallRequest) (api.InstallResult, error) {
	return api.InstallResult{}, s.err
}

func TestSurface_ErrorClassification(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{api.ErrInvalidInput, http.StatusBadRequest, "providercatalog.invalid_input"},
		{api.ErrForbidden, http.StatusForbidden, "providercatalog.forbidden"},
		{api.ErrNotFound, http.StatusNotFound, "providercatalog.not_found"},
		{api.ErrConflict, http.StatusConflict, "providercatalog.conflict"},
		{api.ErrInvalidCredentials, http.StatusBadGateway, "providercatalog.invalid_credentials"},
		{api.ErrUpstreamUnavailable, http.StatusBadGateway, "providercatalog.unavailable"},
		{api.ErrUnavailable, http.StatusServiceUnavailable, "providercatalog.unavailable"},
	}
	for _, tc := range cases {
		h, err := surface.New(surface.Deps{Catalog: stubCatalog{err: tc.err}, Authorize: allowAdmin})
		if err != nil {
			t.Fatalf("surface.New: %v", err)
		}
		w := doRequest(h, http.MethodGet, "/admin/provider-catalog", "")
		if w.Code != tc.status {
			t.Errorf("err %v: status = %d, want %d", tc.err, w.Code, tc.status)
		}
		var body map[string]string
		decodeBody(t, w, &body)
		if body["code"] != tc.code {
			t.Errorf("err %v: code = %q, want %q", tc.err, body["code"], tc.code)
		}
	}
	h := newAdminHandler(t, allowAdmin)
	w := doRequest(h, http.MethodPost, "/admin/provider-catalog/alpha/verify", `{"api_key":"sk-1","extra":1}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unknown field = %d, want 400", w.Code)
	}
	w = doRequest(h, http.MethodPost, "/admin/provider-catalog/alpha/install", `{"api_key":`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid json = %d, want 400", w.Code)
	}
}
