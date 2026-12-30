package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/logicalmodel/api"
)

type fakeDirectory struct {
	models    []api.LogicalModel
	revisions map[string]api.Revision

	model     api.LogicalModel
	modelErr  error
	routes    []api.Route
	skus      []api.PriceSKU
	revErr    error
	routesErr error

	detail    api.AdminModelDetail
	detailErr error

	frontendOverride []api.FrontendModelSummary
	modelsCalls      int
	frontendCalls    int
}

func (f *fakeDirectory) Model(context.Context, string) (api.LogicalModel, error) {
	if f.modelErr != nil {
		return api.LogicalModel{}, f.modelErr
	}
	if f.model.ID != "" {
		return f.model, nil
	}
	return api.LogicalModel{}, api.ErrNotFound
}
func (f *fakeDirectory) AdminModelDetail(_ context.Context, _ string) (api.AdminModelDetail, error) {
	if f.detailErr != nil {
		return api.AdminModelDetail{}, f.detailErr
	}
	return f.detail, nil
}
func (f *fakeDirectory) ModelByCode(_ context.Context, code string) (api.LogicalModel, error) {
	for _, model := range f.models {
		if model.Code == code {
			return model, nil
		}
	}
	return api.LogicalModel{}, api.ErrNotFound
}
func (f *fakeDirectory) Models(context.Context, bool) ([]api.LogicalModel, error) {
	f.modelsCalls++
	return f.models, nil
}
func (f *fakeDirectory) ModelNamesByIDs(_ context.Context, ids []string) ([]api.ModelNameProjection, error) {
	byID := map[string]api.LogicalModel{}
	for _, model := range f.models {
		byID[model.ID] = model
	}
	out := make([]api.ModelNameProjection, 0, len(ids))
	for _, id := range ids {
		if model, ok := byID[id]; ok {
			out = append(out, api.ModelNameProjection{ID: model.ID, Code: model.Code, Name: model.Name})
		}
	}
	return out, nil
}
func (f *fakeDirectory) FrontendModels(context.Context) ([]api.FrontendModelSummary, error) {
	f.frontendCalls++
	if f.frontendOverride != nil {
		return f.frontendOverride, nil
	}
	out := make([]api.FrontendModelSummary, 0, len(f.models))
	for _, model := range f.models {
		if !model.Enabled || model.ActiveRevisionID == "" {
			continue
		}
		if _, ok := f.revisions[model.ActiveRevisionID]; !ok {
			continue
		}
		out = append(out, api.FrontendModelSummary{
			ID: model.ID, Code: model.Code, Name: model.Name,
			Capability: model.Capability, SortOrder: model.SortOrder,
		})
	}
	return out, nil
}
func (f *fakeDirectory) AdminModels(context.Context) ([]api.AdminModelView, error) {
	out := make([]api.AdminModelView, 0, len(f.models))
	for _, m := range f.models {
		view := api.AdminModelView{
			ID: m.ID, Code: m.Code, Name: m.Name, Icon: m.Icon, Description: m.Description,
			Capability: m.Capability, Enabled: m.Enabled, SortOrder: m.SortOrder,
			UnitPriceMicrocredits: m.UnitPriceMicrocredits, ActiveRevisionID: m.ActiveRevisionID,
		}
		if rev, ok := f.revisions[m.ActiveRevisionID]; ok {
			view.CapabilitySpec = rev.CapabilitySpec
		}
		out = append(out, view)
	}
	return out, nil
}
func (f *fakeDirectory) Revision(_ context.Context, id string) (api.Revision, error) {
	if f.revErr != nil {
		return api.Revision{}, f.revErr
	}
	if revision, ok := f.revisions[id]; ok {
		return revision, nil
	}
	return api.Revision{ID: "r1", CapabilitySpec: json.RawMessage("{}")}, nil
}
func (f *fakeDirectory) Routes(context.Context, string) ([]api.Route, error) {
	if f.routesErr != nil {
		return nil, f.routesErr
	}
	return f.routes, nil
}
func (f *fakeDirectory) PriceSKUs(context.Context, string) ([]api.PriceSKU, error) {
	return f.skus, nil
}

type fakeAdmin struct {
	calls             int
	publishCalls      int
	publishedID       string
	publishedSpec     json.RawMessage
	publishedDefaults json.RawMessage
	saveRouteErr      error
}

