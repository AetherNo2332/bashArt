package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/policy"
)

func newFeaturesHandler(t *testing.T, store api.Store) *FeaturesHandler {
	t.Helper()
	p, err := policy.New(policy.Deps{})
	if err != nil {
		t.Fatalf("new policy: %v", err)
	}
	handler, err := NewFeaturesHandler(FeaturesDeps{Store: store, Policy: p})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return handler
}

func TestFeaturesNew_RejectsPorts(t *testing.T) {
	p, _ := policy.New(policy.Deps{})
	if _, err := NewFeaturesHandler(FeaturesDeps{Store: nil, Policy: p}); err == nil {
		t.Fatal("nil store accepted")
	}
	if _, err := NewFeaturesHandler(FeaturesDeps{Store: &fakeStore{}, Policy: nil}); err == nil {
		t.Fatal("nil policy accepted")
	}
}

func TestFeatures_MissingRowProjectsDefaults(t *testing.T) {
	handler := newFeaturesHandler(t, &fakeStore{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/features", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		Configured bool `json:"configured"`
		Features   struct {
			WelcomeEnabled bool `json:"welcomeEnabled"`
		} `json:"features"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Configured {
		t.Fatal("missing row must project configured=false")
	}
	if !body.Features.WelcomeEnabled {
		t.Fatal("default welcome surface must be open")
	}
}

func TestFeatures_ConfiguredRowIsProjected(t *testing.T) {
	store := &fakeStore{
		found: true,
		setting: api.Setting{
			Key:   api.KeyFeatureAvailability,
			Value: json.RawMessage(`{"welcomeEnabled":false,"imageWorkbenchEnabled":true}`),
		},
	}
	handler := newFeaturesHandler(t, store)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/features", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		Configured bool `json:"configured"`
		Features   struct {
			WelcomeEnabled        bool `json:"welcomeEnabled"`
			ImageWorkbenchEnabled bool `json:"imageWorkbenchEnabled"`
		} `json:"features"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !body.Configured || body.Features.WelcomeEnabled || !body.Features.ImageWorkbenchEnabled {
		t.Fatalf("projection = %+v", body)
	}
}

func TestFeatures_CorruptRowFailsClosed(t *testing.T) {
	store := &fakeStore{
		found:   true,
		setting: api.Setting{Key: api.KeyFeatureAvailability, Value: json.RawMessage(`"yes"`)},
	}
	handler := newFeaturesHandler(t, store)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/features", nil))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
}

func TestFeatures_MethodNotAllowed(t *testing.T) {
	handler := newFeaturesHandler(t, &fakeStore{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/features", strings.NewReader(`{}`)))
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", response.Code)
	}
	if allow := response.Header().Get("Allow"); allow != "GET" {
		t.Fatalf("allow = %q", allow)
	}
}
