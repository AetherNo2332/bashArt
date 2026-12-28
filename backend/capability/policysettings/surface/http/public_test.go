package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	policyModule "bashart/backend/capability/policysettings"
	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/api/contracttest"
)

// fakeAppearanceReader satisfies the public AppearanceReader port for tests.
type fakeAppearanceReader struct {
	appearance api.PublicAppearance
	err        error
}

func (f *fakeAppearanceReader) PublicAppearance(context.Context) (api.PublicAppearance, error) {
	return f.appearance, f.err
}

// fakeDrawingEngineReader satisfies the DrawingEngineReader port for tests.
type fakeDrawingEngineReader struct {
	engine string
	err    error
}

func (f *fakeDrawingEngineReader) DrawingEngine(context.Context) (string, error) {
	return f.engine, f.err
}

func newFakePublicHandler(t *testing.T, appearance AppearanceReader, engine DrawingEngineReader) *PublicHandler {
	t.Helper()
	handler, err := NewPublic(PublicDeps{Appearance: appearance, DrawingEngine: engine})
	if err != nil {
		t.Fatalf("new public handler: %v", err)
	}
	return handler
}

// newModulePublicHandler builds the public surface over a Module backed by the
// in-memory contracttest double, mirroring the module_test harness.
func newModulePublicHandler(t *testing.T) (*PublicHandler, *contracttest.Memory) {
	t.Helper()
	memory := contracttest.NewMemory()
	module, err := policyModule.New(memory.Deps())
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	handler, err := NewPublic(PublicDeps{Appearance: module, DrawingEngine: module})
	if err != nil {
		t.Fatalf("new public handler: %v", err)
	}
	return handler, memory
}

func TestPublicNew_RejectsPorts(t *testing.T) {
	appearance := &fakeAppearanceReader{}
	engine := &fakeDrawingEngineReader{}
	if _, err := NewPublic(PublicDeps{}); err == nil {
		t.Fatal("nil appearance/drawing engine accepted")
	}
	if _, err := NewPublic(PublicDeps{Appearance: nil, DrawingEngine: engine}); err == nil {
		t.Fatal("nil appearance accepted")
	}
	if _, err := NewPublic(PublicDeps{Appearance: appearance, DrawingEngine: nil}); err == nil {
		t.Fatal("nil drawing engine accepted")
	}
}

func TestPublicAppearance_MissingRowProjectsEmptyAppearance(t *testing.T) {
	handler, _ := newModulePublicHandler(t)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/public/appearance", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	var body api.PublicAppearance
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.BrandName != "" || body.LoginTitle != "" || body.FooterCopyright != "" {
		t.Fatalf("missing row must project empty appearance, got %+v", body)
	}
}

