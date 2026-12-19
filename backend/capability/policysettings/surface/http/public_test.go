package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/api/contracttest"
	policyModule "bashart/backend/capability/policysettings"
)

// newPublicHandler builds the public surface over a Module backed by the
// in-memory contracttest double, mirroring the module_test harness.
func newPublicHandler(t *testing.T) (*PublicHandler, *contracttest.Memory) {
	t.Helper()
	memory := contracttest.NewMemory()
	module, err := policyModule.New(memory.Deps())
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	handler, err := NewPublic(PublicDeps{Appearance: module, Welcome: module})
	if err != nil {
		t.Fatalf("new public handler: %v", err)
	}
	return handler, memory
}

func TestPublicNew_RejectsPorts(t *testing.T) {
	if _, err := NewPublic(PublicDeps{}); err == nil {
		t.Fatal("nil appearance/welcome ports accepted")
	}
}

func TestPublicAppearance_MissingRowProjectsEmptyAppearance(t *testing.T) {
	handler, _ := newPublicHandler(t)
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
	handler, memory := newPublicHandler(t)
	memory.Plant(api.KeySiteAppearance, json.RawMessage(`{
		"brand_name":"Demo",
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
}

func TestPublicWelcome_MissingFeatureRowFailsClosed(t *testing.T) {
	handler, _ := newPublicHandler(t)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/public/welcome", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		WelcomeEnabled bool `json:"welcome_enabled"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.WelcomeEnabled {
		t.Fatal("missing/corrupt feature row must fail closed to disabled")
	}
}

func TestPublicWelcome_ProjectsFeatureAvailabilitySwitch(t *testing.T) {
	handler, memory := newPublicHandler(t)
	memory.Plant(api.KeyFeatureAvailability, json.RawMessage(`{"welcomeEnabled":true}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/public/welcome", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		WelcomeEnabled bool `json:"welcome_enabled"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !body.WelcomeEnabled {
		t.Fatal("feature_availability.welcomeEnabled=true must project enabled")
	}
}

func TestPublic_MethodNotAllowedAndUnknownRoute(t *testing.T) {
	handler, _ := newPublicHandler(t)
	post := httptest.NewRecorder()
	handler.ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/public/welcome", strings.NewReader(`{}`)))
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
