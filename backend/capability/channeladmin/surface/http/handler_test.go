package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/channeladmin/api"
)

type fakeDirectory struct {
	channels    []api.Channel
	modelHealth []api.ChannelModelHealthSnapshot
}

func (f *fakeDirectory) Channel(context.Context, string) (api.Channel, error) {
	return api.Channel{}, nil
}
func (f *fakeDirectory) Channels(context.Context, string, bool) ([]api.Channel, error) {
	return f.channels, nil
}
func (f *fakeDirectory) ChannelModel(context.Context, string, string) (api.ChannelModel, error) {
	return api.ChannelModel{}, nil
}
func (f *fakeDirectory) ChannelModelByID(context.Context, string) (api.ChannelModel, error) {
	return api.ChannelModel{}, nil
}
func (f *fakeDirectory) ChannelModels(context.Context, string, bool) ([]api.ChannelModel, error) {
	return nil, nil
}
func (f *fakeDirectory) PriceTier(context.Context, string) (api.PriceTier, error) {
	return api.PriceTier{}, nil
}
func (f *fakeDirectory) PriceTiers(context.Context, string, bool) ([]api.PriceTier, error) {
	return nil, nil
}
func (f *fakeDirectory) MatchPriceTier(context.Context, string, api.PriceTierSelector) (api.PriceTier, error) {
	return api.PriceTier{}, nil
}
func (f *fakeDirectory) ChannelModelSnapshot(context.Context, bool) ([]api.ChannelModelRow, error) {
	return nil, nil
}
func (f *fakeDirectory) ChannelHealth(context.Context) ([]api.ChannelHealthSnapshot, error) {
	return nil, nil
}
func (f *fakeDirectory) ChannelModelHealth(context.Context, string) ([]api.ChannelModelHealthSnapshot, error) {
	return f.modelHealth, nil
}

type fakeAdmin struct {
	createCalls    int
	toggleActor    string
	toggleID       string
	toggleEnabled  bool
	importedFile   api.ChannelTransferFile
	importResult   api.ChannelTransferResult
	importErr      error
	exportIDs      []string
	saveTierCalls  int
	lastTier       api.PriceTier
	saveModelCalls int
}