func TestPublicAppearance_ConfiguredRowIsProjected(t *testing.T) {
	handler, memory := newModulePublicHandler(t)
	memory.Plant(api.KeySiteAppearance, json.RawMessage(`{
		"brand_name":"Demo",
		"brand_slug":"legacy-slug",
		"login_title":"欢迎登录",
		"login_description":"演示站点",
		"login_video":"media://login.mp4",
		"login_poster":"media://poster.jpg",
		"seo_title":"Demo SEO",
		"seo_description":"演示描述",
		"footer_copyright":"© 2026 Demo",
		"purchase_link":"https://example.com/buy"
	}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/public/appearance", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	var body api.PublicAppearance
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.BrandName != "Demo" || body.LoginTitle != "欢迎登录" || body.FooterCopyright != "© 2026 Demo" ||
		body.PurchaseLink != "https://example.com/buy" || body.LoginVideo != "media://login.mp4" {
		t.Fatalf("projection = %+v", body)
	}
	// brand_slug has no consumer; a leftover value on an old row must not be
	// re-projected onto the public appearance read.
	if strings.Contains(response.Body.String(), "brand_slug") {
		t.Fatalf("public appearance must not project removed brand_slug: %s", response.Body.String())
	}
}

// TestPublicAppearance_UpdatesAreProjected pins the release-notes sub-structure
// on the public anonymous read: the admin writes it under site_appearance and
// the public axis echoes the same structured updates.
func TestPublicAppearance_UpdatesAreProjected(t *testing.T) {
	handler, memory := newModulePublicHandler(t)
	memory.Plant(api.KeySiteAppearance, json.RawMessage(`{
		"updates": {
			"enabled": true,
			"current_version": "1.2.0",
			"releases": [
				{"id": "r1", "version": "1.2.0", "blocks": [
					{"id": "b1", "type": "text", "text": "更新说明"}
				]}
			]
		}
	}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/public/appearance", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	var body api.PublicAppearance
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !body.Updates.Enabled || body.Updates.CurrentVersion != "1.2.0" ||
		len(body.Updates.Releases) != 1 || body.Updates.Releases[0].Version != "1.2.0" {
		t.Fatalf("updates projection = %+v", body.Updates)
	}
}

// TestPublicWelcome_RouteIsRemoved pins the single-source ruling: the welcome
// gate is projected only through /features (feature_availability.welcomeEnabled),
// so the old independent /public/welcome route must not read or answer.
func TestPublicWelcome_RouteIsRemoved(t *testing.T) {
	handler, memory := newModulePublicHandler(t)
	memory.Plant(api.KeyFeatureAvailability, json.RawMessage(`{"welcomeEnabled":true}`))
	for _, target := range []string{"/public/welcome", "/public/welcome?welcome_enabled=true"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, target, nil))
		if response.Code != http.StatusNotFound {
			t.Fatalf("%s: status = %d, want 404 (body=%s)", target, response.Code, response.Body.String())
		}
		if strings.Contains(response.Body.String(), "welcome_enabled") {
			t.Fatalf("%s: removed route still projects the gate: %s", target, response.Body.String())
		}
	}
}

func TestPublicDrawingEngine_MissingRowProjectsDefault(t *testing.T) {
	handler := newFakePublicHandler(t, &fakeAppearanceReader{}, &fakeDrawingEngineReader{engine: "excalidraw"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/public/drawing-engine", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		DefaultEngine string `json:"default_engine"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.DefaultEngine != "excalidraw" {
		t.Fatalf("default engine = %q, want excalidraw", body.DefaultEngine)
	}
}

func TestPublicDrawingEngine_ConfiguredRowIsProjected(t *testing.T) {
	handler := newFakePublicHandler(t, &fakeAppearanceReader{}, &fakeDrawingEngineReader{engine: "tldraw"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/public/drawing-engine", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		DefaultEngine string `json:"default_engine"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.DefaultEngine != "tldraw" {
		t.Fatalf("engine = %q, want tldraw", body.DefaultEngine)
	}
}

func TestPublicDrawingEngine_ReaderFailureIsClassified(t *testing.T) {
	handler := newFakePublicHandler(t, &fakeAppearanceReader{}, &fakeDrawingEngineReader{err: errors.New("store unavailable")})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/public/drawing-engine", nil))
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
}

func TestPublicDrawingEngine_MethodNotAllowed(t *testing.T) {
	handler := newFakePublicHandler(t, &fakeAppearanceReader{}, &fakeDrawingEngineReader{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/public/drawing-engine", nil))
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", response.Code)
	}
	if allow := response.Header().Get("Allow"); allow != "GET" {
		t.Fatalf("allow = %q", allow)
	}
}

func TestPublic_MethodNotAllowedAndUnknownRoute(t *testing.T) {
	handler, _ := newModulePublicHandler(t)
	post := httptest.NewRecorder()
	handler.ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/public/appearance", strings.NewReader(`{}`)))
	if post.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d", post.Code)
	}
	if allow := post.Header().Get("Allow"); allow != "GET" {
		t.Fatalf("allow = %q", allow)
	}
	unknown := httptest.NewRecorder()
	handler.ServeHTTP(unknown, httptest.NewRequest(http.MethodGet, "/public/unknown", nil))
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown route status = %d", unknown.Code)
	}
}