func (f *fakeAdmin) CreateModel(context.Context, string, api.LogicalModel) (api.LogicalModel, error) {
	f.calls++
	return api.LogicalModel{ID: "m1"}, nil
}
func (f *fakeAdmin) UpdateModel(context.Context, string, api.LogicalModel) (api.LogicalModel, error) {
	return api.LogicalModel{}, nil
}
func (f *fakeAdmin) ArchiveModel(context.Context, string, string) error { return nil }
func (f *fakeAdmin) PublishRevision(_ context.Context, _ string, modelID string, spec, defaults json.RawMessage) (api.Revision, error) {
	f.publishCalls++
	f.publishedID, f.publishedSpec, f.publishedDefaults = modelID, spec, defaults
	return api.Revision{ID: "r2", LogicalModelID: modelID, Version: 2, CapabilitySpec: spec, DefaultOptions: defaults}, nil
}
func (f *fakeAdmin) SaveRoute(context.Context, string, api.Route) (api.Route, error) {
	return api.Route{}, f.saveRouteErr
}
func (f *fakeAdmin) DeleteRoute(context.Context, string, string) error { return nil }
func (f *fakeAdmin) SavePriceSKU(context.Context, string, api.PriceSKU) (api.PriceSKU, error) {
	return api.PriceSKU{}, nil
}
func (f *fakeAdmin) DeletePriceSKU(context.Context, string, string) error { return nil }

type fakeGroups struct {
	deleteErr  error
	channelIDs []string
	channelErr error
	lastID     string
}

func (f *fakeGroups) Create(context.Context, string, api.UserGroup) (api.UserGroup, error) {
	return api.UserGroup{}, nil
}
func (f *fakeGroups) Update(context.Context, string, api.UserGroup) (api.UserGroup, error) {
	return api.UserGroup{}, nil
}
func (f *fakeGroups) Delete(context.Context, string, string) error { return f.deleteErr }
func (f *fakeGroups) Group(context.Context, string) (api.UserGroup, error) {
	return api.UserGroup{}, nil
}
func (f *fakeGroups) List(context.Context) ([]api.UserGroup, error) { return nil, nil }
func (f *fakeGroups) Policy(context.Context, string) (api.GroupPolicy, error) {
	return api.GroupPolicy{}, nil
}
func (f *fakeGroups) EffectiveMultiplier(context.Context, string, string) (int64, error) {
	return 10000, nil
}
func (f *fakeGroups) ConvertPrice(context.Context, string, int64, string, string) (int64, error) {
	return 0, nil
}
func (f *fakeGroups) UpdateChannels(context.Context, string, string, []string) (api.UserGroup, error) {
	return api.UserGroup{}, nil
}
func (f *fakeGroups) GroupChannels(_ context.Context, groupID string) ([]string, error) {
	f.lastID = groupID
	if f.channelErr != nil {
		return nil, f.channelErr
	}
	return f.channelIDs, nil
}

type fakeFrontendGate struct {
	enabled bool
	err     error
}

func (f fakeFrontendGate) FrontendModelsEnabled(context.Context) (bool, error) {
	return f.enabled, f.err
}

func TestPublicModelsReadNeedsNoAdmin(t *testing.T) {
	dir := &fakeDirectory{models: []api.LogicalModel{{ID: "m1", Code: "video-x", Name: "Video X", Enabled: true, ActiveRevisionID: "r1"}},
		revisions: map[string]api.Revision{"r1": {ID: "r1", LogicalModelID: "m1", Version: 1, CapabilitySpec: json.RawMessage(`{"capability":"video"}`)}}}
	h, err := New(Deps{Directory: dir, Admin: &fakeAdmin{}, Groups: &fakeGroups{}, FrontendGate: fakeFrontendGate{enabled: true},
		Authorize: func(context.Context, *http.Request) (string, error) {
			return "", http.ErrNoCookie
		}})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/models", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "video-x") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	// The open list reads the qualified FrontendModels set, not the full Models catalog.
	if dir.frontendCalls != 1 || dir.modelsCalls != 0 {
		t.Fatalf("calls = frontend=%d models=%d, want 1/0", dir.frontendCalls, dir.modelsCalls)
	}
}