func (f *fakeAdmin) CreateChannel(context.Context, string, api.ChannelWrite) (api.Channel, error) {
	f.createCalls++
	return api.Channel{ID: "c1", Scope: api.ScopeSystem}, nil
}
func (f *fakeAdmin) UpdateChannel(context.Context, string, api.ChannelWrite) (api.Channel, error) {
	return api.Channel{}, nil
}
func (f *fakeAdmin) DeleteChannel(context.Context, string, string) error { return nil }
func (f *fakeAdmin) UpdateChannelEnabled(context.Context, string, string, bool) (api.Channel, error) {
	return api.Channel{}, nil
}
func (f *fakeAdmin) UpdateConcurrencyLimit(context.Context, string, string, int) (api.Channel, error) {
	return api.Channel{}, nil
}
func (f *fakeAdmin) SaveChannelModel(context.Context, string, api.ChannelModelWrite) (api.ChannelModel, error) {
	f.saveModelCalls++
	return api.ChannelModel{}, nil
}
func (f *fakeAdmin) DeleteChannelModel(context.Context, string, string) error { return nil }
func (f *fakeAdmin) SavePriceTier(_ context.Context, _ string, tier api.PriceTier) (api.PriceTier, error) {
	f.saveTierCalls++
	f.lastTier = tier
	return api.PriceTier{}, nil
}
func (f *fakeAdmin) DeletePriceTier(context.Context, string, string) error { return nil }
func (f *fakeAdmin) ToggleChannelModel(_ context.Context, actor, id string, enabled bool) (api.ChannelModel, error) {
	f.toggleActor = actor
	f.toggleID = id
	f.toggleEnabled = enabled
	return api.ChannelModel{}, nil
}
func (f *fakeAdmin) ReorderChannels(context.Context, string, []string) error { return nil }
func (f *fakeAdmin) ReorderChannelModels(context.Context, string, string, []string) error { return nil }
func (f *fakeAdmin) FetchUpstreamModels(context.Context, string, string) ([]api.UpstreamModelCandidate, error) {
	return nil, nil
}
func (f *fakeAdmin) ImportUpstreamModels(context.Context, string, string, []api.UpstreamModelCandidate) ([]api.ChannelModel, error) {
	return nil, nil
}
func (f *fakeAdmin) TestChannelModel(context.Context, string, string) (api.ProbeResult, error) {
	return api.ProbeResult{}, nil
}
func (f *fakeAdmin) ExportChannels(_ context.Context, _ string, ids []string) (api.ChannelTransferFile, error) {
	f.exportIDs = ids
	return api.ChannelTransferFile{Format: api.FormatBashart, Version: api.TransferVersion, Channels: []api.ChannelTransferChannel{}}, nil
}
func (f *fakeAdmin) ImportChannels(_ context.Context, _ string, file api.ChannelTransferFile) (api.ChannelTransferResult, error) {
	f.importedFile = file
	if f.importErr != nil {
		return api.ChannelTransferResult{}, f.importErr
	}
	if f.importResult.Errors != nil || f.importResult.CreatedChannels != nil || f.importResult.UpdatedChannels != nil {
		return f.importResult, nil
	}
	return api.ChannelTransferResult{CreatedChannels: []string{}, UpdatedChannels: []string{}, Errors: []string{}}, nil
}
func (f *fakeAdmin) DuplicateChannel(context.Context, string, string) (api.Channel, error) {
	return api.Channel{}, nil
}
func (f *fakeAdmin) BatchDeleteChannelModels(context.Context, string, []string) (int, error) {
	return 0, nil
}
func (f *fakeAdmin) BatchRepriceChannelModels(context.Context, string, api.ChannelModelBatchRepriceRequest) (int, error) {
	return 0, nil
}
func (f *fakeAdmin) BatchUpdateChannelModelProtocol(context.Context, string, api.ChannelModelBatchProtocolRequest) (int, error) {
	return 0, nil
}

func TestServeHTTPRejectsUnauthorizedBeforeAdmin(t *testing.T) {
	admin := &fakeAdmin{}
	h, err := New(Deps{Directory: &fakeDirectory{}, Admin: admin, Authorize: func(context.Context, *http.Request) (string, error) {
		return "", errors.New("not admin")
	}})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/admin/channels", strings.NewReader(`{"name":"x"}`))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || admin.createCalls != 0 {
		t.Fatalf("status=%d calls=%d", rec.Code, admin.createCalls)
	}
}

