package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/logicalmodel/api"
)

type fakeDirectory struct{ models []api.LogicalModel }

func (f *fakeDirectory) Model(context.Context, string) (api.LogicalModel, error) {
	return api.LogicalModel{}, api.ErrNotFound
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
	return f.models, nil
}
func (f *fakeDirectory) Revision(context.Context, string) (api.Revision, error) {
	return api.Revision{ID: "r1", CapabilitySpecJSON: "{}"}, nil
}
func (f *fakeDirectory) Routes(context.Context, string) ([]api.Route, error) { return nil, nil }
func (f *fakeDirectory) PriceSKUs(context.Context, string) ([]api.PriceSKU, error) {
	return nil, nil
}

type fakeAdmin struct{ calls int }

func (f *fakeAdmin) CreateModel(context.Context, string, api.LogicalModel) (api.LogicalModel, error) {
	f.calls++
	return api.LogicalModel{ID: "m1"}, nil
}
func (f *fakeAdmin) UpdateModel(context.Context, string, api.LogicalModel) (api.LogicalModel, error) {
	return api.LogicalModel{}, nil
}
func (f *fakeAdmin) ArchiveModel(context.Context, string, string) error { return nil }
func (f *fakeAdmin) PublishRevision(context.Context, string, string, string, string) (api.Revision, error) {
	return api.Revision{}, nil
}
func (f *fakeAdmin) SaveRoute(context.Context, string, api.Route) (api.Route, error) {
	return api.Route{}, nil
}
func (f *fakeAdmin) DeleteRoute(context.Context, string, string) error { return nil }
func (f *fakeAdmin) SavePriceSKU(context.Context, string, api.PriceSKU) (api.PriceSKU, error) {
	return api.PriceSKU{}, nil
}
func (f *fakeAdmin) DeletePriceSKU(context.Context, string, string) error { return nil }

type fakeGroups struct{}

func (f *fakeGroups) Create(context.Context, string, api.UserGroup) (api.UserGroup, error) {
	return api.UserGroup{}, nil
}
func (f *fakeGroups) Update(context.Context, string, api.UserGroup) (api.UserGroup, error) {
	return api.UserGroup{}, nil
}
func (f *fakeGroups) Delete(context.Context, string, string) error { return nil }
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

func TestPublicModelsReadNeedsNoAdmin(t *testing.T) {
	h, err := New(Deps{Directory: &fakeDirectory{models: []api.LogicalModel{{ID: "m1", Code: "video-x", Name: "Video X", Enabled: true}}},
		Admin: &fakeAdmin{}, Groups: &fakeGroups{}, Authorize: func(context.Context, *http.Request) (string, error) {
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