func TestPublicModelsGateClosedReturnsEmptyArrayAndDetailNotFound(t *testing.T) {
	dir := &fakeDirectory{models: []api.LogicalModel{{ID: "m1", Code: "video-x", Name: "Video X", Enabled: true, ActiveRevisionID: "r1"}},
		revisions: map[string]api.Revision{"r1": {ID: "r1", LogicalModelID: "m1", Version: 1}}}
	h, err := New(Deps{Directory: dir, Admin: &fakeAdmin{}, Groups: &fakeGroups{}, FrontendGate: fakeFrontendGate{enabled: false},
		Authorize: func(context.Context, *http.Request) (string, error) { return "", http.ErrNoCookie }})
	if err != nil {
		t.Fatal(err)
	}

	list := httptest.NewRecorder()
	h.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/api/models", nil))
	if list.Code != http.StatusOK || strings.TrimSpace(list.Body.String()) != "[]" {
		t.Fatalf("closed list status=%d body=%s, want 200 []", list.Code, list.Body.String())
	}
	if dir.frontendCalls != 0 {
		t.Fatalf("closed list consulted qualified set %d times", dir.frontendCalls)
	}

	detail := httptest.NewRecorder()
	h.ServeHTTP(detail, httptest.NewRequest(http.MethodGet, "/api/models/video-x", nil))
	if detail.Code != http.StatusNotFound {
		t.Fatalf("closed detail status=%d body=%s, want 404", detail.Code, detail.Body.String())
	}
}

func TestPublicModelsGateNilFailsClosed(t *testing.T) {
	dir := &fakeDirectory{models: []api.LogicalModel{{ID: "m1", Code: "video-x", Name: "Video X", Enabled: true, ActiveRevisionID: "r1"}},
		revisions: map[string]api.Revision{"r1": {ID: "r1", LogicalModelID: "m1", Version: 1}}}
	h, err := New(Deps{Directory: dir, Admin: &fakeAdmin{}, Groups: &fakeGroups{},
		Authorize: func(context.Context, *http.Request) (string, error) { return "", http.ErrNoCookie }})
	if err != nil {
		t.Fatal(err)
	}

	list := httptest.NewRecorder()
	h.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/api/models", nil))
	if list.Code != http.StatusOK || strings.TrimSpace(list.Body.String()) != "[]" {
		t.Fatalf("nil-gate list status=%d body=%s, want 200 []", list.Code, list.Body.String())
	}

	detail := httptest.NewRecorder()
	h.ServeHTTP(detail, httptest.NewRequest(http.MethodGet, "/api/models/video-x", nil))
	if detail.Code != http.StatusNotFound {
		t.Fatalf("nil-gate detail status=%d body=%s, want 404", detail.Code, detail.Body.String())
	}
}

func TestPublicModelsGateErrorPropagated(t *testing.T) {
	gateErr := errors.New("feature switch read failed")
	dir := &fakeDirectory{models: []api.LogicalModel{{ID: "m1", Code: "video-x", Name: "Video X", Enabled: true}}}
	h, err := New(Deps{Directory: dir, Admin: &fakeAdmin{}, Groups: &fakeGroups{}, FrontendGate: fakeFrontendGate{err: gateErr},
		Authorize: func(context.Context, *http.Request) (string, error) { return "", http.ErrNoCookie }})
	if err != nil {
		t.Fatal(err)
	}

	list := httptest.NewRecorder()
	h.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/api/models", nil))
	if list.Code != http.StatusInternalServerError {
		t.Fatalf("gate-error list status=%d body=%s, want 500", list.Code, list.Body.String())
	}

	detail := httptest.NewRecorder()
	h.ServeHTTP(detail, httptest.NewRequest(http.MethodGet, "/api/models/video-x", nil))
	if detail.Code != http.StatusInternalServerError {
		t.Fatalf("gate-error detail status=%d body=%s, want 500", detail.Code, detail.Body.String())
	}
	if dir.frontendCalls != 0 {
		t.Fatalf("gate error consulted qualified set %d times", dir.frontendCalls)
	}
}

