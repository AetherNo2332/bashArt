package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/protocol"
	"bashart/backend/capability/protocol/api"
	"bashart/backend/capability/protocol/api/contracttest"
)

type fakeRegistry struct {
	items []api.Metadata

	lastSurface            api.Surface
	lastCapability         api.Capability
	lastIncludeUnavailable bool
	listCalls              int
}

func (f *fakeRegistry) Resolve(string) (api.Adapter, bool) { return nil, false }

func (f *fakeRegistry) List(surface api.Surface, capability api.Capability, includeUnavailable bool) []api.Metadata {
	f.listCalls++
	f.lastSurface = surface
	f.lastCapability = capability
	f.lastIncludeUnavailable = includeUnavailable
	return f.items
}

func (f *fakeRegistry) IsCapability(string, api.Capability) bool { return false }

type fakeCapabilities struct {
	specs map[string]*api.CapabilitySpec
}

func (f fakeCapabilities) Capabilities(id string) *api.CapabilitySpec { return f.specs[id] }

func testHandler(t *testing.T, reg api.Registry, authorize func(context.Context, *http.Request) (string, error)) *Handler {
	t.Helper()
	return testHandlerWithCapabilities(t, reg, fakeCapabilities{}, authorize)
}

func testHandlerWithCapabilities(t *testing.T, reg api.Registry, caps api.CapabilityProvider, authorize func(context.Context, *http.Request) (string, error)) *Handler {
	t.Helper()
	h, err := New(Deps{Registry: reg, Capabilities: caps, Authorize: authorize})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return h
}

func sampleCapabilitySpec() *api.CapabilitySpec {
	min, max, step := 1.0, 10.0, 1.0
	return &api.CapabilitySpec{
		Ratios: &api.FieldSpec{
			Control: "select", Kind: "ratio", Values: []string{"1:1", "16:9"}, Default: "1:1",
		},
		MaxOutputs: &api.FieldSpec{
			Control: "number", Kind: "count", Min: &min, Max: &max, Step: &step, Default: 1.0,
		},
		ContextWindow: &api.FieldSpec{
			Control: "number", Kind: "context_window", Min: &min, Step: &step, Integer: true,
		},
		MaxOutputTokens: &api.FieldSpec{
			Control: "number", Kind: "max_output_tokens", Min: &min, Step: &step, Integer: true,
		},
	}
}

func allowAdmin(context.Context, *http.Request) (string, error) { return "admin", nil }

func sampleMetadata() api.Metadata {
	return api.Metadata{
		ID: "chat-completion", Version: "1.0.0", Name: "Chat Completion", Vendor: "openai",
		Categories:    []api.Capability{api.CapabilityText},
		Scopes:        []api.Surface{api.SurfaceAdminSystemChannel},
		Enabled:       true,
		LegacyAliases: []string{"legacy-chat"}, UnavailableReason: "offline", Execution: "sync",
		RequiresPublicMediaURLs: true, DetachedPolling: true, IdempotentCreate: true,
	}
}

func TestGetProtocolsProjectsCatalog(t *testing.T) {
	reg := &fakeRegistry{items: []api.Metadata{sampleMetadata()}}
	caps := fakeCapabilities{specs: map[string]*api.CapabilitySpec{"chat-completion": sampleCapabilitySpec()}}
	h := testHandlerWithCapabilities(t, reg, caps, allowAdmin)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/protocols", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var got []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode body: %v; body=%s", err, rec.Body.String())
	}
	if len(got) != 1 {
		t.Fatalf("items = %d, want 1", len(got))
	}
	item := got[0]
	for key, want := range map[string]any{
		"id": "chat-completion", "version": "1.0.0", "vendor": "openai",
	} {
		if item[key] != want {
			t.Fatalf("%s = %v, want %v", key, item[key], want)
		}
	}
	if _, ok := item["categories"]; !ok {
		t.Fatal("categories missing from projection")
	}
	if _, ok := item["scopes"]; !ok {
		t.Fatal("scopes missing from projection")
	}
	capabilities, ok := item["capabilities"].(map[string]any)
	if !ok {
		t.Fatalf("capabilities missing from projection: %#v", item["capabilities"])
	}
	ratios, ok := capabilities["ratios"].(map[string]any)
	if !ok || ratios["kind"] != "ratio" {
		t.Fatalf("capabilities.ratios = %#v, want ratio field spec", capabilities["ratios"])
	}
	for _, key := range []string{"context_window", "max_output_tokens"} {
		field, ok := capabilities[key].(map[string]any)
		if !ok || field["control"] != "number" || field["kind"] != key || field["integer"] != true {
			t.Fatalf("capabilities.%s = %#v", key, capabilities[key])
		}
	}
	// json:"-" fields must never be projected to the client.
	for _, key := range []string{
		"legacyAliases", "unavailableReason", "execution",
		"requiresPublicMediaURLs", "detachedPolling", "idempotentCreate",
	} {
		if _, ok := item[key]; ok {
			t.Fatalf("private field %q leaked into projection", key)
		}
	}
	if reg.listCalls != 1 {
		t.Fatalf("List calls = %d, want 1", reg.listCalls)
	}
}