func TestAdminChannelModelHealth(t *testing.T) {
	rate := 0.75
	dir := &fakeDirectory{modelHealth: []api.ChannelModelHealthSnapshot{{
		ChannelID: "c1", ChannelName: "Primary", ModelKey: "gpt-4o",
		Requests24h: 4, Succeeded24h: 3, Failed24h: 1, SuccessRate24h: &rate,
		Requests7d: 10, Succeeded7d: 8, Failed7d: 2,
		P95LatencyMs24h: 420, RecentResults: []bool{true, false, true, true},
	}}}
	h, _ := New(Deps{Directory: dir, Admin: &fakeAdmin{}, Authorize: func(context.Context, *http.Request) (string, error) {
		return "admin-1", nil
	}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/channel-models/health?channel_id=c1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var items []api.ChannelModelHealthSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ModelKey != "gpt-4o" || items[0].Requests24h != 4 ||
		items[0].SuccessRate24h == nil || *items[0].SuccessRate24h != 0.75 || items[0].P95LatencyMs24h != 420 {
		t.Fatalf("items = %+v", items)
	}
	if !strings.Contains(rec.Body.String(), `"model_key":"gpt-4o"`) || !strings.Contains(rec.Body.String(), `"requests_24h":4`) {
		t.Fatalf("body = %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/channel-models/health", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" {
		t.Fatalf("POST status=%d allow=%q body=%s", rec.Code, rec.Header().Get("Allow"), rec.Body.String())
	}
}

func TestServeHTTPAdminCreateUsesAuthorizedActor(t *testing.T) {
	admin := &fakeAdmin{}
	var gotActor string
	dir := &fakeDirectory{channels: []api.Channel{{ID: "c1", Scope: api.ScopeSystem, Name: "Primary"}}}
	h, err := New(Deps{Directory: dir, Admin: &actorCheckingAdmin{inner: admin, got: &gotActor}, Authorize: func(context.Context, *http.Request) (string, error) {
		return "admin-1", nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/admin/channels", strings.NewReader(`{"name":"Primary","base_url":"https://api.example.com","api_key":"secret"}`))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || gotActor != "admin-1" || admin.createCalls != 1 {
		t.Fatalf("status=%d actor=%q calls=%d body=%s", rec.Code, gotActor, admin.createCalls, rec.Body.String())
	}
}

type actorCheckingAdmin struct {
	inner *fakeAdmin
	got   *string
}

func (a *actorCheckingAdmin) CreateChannel(ctx context.Context, actor string, c api.ChannelWrite) (api.Channel, error) {
	*a.got = actor
	return a.inner.CreateChannel(ctx, actor, c)
}
func (a *actorCheckingAdmin) UpdateChannel(context.Context, string, api.ChannelWrite) (api.Channel, error) {
	return api.Channel{}, nil
}
func (a *actorCheckingAdmin) DeleteChannel(context.Context, string, string) error { return nil }
func (a *actorCheckingAdmin) UpdateChannelEnabled(context.Context, string, string, bool) (api.Channel, error) {
	return api.Channel{}, nil
}
func (a *actorCheckingAdmin) UpdateConcurrencyLimit(context.Context, string, string, int) (api.Channel, error) {
	return api.Channel{}, nil
}
func (a *actorCheckingAdmin) SaveChannelModel(context.Context, string, api.ChannelModelWrite) (api.ChannelModel, error) {
	return api.ChannelModel{}, nil
}
func (a *actorCheckingAdmin) DeleteChannelModel(context.Context, string, string) error { return nil }
func (a *actorCheckingAdmin) SavePriceTier(context.Context, string, api.PriceTier) (api.PriceTier, error) {
	return api.PriceTier{}, nil
}
func (a *actorCheckingAdmin) DeletePriceTier(context.Context, string, string) error { return nil }
func (a *actorCheckingAdmin) ToggleChannelModel(ctx context.Context, actor, id string, enabled bool) (api.ChannelModel, error) {
	return a.inner.ToggleChannelModel(ctx, actor, id, enabled)
}
func (a *actorCheckingAdmin) ReorderChannels(context.Context, string, []string) error { return nil }
func (a *actorCheckingAdmin) ReorderChannelModels(context.Context, string, string, []string) error { return nil }
func (a *actorCheckingAdmin) FetchUpstreamModels(context.Context, string, string) ([]api.UpstreamModelCandidate, error) {
	return nil, nil
}
func (a *actorCheckingAdmin) ImportUpstreamModels(context.Context, string, string, []api.UpstreamModelCandidate) ([]api.ChannelModel, error) {
	return nil, nil
}
func (a *actorCheckingAdmin) TestChannelModel(context.Context, string, string) (api.ProbeResult, error) {
	return api.ProbeResult{}, nil
}
func (a *actorCheckingAdmin) ExportChannels(ctx context.Context, actor string, ids []string) (api.ChannelTransferFile, error) {
	return a.inner.ExportChannels(ctx, actor, ids)
}
func (a *actorCheckingAdmin) ImportChannels(ctx context.Context, actor string, file api.ChannelTransferFile) (api.ChannelTransferResult, error) {
	return a.inner.ImportChannels(ctx, actor, file)
}
func (a *actorCheckingAdmin) DuplicateChannel(ctx context.Context, actor, id string) (api.Channel, error) {
	return a.inner.DuplicateChannel(ctx, actor, id)
}
func (a *actorCheckingAdmin) BatchDeleteChannelModels(ctx context.Context, actor string, ids []string) (int, error) {
	return a.inner.BatchDeleteChannelModels(ctx, actor, ids)
}
func (a *actorCheckingAdmin) BatchRepriceChannelModels(ctx context.Context, actor string, req api.ChannelModelBatchRepriceRequest) (int, error) {
	return a.inner.BatchRepriceChannelModels(ctx, actor, req)
}
func (a *actorCheckingAdmin) BatchUpdateChannelModelProtocol(ctx context.Context, actor string, req api.ChannelModelBatchProtocolRequest) (int, error) {
	return a.inner.BatchUpdateChannelModelProtocol(ctx, actor, req)
}

func TestServeHTTPReadDoesNotExposeSecrets(t *testing.T) {
	dir := &fakeDirectory{channels: []api.Channel{{ID: "c1", Scope: api.ScopeSystem, Name: "Primary", BaseURL: "https://api.example.com"}}}
	h, _ := New(Deps{Directory: dir, Admin: &fakeAdmin{}, Authorize: func(context.Context, *http.Request) (string, error) {
		return "admin-1", nil
	}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/channels", nil))
	var decoded []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	body := rec.Body.String()
	for _, key := range []string{"api_key", "secret_key", "headers"} {
		if strings.Contains(body, key) {
			t.Fatalf("display JSON contains %q: %s", key, body)
		}
	}
}

func TestServeHTTPDeleteRejectsExtraPathSegments(t *testing.T) {
	h, err := New(Deps{Directory: &fakeDirectory{}, Admin: &fakeAdmin{}, Authorize: func(context.Context, *http.Request) (string, error) {
		return "admin-1", nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/admin/channel-models/m1/extra", "/admin/price-tiers/t1/extra"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s status=%d body=%s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestServeHTTPToggleChannelModelUsesActorAndEnabledBody(t *testing.T) {
	admin := &fakeAdmin{}
	h, err := New(Deps{Directory: &fakeDirectory{}, Admin: &actorCheckingAdmin{inner: admin, got: new(string)}, Authorize: func(context.Context, *http.Request) (string, error) {
		return "admin-1", nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/channel-models/m1/toggle", strings.NewReader(`{"enabled":false}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if admin.toggleActor != "admin-1" || admin.toggleID != "m1" || admin.toggleEnabled != false {
		t.Fatalf("actor=%q id=%q enabled=%v", admin.toggleActor, admin.toggleID, admin.toggleEnabled)
	}
}

func TestServeHTTPExportChannels(t *testing.T) {
	admin := &fakeAdmin{}
	h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: admin, Authorize: func(context.Context, *http.Request) (string, error) {
		return "admin-1", nil
	}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/channels/export?ids=c1,c2", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(admin.exportIDs) != 2 || admin.exportIDs[0] != "c1" || admin.exportIDs[1] != "c2" {
		t.Fatalf("export ids=%v", admin.exportIDs)
	}
	var file api.ChannelTransferFile
	if err := json.Unmarshal(rec.Body.Bytes(), &file); err != nil {
		t.Fatal(err)
	}
	if file.Format != api.FormatBashart {
		t.Fatalf("format=%q", file.Format)
	}
}

func TestServeHTTPImportChannels(t *testing.T) {
	admin := &fakeAdmin{}
	h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: admin, Authorize: func(context.Context, *http.Request) (string, error) {
		return "admin-1", nil
	}})
	body := `{"format":"yingce.system-channels","version":1,"channels":[{"name":"legacy","base_url":"https://api.example.com","models":[]}]}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/channels/import", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if admin.importedFile.Format != api.FormatLegacyYingce || len(admin.importedFile.Channels) != 1 {
		t.Fatalf("imported file=%+v", admin.importedFile)
	}
}

func TestServeHTTPImportWrongMethod(t *testing.T) {
	h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: &fakeAdmin{}, Authorize: func(context.Context, *http.Request) (string, error) {
		return "admin-1", nil
	}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/channels/import", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status=%d", rec.Code)
	}
}

func TestServeHTTPImportAcceptsSnakeCaseStructuredFields(t *testing.T) {
	admin := &fakeAdmin{}
	h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: admin, Authorize: func(context.Context, *http.Request) (string, error) {
		return "admin-1", nil
	}})
	body := `{"format":"infinite-canvas.system-channels","version":1,"exported_at":"2026-11-05T02:55:28Z","channels":[{"name":"official","base_url":"https://api.example.com","models":[{"model_key":"m1","capability":"text","protocol":"chat-completion","tags":[{"text":"hot","color":"red"}],"capability_config":{"version":1},"price_tiers":[{"selector":{},"token_price_rules":{},"unit_price_microcredits":10}]}]}]}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/channels/import", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	model := admin.importedFile.Channels[0].Models[0]
	if len(model.Tags) != 1 || model.Tags[0].Text != "hot" || string(model.CapabilityConfig) != `{"version":1}` {
		t.Fatalf("structured fields were not decoded: %+v", model)
	}
	if len(model.Tiers) != 1 || model.Tiers[0].Selector.Resolution != "" || string(model.Tiers[0].TokenPriceRules) != `{}` {
		t.Fatalf("structured tier fields were not decoded: %+v", model.Tiers)
	}
}

func TestServeHTTPImportAcceptsLegacyCamelCaseEnvelope(t *testing.T) {
	admin := &fakeAdmin{}
	h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: admin, Authorize: func(context.Context, *http.Request) (string, error) {
		return "admin-1", nil
	}})
	body := `{"format":"infinite-canvas.system-channels","version":1,"exportedAt":"2026-11-05T02:55:28Z","channels":[{"name":"official","baseUrl":"https://api.example.com","models":[{"modelKey":"m1","capability":"image","protocol":"openai-image","capabilityConfig":{"version":1,"image":{"size":{"allowCustom":false}}},"priceTiers":[{"costPricing":{"configured":true,"unitPriceMicrocredits":4000},"selector":{},"unitPriceMicrocredits":5200,"priceConfigured":true,"enabled":true}]}]}]}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/channels/import", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	model := admin.importedFile.Channels[0].Models[0]
	if !admin.importedFile.ExportedAt.Equal(time.Date(2026, 11, 5, 2, 55, 28, 0, time.UTC)) || model.ModelKey != "m1" {
		t.Fatalf("legacy envelope = %+v", admin.importedFile)
	}
	if len(model.Tiers) != 1 || !model.Tiers[0].CostConfigured || model.Tiers[0].CostUnitPriceMicrocredits != 4000 || model.Tiers[0].UnitPriceMicrocredits != 5200 {
		t.Fatalf("tier = %+v", model.Tiers)
	}
}

func TestServeHTTPImportReportsConcreteDecodeReasons(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		status int
		reason string
	}{
		{"invalid json", `{"version":1`, http.StatusBadRequest, "expected a JSON object with channels"},
		{"top level array", `[]`, http.StatusBadRequest, "expected a JSON object with channels"},
		{"channels not array", `{"version":1,"channels":{}}`, http.StatusBadRequest, "channels must be an array"},
		{"not a channel export", `{"hello":"world"}`, http.StatusBadRequest, "missing channels array (not a channel export file)"},
		{"unsupported version", `{"version":2,"channels":[{"name":"c","base_url":"https://api.example.com"}]}`, http.StatusBadRequest, "unsupported version 2"},
		{"invalid field kind", `{"version":1,"channels":[{"name":"c","base_url":"https://api.example.com","models":[{"model_key":"m","capability":"text","protocol":"p","tags":123}]}]}`, http.StatusBadRequest, "invalid channel export file"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			admin := &fakeAdmin{}
			h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: admin, Authorize: func(context.Context, *http.Request) (string, error) {
				return "admin-1", nil
			}})
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/channels/import", strings.NewReader(tc.body)))
			if rec.Code != tc.status {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			var body struct {
				Message string `json:"message"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(body.Message, tc.reason) {
				t.Fatalf("reason %q missing from message=%q", tc.reason, body.Message)
			}
		})
	}
}

func TestServeHTTPImportTooLargeReportsReason(t *testing.T) {
	admin := &fakeAdmin{}
	h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: admin, Authorize: func(context.Context, *http.Request) (string, error) {
		return "admin-1", nil
	}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/channels/import", strings.NewReader(strings.Repeat("x", maxTransfer+1))))
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "import file is too large") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestServeHTTPImportPreservesPartialErrors(t *testing.T) {
	admin := &fakeAdmin{importResult: api.ChannelTransferResult{
		CreatedChannels: []string{"good"}, UpdatedChannels: []string{}, SavedModels: 1, SavedTiers: 0,
		Errors: []string{"channel bad: unsafe baseUrl", "channel good model m1 tier 0: prices must be non-negative"},
	}}
	h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: admin, Authorize: func(context.Context, *http.Request) (string, error) {
		return "admin-1", nil
	}})
	body := `{"format":"bashart.system-channels","version":1,"channels":[{"name":"good","base_url":"https://api.example.com","models":[{"model_key":"m1","capability":"text","protocol":"p"}]}]}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/channels/import", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var result api.ChannelTransferResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Errors) != 2 || result.Errors[0] != admin.importResult.Errors[0] || result.Errors[1] != admin.importResult.Errors[1] {
		t.Fatalf("partial errors lost: %+v", result.Errors)
	}
}

// TestServeHTTPPriceTierRejectsUnknownAndLegacyFields pins the strict JSON
// decoder at the HTTP boundary: snake_case structured selector fields decode
// into the typed DTO, while camelCase unknown keys and the legacy *_json wire
// names are rejected with 400 before the admin is invoked.
func TestServeHTTPPriceTierRejectsUnknownAndLegacyFields(t *testing.T) {
	admin := &fakeAdmin{}
	h, err := New(Deps{Directory: &fakeDirectory{}, Admin: admin, Authorize: func(context.Context, *http.Request) (string, error) {
		return "admin-1", nil
	}})
	if err != nil {
		t.Fatal(err)
	}

	// Happy path: the new snake_case structured selector decodes and reaches
	// the admin.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/price-tiers", strings.NewReader(
		`{"channel_model_id":"m1","selector":{"video_seconds":8,"resolution":"1080p"},"unit_price_microcredits":10}`)))
	if rec.Code != http.StatusOK || admin.saveTierCalls != 1 {
		t.Fatalf("happy status=%d calls=%d body=%s", rec.Code, admin.saveTierCalls, rec.Body.String())
	}
	if admin.lastTier.ChannelModelID != "m1" || admin.lastTier.Selector.VideoSeconds != 8 || admin.lastTier.Selector.Resolution != "1080p" {
		t.Fatalf("decoded tier=%+v", admin.lastTier)
	}

	cases := []struct {
		name string
		body string
	}{
		{"camelCase selector key", `{"channel_model_id":"m1","selector":{"videoSeconds":8},"unit_price_microcredits":10}`},
		{"legacy selector_json field", `{"channel_model_id":"m1","selector_json":"{}","unit_price_microcredits":10}`},
		{"legacy token_price_rules_json field", `{"channel_model_id":"m1","selector":{},"token_price_rules_json":"{}","unit_price_microcredits":10}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := admin.saveTierCalls
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/price-tiers", strings.NewReader(tc.body)))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if admin.saveTierCalls != before {
				t.Fatalf("admin called on rejected body: calls=%d", admin.saveTierCalls)
			}
		})
	}

	// Channel model write: legacy tags_json / capability_config_json unknown
	// fields are rejected at the same strict decoder boundary.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/channel-models", strings.NewReader(
		`{"channel_id":"c1","model_key":"m1","tags_json":"[]","capability_config_json":"{}"}`)))
	if rec.Code != http.StatusBadRequest || admin.saveModelCalls != 0 {
		t.Fatalf("legacy model fields status=%d calls=%d body=%s", rec.Code, admin.saveModelCalls, rec.Body.String())
	}
}