func TestPublicModelsGateOpenReturnsQualifiedSetOnly(t *testing.T) {
	qualified := api.LogicalModel{ID: "m1", Code: "video-x", Name: "Video X", Enabled: true, ActiveRevisionID: "r1"}
	excluded := api.LogicalModel{ID: "m2", Code: "off-x", Name: "Off X", Enabled: false}
	dir := &fakeDirectory{
		models: []api.LogicalModel{qualified, excluded},
		revisions: map[string]api.Revision{
			"r1": {ID: "r1", LogicalModelID: "m1", Version: 1, CapabilitySpec: json.RawMessage(`{"capability":"video"}`)},
		},
	}
	h, err := New(Deps{Directory: dir, Admin: &fakeAdmin{}, Groups: &fakeGroups{}, FrontendGate: fakeFrontendGate{enabled: true},
		Authorize: func(context.Context, *http.Request) (string, error) { return "", http.ErrNoCookie }})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/models", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "video-x") || strings.Contains(rec.Body.String(), "off-x") {
		t.Fatalf("qualified set leaked excluded model: %s", rec.Body.String())
	}
	if dir.frontendCalls != 1 || dir.modelsCalls != 0 {
		t.Fatalf("calls = frontend=%d models=%d, want 1/0", dir.frontendCalls, dir.modelsCalls)
	}
}

func TestPublicModelDetailOpenRequiresQualifiedCode(t *testing.T) {
	dir := &fakeDirectory{
		models: []api.LogicalModel{{ID: "m1", Code: "video-x", Name: "Video X", Enabled: true, ActiveRevisionID: "r1"}},
		revisions: map[string]api.Revision{
			"r1": {ID: "r1", LogicalModelID: "m1", Version: 1, CapabilitySpec: json.RawMessage(`{"capability":"video"}`)},
		},
	}
	h, err := New(Deps{Directory: dir, Admin: &fakeAdmin{}, Groups: &fakeGroups{}, FrontendGate: fakeFrontendGate{enabled: true},
		Authorize: func(context.Context, *http.Request) (string, error) { return "", http.ErrNoCookie }})
	if err != nil {
		t.Fatal(err)
	}

	missing := httptest.NewRecorder()
	h.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/api/models/ghost", nil))
	if missing.Code != http.StatusNotFound {
		t.Fatalf("unqualified detail status=%d body=%s, want 404", missing.Code, missing.Body.String())
	}

	qualified := httptest.NewRecorder()
	h.ServeHTTP(qualified, httptest.NewRequest(http.MethodGet, "/api/models/video-x", nil))
	if qualified.Code != http.StatusOK || !strings.Contains(qualified.Body.String(), `"code":"video-x"`) {
		t.Fatalf("qualified detail status=%d body=%s", qualified.Code, qualified.Body.String())
	}
}

func TestAdminWriteRequiresAuthorizationBeforeMutation(t *testing.T) {
	admin := &fakeAdmin{}
	h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: admin, Groups: &fakeGroups{},
		Authorize: func(context.Context, *http.Request) (string, error) {
			return "", http.ErrNoCookie
		}})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/admin/logical-models", strings.NewReader(`{"code":"x"}`))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || admin.calls != 0 {
		t.Fatalf("status=%d calls=%d", rec.Code, admin.calls)
	}
}

func TestPublicModelDetailReadsActiveRevision(t *testing.T) {
	model := api.LogicalModel{ID: "m1", Code: "video-x", Name: "Video X", Enabled: true, ActiveRevisionID: "r1"}
	dir := &fakeDirectory{models: []api.LogicalModel{model}, revisions: map[string]api.Revision{
		"r1": {ID: "r1", LogicalModelID: "m1", Version: 1, CapabilitySpec: json.RawMessage(`{"capability":"video"}`)},
	}}
	h, err := New(Deps{Directory: dir, Admin: &fakeAdmin{}, Groups: &fakeGroups{}, FrontendGate: fakeFrontendGate{enabled: true},
		Authorize: func(context.Context, *http.Request) (string, error) {
			return "", http.ErrNoCookie
		}})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/models/video-x", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"code":"video-x"`) || !strings.Contains(body, `"capability_spec":{"capability":"video"}`) {
		t.Fatalf("status=%d body=%s", rec.Code, body)
	}
}