func TestGetProtocolsProjectsManifestTokenLimitDeclarations(t *testing.T) {
	module, err := protocol.New(contracttest.DepsWithManifests(nil))
	if err != nil {
		t.Fatalf("protocol.New: %v", err)
	}
	ids := []string{"chat-completion", "deepseek-chat", "newapi-chat"}
	items := make([]api.Metadata, 0, len(ids))
	for _, id := range ids {
		items = append(items, api.Metadata{
			ID: id, Version: "2.0.0", Name: id, Vendor: "test",
			Categories: []api.Capability{api.CapabilityText},
			Scopes:     []api.Surface{api.SurfaceAdminSystemChannel},
			Enabled:    true,
		})
	}
	h := testHandlerWithCapabilities(t, &fakeRegistry{items: items}, module, allowAdmin)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/protocols", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var got []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode body: %v; body=%s", err, rec.Body.String())
	}
	if len(got) != len(ids) {
		t.Fatalf("items = %d, want %d", len(got), len(ids))
	}
	for i, id := range ids {
		item := got[i]
		if item["id"] != id {
			t.Fatalf("item %d id = %v, want %v", i, item["id"], id)
		}
		capabilities, ok := item["capabilities"].(map[string]any)
		if !ok {
			t.Fatalf("%s capabilities missing: %#v", id, item["capabilities"])
		}
		for _, key := range []string{"context_window", "max_output_tokens"} {
			field, ok := capabilities[key].(map[string]any)
			if !ok {
				t.Fatalf("%s capabilities.%s missing: %#v", id, key, capabilities)
			}
			if field["control"] != "number" || field["kind"] != key || field["integer"] != true ||
				field["min"] != float64(1) || field["step"] != float64(1) {
				t.Fatalf("%s capabilities.%s = %#v", id, key, field)
			}
			if _, exists := field["default"]; exists {
				t.Fatalf("%s capabilities.%s must not declare a default: %#v", id, key, field)
			}
		}
	}
}

func TestGetProtocolsOmitsCapabilitiesOnMiss(t *testing.T) {
	hit := sampleMetadata()
	miss := sampleMetadata()
	miss.ID = "uncatalogued-protocol"
	reg := &fakeRegistry{items: []api.Metadata{hit, miss}}
	caps := fakeCapabilities{specs: map[string]*api.CapabilitySpec{"chat-completion": sampleCapabilitySpec()}}
	h := testHandlerWithCapabilities(t, reg, caps, allowAdmin)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/protocols", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var got []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode body: %v; body=%s", err, rec.Body.String())
	}
	if len(got) != 2 {
		t.Fatalf("items = %d, want 2", len(got))
	}
	if _, ok := got[0]["capabilities"]; !ok {
		t.Fatal("first row has no capabilities")
	}
	if _, ok := got[1]["capabilities"]; ok {
		t.Fatal("capability miss must be omitted")
	}
}

func TestGetProtocolsForwardsQueryFilters(t *testing.T) {
	reg := &fakeRegistry{}
	h := testHandler(t, reg, allowAdmin)
	rec := httptest.NewRecorder()
	target := "/admin/protocols?surface=" + api.SurfaceAdminSystemChannel + "&capability=video"
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if reg.lastSurface != api.SurfaceAdminSystemChannel {
		t.Fatalf("surface = %q, want %q", reg.lastSurface, api.SurfaceAdminSystemChannel)
	}
	if reg.lastCapability != api.CapabilityVideo {
		t.Fatalf("capability = %q, want %q", reg.lastCapability, api.CapabilityVideo)
	}
	if reg.lastIncludeUnavailable {
		t.Fatal("includeUnavailable must be false for the read-only catalog")
	}
}

func TestGetProtocolsEmptyListIsArray(t *testing.T) {
	h := testHandler(t, &fakeRegistry{}, allowAdmin)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/protocols", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != "[]" {
		t.Fatalf("empty body = %q, want []", got)
	}
}

func TestGetProtocolsTrailingSlashStillRoutes(t *testing.T) {
	reg := &fakeRegistry{items: []api.Metadata{sampleMetadata()}}
	h := testHandler(t, reg, allowAdmin)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/protocols/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestGetProtocolsAuthorizationFailClosed(t *testing.T) {
	cases := []struct {
		name      string
		authorize func(context.Context, *http.Request) (string, error)
	}{
		{"authorize_error", func(context.Context, *http.Request) (string, error) {
			return "", errors.New("denied")
		}},
		{"blank_actor", func(context.Context, *http.Request) (string, error) {
			return "   ", nil
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reg := &fakeRegistry{items: []api.Metadata{sampleMetadata()}}
			h := testHandler(t, reg, tc.authorize)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/protocols", nil))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", rec.Code)
			}
			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if body["code"] != "protocol.forbidden" {
				t.Fatalf("code = %q, want protocol.forbidden", body["code"])
			}
			if reg.listCalls != 0 {
				t.Fatalf("registry consulted before authorization: %d calls", reg.listCalls)
			}
		})
	}
}

func TestErrorClassification(t *testing.T) {
	cases := []struct {
		name, path, method, code string
		status                   int
	}{
		{"unknown_path", "/admin/unknown", http.MethodGet, "protocol.not_found", http.StatusNotFound},
		{"wrong_method", "/admin/protocols", http.MethodPost, "protocol.method_not_allowed", http.StatusMethodNotAllowed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reg := &fakeRegistry{}
			h := testHandler(t, reg, allowAdmin)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if body["code"] != tc.code {
				t.Fatalf("code = %q, want %q", body["code"], tc.code)
			}
			if reg.listCalls != 0 {
				t.Fatalf("registry consulted on rejected request: %d calls", reg.listCalls)
			}
		})
	}
}

func TestNewRequiresDeps(t *testing.T) {
	reg := &fakeRegistry{}
	cases := []struct {
		name string
		deps Deps
	}{
		{"nil_registry", Deps{Capabilities: fakeCapabilities{}, Authorize: allowAdmin}},
		{"nil_capabilities", Deps{Registry: reg, Authorize: allowAdmin}},
		{"nil_authorize", Deps{Registry: reg, Capabilities: fakeCapabilities{}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(tc.deps); err == nil {
				t.Fatalf("%s was accepted", tc.name)
			}
		})
	}
}