func TestPublicModelDetailRevisionReadFailurePropagated(t *testing.T) {
	dir := &fakeDirectory{
		models:           []api.LogicalModel{{ID: "m1", Code: "video-x", Name: "Video X", ActiveRevisionID: "r1"}},
		revisions:        map[string]api.Revision{},
		revErr:           api.ErrNotFound,
		frontendOverride: []api.FrontendModelSummary{{ID: "m1", Code: "video-x", Name: "Video X", Capability: "video"}},
	}
	h, _ := New(Deps{Directory: dir, Admin: &fakeAdmin{}, Groups: &fakeGroups{}, FrontendGate: fakeFrontendGate{enabled: true},
		Authorize: func(context.Context, *http.Request) (string, error) {
			return "", http.ErrNoCookie
		}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/models/video-x", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("revision read failure status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestPublicModelDetailRoutesReadFailurePropagated(t *testing.T) {
	dir := &fakeDirectory{
		models: []api.LogicalModel{{ID: "m1", Code: "video-x", Name: "Video X", ActiveRevisionID: "r1"}},
		revisions: map[string]api.Revision{
			"r1": {ID: "r1", LogicalModelID: "m1", Version: 1, CapabilitySpec: json.RawMessage(`{"capability":"video"}`)},
		},
		routesErr:        api.ErrNotFound,
		frontendOverride: []api.FrontendModelSummary{{ID: "m1", Code: "video-x", Name: "Video X", Capability: "video"}},
	}
	h, _ := New(Deps{Directory: dir, Admin: &fakeAdmin{}, Groups: &fakeGroups{}, FrontendGate: fakeFrontendGate{enabled: true},
		Authorize: func(context.Context, *http.Request) (string, error) {
			return "", http.ErrNoCookie
		}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/models/video-x", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("routes read failure status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAdminPublishRevisionDoesNotRescueEmptyFields(t *testing.T) {
	admin := &fakeAdmin{}
	h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: admin, Groups: &fakeGroups{},
		Authorize: func(context.Context, *http.Request) (string, error) { return "admin-1", nil }})
	rec := httptest.NewRecorder()
	// Neither capability_spec nor default_options is sent: the surface passes the
	// raw empty values through instead of rescuing them to "{}".
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/logical-models/m1/revisions", strings.NewReader(`{}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(admin.publishedSpec) != 0 || len(admin.publishedDefaults) != 0 {
		t.Fatalf("surface rescued empty fields: spec=%q defaults=%q", admin.publishedSpec, admin.publishedDefaults)
	}
}

func TestAdminListProjectsSpecAndModelFields(t *testing.T) {
	model := api.LogicalModel{ID: "m1", Code: "video-x", Name: "Video X", Icon: "🎬", Description: "Short drama clip",
		Capability: "video", Enabled: true, SortOrder: 3, UnitPriceMicrocredits: 42_000, ActiveRevisionID: "r1"}
	dir := &fakeDirectory{models: []api.LogicalModel{model}, revisions: map[string]api.Revision{
		"r1": {ID: "r1", LogicalModelID: "m1", Version: 1, CapabilitySpec: json.RawMessage(`{"capability":"video"}`)},
	}}
	h, err := New(Deps{Directory: dir, Admin: &fakeAdmin{}, Groups: &fakeGroups{}, Authorize: func(context.Context, *http.Request) (string, error) {
		return "admin-1", nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/logical-models", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, body)
	}
	for _, want := range []string{
		`"icon":"🎬"`, `"description":"Short drama clip"`, `"sort_order":3`,
		`"unit_price_microcredits":42000`, `"capability_spec":{"capability":"video"}`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s in %s", want, body)
		}
	}
}

func TestAdminPublishRevisionAcceptsJSONBody(t *testing.T) {
	admin := &fakeAdmin{}
	h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: admin, Groups: &fakeGroups{},
		Authorize: func(context.Context, *http.Request) (string, error) { return "admin-1", nil }})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/admin/logical-models/m1/revisions",
		strings.NewReader(`{"capability_spec":{"capability":"video","operations":["text_to_video"]},"default_options":{"videoSeconds":5}}`))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || admin.publishCalls != 1 || admin.publishedID != "m1" ||
		!strings.Contains(string(admin.publishedSpec), `"operations":["text_to_video"]`) ||
		!strings.Contains(string(admin.publishedDefaults), `"videoSeconds":5`) {
		t.Fatalf("status=%d admin=%+v body=%s", rec.Code, admin, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"id":"r2"`) || !strings.Contains(rec.Body.String(), `"version":2`) {
		t.Fatalf("publish response = %s", rec.Body.String())
	}
}

func TestAdminSaveRouteCapabilityMismatchReturnsBadRequest(t *testing.T) {
	admin := &fakeAdmin{saveRouteErr: api.ErrCapabilityMismatch}
	h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: admin, Groups: &fakeGroups{},
		Authorize: func(context.Context, *http.Request) (string, error) { return "admin-1", nil }})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/admin/logical-routes",
		strings.NewReader(`{"logical_model_revision_id":"r1","channel_model_id":"cm-1","weight":1}`))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s, want 400 for ErrCapabilityMismatch", rec.Code, rec.Body.String())
	}
}

// TestAdminCreateGroupRejectsCamelCaseOverrideKeys pins U11 fail-closed: a
// model_overrides entry carrying the legacy camelCase keys must be rejected at
// the strict decoder (400) instead of being silently dropped onto a zero
// default override.
func TestAdminCreateGroupRejectsCamelCaseOverrideKeys(t *testing.T) {
	groups := &fakeGroups{}
	h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: &fakeAdmin{}, Groups: groups,
		Authorize: func(context.Context, *http.Request) (string, error) { return "admin-1", nil }})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/admin/user-groups",
		strings.NewReader(`{"code":"vip","name":"VIP","ratio_basis_points":10000,"points_per_usd":1,"points_per_cny":1,"model_overrides":[{"modelKey":"video-x","ratioBasisPoints":20000}]}`))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("camelCase override keys status=%d body=%s, want 400", rec.Code, rec.Body.String())
	}
}

func TestAdminDeleteDefaultGroupReturnsConflict(t *testing.T) {
	groups := &fakeGroups{deleteErr: api.ErrDefaultGroupProtected}
	h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: &fakeAdmin{}, Groups: groups,
		Authorize: func(context.Context, *http.Request) (string, error) { return "admin-1", nil }})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/admin/user-groups/g-default", nil))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "default user group cannot be deleted") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAdminDeleteRejectsExtraPathSegments(t *testing.T) {
	h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: &fakeAdmin{}, Groups: &fakeGroups{},
		Authorize: func(context.Context, *http.Request) (string, error) { return "admin-1", nil }})
	for _, path := range []string{"/admin/logical-routes/r1/extra", "/admin/logical-price-skus/s1/extra"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s status=%d body=%s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestAdminListGroupChannelsReadsExplicitGrants(t *testing.T) {
	groups := &fakeGroups{channelIDs: []string{"ch-1", "ch-2"}}
	h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: &fakeAdmin{}, Groups: groups,
		Authorize: func(context.Context, *http.Request) (string, error) { return "admin-1", nil }})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/user-groups/g1/channels", nil))
	if rec.Code != http.StatusOK || groups.lastID != "g1" ||
		!strings.Contains(rec.Body.String(), `"channel_ids":["ch-1","ch-2"]`) {
		t.Fatalf("status=%d id=%q body=%s", rec.Code, groups.lastID, rec.Body.String())
	}
}

func TestAdminListGroupChannelsEmptyIsAnArrayAndMissingGroupIsNotFound(t *testing.T) {
	empty := &fakeGroups{}
	h, _ := New(Deps{Directory: &fakeDirectory{}, Admin: &fakeAdmin{}, Groups: empty,
		Authorize: func(context.Context, *http.Request) (string, error) { return "admin-1", nil }})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/user-groups/g1/channels", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"channel_ids":[]`) {
		t.Fatalf("empty grants status=%d body=%s", rec.Code, rec.Body.String())
	}

	missing := &fakeGroups{channelErr: api.ErrGroupNotFound}
	h, _ = New(Deps{Directory: &fakeDirectory{}, Admin: &fakeAdmin{}, Groups: missing,
		Authorize: func(context.Context, *http.Request) (string, error) { return "admin-1", nil }})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/user-groups/ghost/channels", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing group status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAdminModelDetail(t *testing.T) {
	model := api.LogicalModel{ID: "m1", Code: "video-x", Name: "Video X", Enabled: true, ActiveRevisionID: "r1"}
	revision := api.Revision{ID: "r1", LogicalModelID: "m1", Version: 1, CapabilitySpec: json.RawMessage(`{"capability":"video"}`)}
	detail := api.AdminModelDetail{
		Model:          model,
		Revision:       &revision,
		PriceSKUs:      []api.PriceSKU{{ID: "sku-1", LogicalModelRevisionID: "r1", Code: "basic", Enabled: true}},
		RouteAvailable: true,
		Routes: []api.AdminRouteView{{
			RouteID: "route-1", ChannelModelID: "ch-1", ChannelID: "ch-1", Enabled: true,
			Priority: 10, Weight: 100, ChannelEnabled: true, ChannelModelEnabled: true,
		}},
	}
	dir := &fakeDirectory{model: model, revisions: map[string]api.Revision{"r1": revision}, detail: detail}
	h, err := New(Deps{Directory: dir, Admin: &fakeAdmin{}, Groups: &fakeGroups{},
		Authorize: func(context.Context, *http.Request) (string, error) { return "admin-1", nil }})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/logical-models/m1/detail", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Model                 api.LogicalModel     `json:"model"`
		Revision              *api.Revision        `json:"revision"`
		Routes                []api.AdminRouteView `json:"routes"`
		PriceSKUs             []api.PriceSKU       `json:"price_skus"`
		RouteAvailable        bool                 `json:"route_available"`
		RouteError            string               `json:"route_error"`
		CapabilitySourceError string               `json:"capability_source_error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode body: %v (%s)", err, rec.Body.String())
	}
	if got.Model.ID != "m1" || got.Model.Code != "video-x" || got.Revision == nil ||
		got.Revision.ID != "r1" || !bytes.Equal(got.Revision.CapabilitySpec, revision.CapabilitySpec) {
		t.Fatalf("model/revision = %+v / %+v", got.Model, got.Revision)
	}
	if len(got.PriceSKUs) != 1 || got.PriceSKUs[0].Code != "basic" {
		t.Fatalf("price_skus = %+v", got.PriceSKUs)
	}
	if !got.RouteAvailable || got.RouteError != "" || got.CapabilitySourceError != "" {
		t.Fatalf("projection flags = %+v", got)
	}
	if len(got.Routes) != 1 {
		t.Fatalf("routes = %+v", got.Routes)
	}
	route := got.Routes[0]
	if route.RouteID != "route-1" || route.ChannelModelID != "ch-1" || route.ChannelID != "ch-1" ||
		!route.Enabled || route.Priority != 10 || route.Weight != 100 ||
		!route.ChannelEnabled || !route.ChannelModelEnabled {
		t.Fatalf("projected route = %+v", route)
	}
}

func TestAdminModelDetailNotFound(t *testing.T) {
	dir := &fakeDirectory{detailErr: api.ErrNotFound}
	h, _ := New(Deps{Directory: dir, Admin: &fakeAdmin{}, Groups: &fakeGroups{},
		Authorize: func(context.Context, *http.Request) (string, error) { return "admin-1", nil }})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/logical-models/ghost/detail", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAdminModelDetailEmptyCollectionsAreArrays(t *testing.T) {
	model := api.LogicalModel{ID: "m1", Code: "video-x"}
	detail := api.AdminModelDetail{
		Model:     model,
		PriceSKUs: []api.PriceSKU{},
		Routes:    []api.AdminRouteView{},
	}
	dir := &fakeDirectory{model: model, detail: detail}
	h, _ := New(Deps{Directory: dir, Admin: &fakeAdmin{}, Groups: &fakeGroups{},
		Authorize: func(context.Context, *http.Request) (string, error) { return "admin-1", nil }})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/logical-models/m1/detail", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"routes":[]`) ||
		!strings.Contains(body, `"price_skus":[]`) || strings.Contains(body, `"revision"`) ||
		!strings.Contains(body, `"route_available":false`) {
		t.Fatalf("status=%d body=%s", rec.Code, body)
	}
}

type fakeSimulator struct {
	calls  int
	actor  string
	model  string
	intent api.SimulationIntent
	result api.SimulationResult
	err    error
}

func (f *fakeSimulator) Simulate(_ context.Context, actor, modelID string, intent api.SimulationIntent) (api.SimulationResult, error) {
	f.calls++
	f.actor, f.model, f.intent = actor, modelID, intent
	return f.result, f.err
}

func simulateHandler(sim api.Simulator, authorize func(context.Context, *http.Request) (string, error)) *Handler {
	h, err := New(Deps{Directory: &fakeDirectory{}, Admin: &fakeAdmin{}, Groups: &fakeGroups{},
		Authorize: authorize, Simulator: sim})
	if err != nil {
		panic(err)
	}
	return h
}

func TestAdminSimulateAuthorizesBeforeMethodAndBody(t *testing.T) {
	sim := &fakeSimulator{}
	h := simulateHandler(sim, func(context.Context, *http.Request) (string, error) {
		return "", http.ErrNoCookie
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/logical-models/m1/simulate", strings.NewReader(`{bad json`)))
	if rec.Code != http.StatusForbidden || sim.calls != 0 {
		t.Fatalf("status=%d calls=%d body=%s", rec.Code, sim.calls, rec.Body.String())
	}
}

func TestAdminSimulateResponseShapeAndValidation(t *testing.T) {
	sim := &fakeSimulator{result: api.SimulationResult{
		ModelID: "m1", Capability: "video", Operation: "text_to_video", ProductMatch: true,
		SelectedRouteID: "r1",
		Candidates: []api.SimulationCandidate{{
			RouteID: "r1", ChannelModelID: "cm1", ChannelID: "ch1", Enabled: true,
			Priority: 10, Weight: 100, ChannelEnabled: true, ChannelModelEnabled: true,
			CapabilityConfig: json.RawMessage(`{"capability":"video"}`), InPool: true, Matched: true, Selected: true,
		}},
	}}
	h := simulateHandler(sim, func(context.Context, *http.Request) (string, error) { return "admin-1", nil })
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/logical-models/m1/simulate",
		strings.NewReader(`{"capability":"video","operation":"text_to_video","input":{"image":1}}`)))
	if rec.Code != http.StatusOK || sim.calls != 1 || sim.actor != "admin-1" || sim.model != "m1" ||
		sim.intent.Capability != "video" || sim.intent.Operation != "text_to_video" {
		t.Fatalf("status=%d sim=%+v body=%s", rec.Code, sim, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{`"selected_route_id":"r1"`, `"capability_config"`, `"priority":10`, `"weight":100`, `"in_pool":true`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s in %s", want, body)
		}
	}
	for _, forbidden := range []string{"api_key", "secret", "credential"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("simulate response leaked %q: %s", forbidden, body)
		}
	}

	badRequests := []string{
		`{bad`,
		`{"capability":"video","operation":"text_to_video","input":[]}`,
	}
	for _, payload := range badRequests {
		bad := httptest.NewRecorder()
		h.ServeHTTP(bad, httptest.NewRequest(http.MethodPost, "/admin/logical-models/m1/simulate", strings.NewReader(payload)))
		if bad.Code != http.StatusBadRequest {
			t.Fatalf("payload %s status=%d body=%s", payload, bad.Code, bad.Body.String())
		}
	}
	invalid := simulateHandler(&fakeSimulator{err: api.ErrInvalid}, func(context.Context, *http.Request) (string, error) {
		return "admin-1", nil
	})
	rec = httptest.NewRecorder()
	invalid.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/logical-models/m1/simulate",
		strings.NewReader(`{"capability":"other","operation":"text_to_video"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid intent status=%d body=%s", rec.Code, rec.Body.String())
	}

	method := httptest.NewRecorder()
	h.ServeHTTP(method, httptest.NewRequest(http.MethodGet, "/admin/logical-models/m1/simulate", nil))
	if method.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET simulate status=%d want 405", method.Code)
	}
}

func TestAdminSimulateNotFoundAndFailClosed(t *testing.T) {
	authorize := func(context.Context, *http.Request) (string, error) { return "admin-1", nil }
	payload := `{"capability":"video","operation":"text_to_video"}`

	notFound := simulateHandler(&fakeSimulator{err: api.ErrNotFound}, authorize)
	rec := httptest.NewRecorder()
	notFound.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/logical-models/ghost/simulate", strings.NewReader(payload)))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("not found status=%d body=%s", rec.Code, rec.Body.String())
	}

	unavailable := simulateHandler(&fakeSimulator{err: api.ErrChannelDirectoryUnavailable}, authorize)
	rec = httptest.NewRecorder()
	unavailable.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/logical-models/m1/simulate", strings.NewReader(payload)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("channel read surface missing status=%d body=%s", rec.Code, rec.Body.String())
	}

	unwired := simulateHandler(nil, authorize)
	rec = httptest.NewRecorder()
	unwired.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/logical-models/m1/simulate", strings.NewReader(payload)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unwired simulator status=%d body=%s", rec.Code, rec.Body.String())
	}
}
