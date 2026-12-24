package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/channeladmin/api"
)

// batchDirectory records read calls and can return classified errors.
type batchDirectory struct {
	*fakeDirectory
	channelModelsErr  error
	snapshotErr       error
	priceTiersErr     error
	channelModelsID   string
	channelModelsInc  bool
	snapshotInc       bool
	priceTiersID      string
	priceTiersInc     bool
	channelModelsRows []api.ChannelModel
	snapshotRows      []api.ChannelModelRow
	priceTiersRows    []api.PriceTier
}

func (d *batchDirectory) ChannelModels(_ context.Context, channelID string, includeDisabled bool) ([]api.ChannelModel, error) {
	d.channelModelsID, d.channelModelsInc = channelID, includeDisabled
	return d.channelModelsRows, d.channelModelsErr
}
func (d *batchDirectory) ChannelModelSnapshot(_ context.Context, includeDisabled bool) ([]api.ChannelModelRow, error) {
	d.snapshotInc = includeDisabled
	return d.snapshotRows, d.snapshotErr
}
func (d *batchDirectory) PriceTiers(_ context.Context, channelModelID string, includeDisabled bool) ([]api.PriceTier, error) {
	d.priceTiersID, d.priceTiersInc = channelModelID, includeDisabled
	return d.priceTiersRows, d.priceTiersErr
}

// batchAdmin records every new mutation call and can return classified errors.
type batchAdmin struct {
	*fakeAdmin
	actor             string
	duplicateID       string
	duplicateOut      api.Channel
	duplicateErr      error
	deleteIDs         []string
	deleteErr         error
	repriceReq        api.ChannelModelBatchRepriceRequest
	repriceErr        error
	protocolReq       api.ChannelModelBatchProtocolRequest
	protocolErr       error
	deletedCount      int
	repricedCount     int
	protocolizedCount int
}

func (a *batchAdmin) DuplicateChannel(_ context.Context, actor, id string) (api.Channel, error) {
	a.actor, a.duplicateID = actor, id
	return a.duplicateOut, a.duplicateErr
}
func (a *batchAdmin) BatchDeleteChannelModels(_ context.Context, actor string, ids []string) (int, error) {
	a.actor, a.deleteIDs = actor, append([]string(nil), ids...)
	if len(ids) == 0 {
		return 0, api.ErrInvalidModel
	}
	return a.deletedCount, a.deleteErr
}
func (a *batchAdmin) BatchRepriceChannelModels(_ context.Context, actor string, req api.ChannelModelBatchRepriceRequest) (int, error) {
	a.actor, a.repriceReq = actor, req
	if len(req.IDs) == 0 {
		return 0, api.ErrInvalidModel
	}
	for _, value := range []*int64{req.ChannelModelPricePatch.UnitPriceMicrocredits, req.ChannelModelPricePatch.InputTokenPriceMicrocredits, req.ChannelModelPricePatch.OutputTokenPriceMicrocredits} {
		if value != nil && *value < 0 {
			return 0, api.ErrInvalidModel
		}
	}
	return a.repricedCount, a.repriceErr
}
func (a *batchAdmin) BatchUpdateChannelModelProtocol(_ context.Context, actor string, req api.ChannelModelBatchProtocolRequest) (int, error) {
	a.actor, a.protocolReq = actor, req
	if len(req.IDs) == 0 || strings.TrimSpace(req.Protocol) == "" {
		return 0, api.ErrInvalidModel
	}
	return a.protocolizedCount, a.protocolErr
}

func doBatchRequest(h *Handler, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	h.ServeHTTP(rec, httptest.NewRequest(method, path, reader))
	return rec
}

func TestNewReadRoutesUseDirectoryAndValidateParams(t *testing.T) {
	dir := &batchDirectory{
		fakeDirectory:     &fakeDirectory{},
		channelModelsRows: []api.ChannelModel{{ID: "m1", ChannelID: "c1", ModelKey: "gpt"}},
		snapshotRows:      []api.ChannelModelRow{{ChannelID: "c1", ChannelModelID: "m1", ModelKey: "gpt"}},
		priceTiersRows:    []api.PriceTier{{ID: "t1", ChannelModelID: "m1"}},
	}
	admin := &batchAdmin{fakeAdmin: &fakeAdmin{}}
	h := newRouteHandler(t, dir, admin, allowChannelAdmin)

	rec := doBatchRequest(h, http.MethodGet, "/admin/channels/c1/models", "")
	if rec.Code != http.StatusOK || dir.channelModelsID != "c1" || !dir.channelModelsInc ||
		!strings.Contains(rec.Body.String(), `"model_key":"gpt"`) {
		t.Fatalf("GET channel models status=%d id=%q inc=%v body=%s", rec.Code, dir.channelModelsID, dir.channelModelsInc, rec.Body)
	}
	dir.channelModelsErr = api.ErrNotFound
	if rec = doBatchRequest(h, http.MethodGet, "/admin/channels/c1/models", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("GET channel models 404 status=%d body=%s", rec.Code, rec.Body)
	}
	if rec = doBatchRequest(h, http.MethodPost, "/admin/channels/c1/models", "{}"); rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" {
		t.Fatalf("POST channel models status=%d allow=%q", rec.Code, rec.Header().Get("Allow"))
	}
	dir.channelModelsErr = nil

	rec = doBatchRequest(h, http.MethodGet, "/admin/channel-models", "")
	if rec.Code != http.StatusOK || !dir.snapshotInc || !strings.Contains(rec.Body.String(), `"channel_model_id":"m1"`) {
		t.Fatalf("GET channel-models status=%d inc=%v body=%s", rec.Code, dir.snapshotInc, rec.Body)
	}
	// POST /admin/channel-models remains the existing save-model route.
	if rec = doBatchRequest(h, http.MethodPost, "/admin/channel-models", "{}"); rec.Code != http.StatusOK {
		t.Fatalf("POST channel-models status=%d body=%s", rec.Code, rec.Body)
	}

	rec = doBatchRequest(h, http.MethodGet, "/admin/price-tiers?channel_model_id=m1", "")
	if rec.Code != http.StatusOK || dir.priceTiersID != "m1" || !dir.priceTiersInc ||
		!strings.Contains(rec.Body.String(), `"id":"t1"`) {
		t.Fatalf("GET price-tiers status=%d id=%q inc=%v body=%s", rec.Code, dir.priceTiersID, dir.priceTiersInc, rec.Body)
	}
	if rec = doBatchRequest(h, http.MethodGet, "/admin/price-tiers", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing channel_model_id status=%d body=%s", rec.Code, rec.Body)
	}
	dir.priceTiersErr = api.ErrNotFound
	if rec = doBatchRequest(h, http.MethodGet, "/admin/price-tiers?channel_model_id=missing", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("price-tiers 404 status=%d body=%s", rec.Code, rec.Body)
	}
}

func TestDuplicateChannelRouteAndErrorClassification(t *testing.T) {
	admin := &batchAdmin{
		fakeAdmin:    &fakeAdmin{},
		duplicateOut: api.Channel{ID: "c2", Name: "Primary (copy)", Scope: api.ScopeSystem},
	}
	h := newRouteHandler(t, &fakeDirectory{}, admin, allowChannelAdmin)

	rec := doBatchRequest(h, http.MethodPost, "/admin/channels/c1/duplicate", "")
	if rec.Code != http.StatusOK || admin.actor != "admin-1" || admin.duplicateID != "c1" ||
		!strings.Contains(rec.Body.String(), `"id":"c2"`) {
		t.Fatalf("duplicate status=%d actor=%q id=%q body=%s", rec.Code, admin.actor, admin.duplicateID, rec.Body)
	}
	for _, tc := range []struct {
		err  error
		want int
	}{
		{api.ErrNotFound, http.StatusNotFound},
		{api.ErrConflict, http.StatusConflict},
		{api.ErrScopeForbidden, http.StatusBadRequest},
		{api.ErrInvalidChannel, http.StatusBadRequest},
	} {
		admin.duplicateErr = tc.err
		if rec = doBatchRequest(h, http.MethodPost, "/admin/channels/c1/duplicate", ""); rec.Code != tc.want {
			t.Fatalf("duplicate err=%v status=%d want=%d body=%s", tc.err, rec.Code, tc.want, rec.Body)
		}
	}
	if rec = doBatchRequest(h, http.MethodGet, "/admin/channels/c1/duplicate", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET duplicate status=%d", rec.Code)
	}
}

func TestBatchRoutesForwardActorAndClassifyErrors(t *testing.T) {
	admin := &batchAdmin{fakeAdmin: &fakeAdmin{}, deletedCount: 2, repricedCount: 2, protocolizedCount: 2}
	h := newRouteHandler(t, &fakeDirectory{}, admin, allowChannelAdmin)

	rec := doBatchRequest(h, http.MethodPost, "/admin/channel-models/batch-delete", `{"ids":["m1","m2"]}`)
	if rec.Code != http.StatusOK || admin.actor != "admin-1" || strings.Join(admin.deleteIDs, ",") != "m1,m2" ||
		!strings.Contains(rec.Body.String(), `"updated":2`) {
		t.Fatalf("batch-delete status=%d actor=%q ids=%v body=%s", rec.Code, admin.actor, admin.deleteIDs, rec.Body)
	}

	body := `{"ids":["m1","m2"],"unit_price_microcredits":0,"output_token_price_microcredits":42}`
	rec = doBatchRequest(h, http.MethodPost, "/admin/channel-models/batch-reprice", body)
	if rec.Code != http.StatusOK || admin.repriceReq.ChannelModelPricePatch.UnitPriceMicrocredits == nil ||
		*admin.repriceReq.ChannelModelPricePatch.UnitPriceMicrocredits != 0 || admin.repriceReq.ChannelModelPricePatch.InputTokenPriceMicrocredits != nil ||
		admin.repriceReq.ChannelModelPricePatch.OutputTokenPriceMicrocredits == nil || *admin.repriceReq.ChannelModelPricePatch.OutputTokenPriceMicrocredits != 42 {
		t.Fatalf("batch-reprice status=%d patch=%+v body=%s", rec.Code, admin.repriceReq.ChannelModelPricePatch, rec.Body)
	}
	if rec = doBatchRequest(h, http.MethodPost, "/admin/channel-models/batch-reprice", `{"ids":["m1"],"unit_price_microcredits":-1}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("negative price status=%d body=%s", rec.Code, rec.Body)
	}
	if rec = doBatchRequest(h, http.MethodPost, "/admin/channel-models/batch-reprice", `{"ids":["m1"],"unknown":1}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status=%d body=%s", rec.Code, rec.Body)
	}

	rec = doBatchRequest(h, http.MethodPost, "/admin/channel-models/batch-protocol", `{"ids":["m1"],"protocol":"image.openai"}`)
	if rec.Code != http.StatusOK || admin.protocolReq.Protocol != "image.openai" || !strings.Contains(rec.Body.String(), `"updated":2`) {
		t.Fatalf("batch-protocol status=%d req=%+v body=%s", rec.Code, admin.protocolReq, rec.Body)
	}

	for _, tc := range []struct {
		err  error
		want int
	}{
		{api.ErrInvalidModel, http.StatusBadRequest},
		{api.ErrNotFound, http.StatusNotFound},
		{api.ErrConflict, http.StatusConflict},
	} {
		admin.deleteErr, admin.repriceErr, admin.protocolErr = tc.err, tc.err, tc.err
		for _, path := range []string{
			"/admin/channel-models/batch-delete",
			"/admin/channel-models/batch-reprice",
			"/admin/channel-models/batch-protocol",
		} {
			body := `{"ids":["m1"]}`
			if strings.HasSuffix(path, "reprice") {
				body = `{"ids":["m1"],"unit_price_microcredits":1}`
			} else if strings.HasSuffix(path, "protocol") {
				body = `{"ids":["m1"],"protocol":"chat-completion"}`
			}
			if rec = doBatchRequest(h, http.MethodPost, path, body); rec.Code != tc.want {
				t.Fatalf("%s err=%v status=%d want=%d body=%s", path, tc.err, rec.Code, tc.want, rec.Body)
			}
		}
	}
	for _, path := range []string{
		"/admin/channel-models/batch-delete",
		"/admin/channel-models/batch-reprice",
		"/admin/channel-models/batch-protocol",
	} {
		if rec = doBatchRequest(h, http.MethodGet, path, ""); rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET %s status=%d", path, rec.Code)
		}
	}
}

func TestNewEndpointsRequireAuthorization(t *testing.T) {
	dir := &batchDirectory{fakeDirectory: &fakeDirectory{}}
	admin := &batchAdmin{fakeAdmin: &fakeAdmin{}}
	h := newRouteHandler(t, dir, admin, func(context.Context, *http.Request) (string, error) {
		return "", errors.New("forbidden")
	})
	requests := []struct{ method, path, body string }{
		{http.MethodGet, "/admin/channels/c1/models", ""},
		{http.MethodPost, "/admin/channels/c1/duplicate", ""},
		{http.MethodGet, "/admin/channel-models", ""},
		{http.MethodGet, "/admin/price-tiers?channel_model_id=m1", ""},
		{http.MethodPost, "/admin/channel-models/batch-delete", `{"ids":["m1"]}`},
		{http.MethodPost, "/admin/channel-models/batch-reprice", `{"ids":["m1"],"unit_price_microcredits":1}`},
		{http.MethodPost, "/admin/channel-models/batch-protocol", `{"ids":["m1"],"protocol":"chat-completion"}`},
	}
	for _, req := range requests {
		rec := doBatchRequest(h, req.method, req.path, req.body)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"code":"channeladmin.forbidden"`) {
			t.Fatalf("%s %s status=%d body=%s", req.method, req.path, rec.Code, rec.Body)
		}
	}
	var result api.ChannelModelBatchResult
	if err := json.Unmarshal([]byte(`{"updated":2}`), &result); err != nil || result.Updated != 2 {
		t.Fatalf("batch result decode: %v %+v", err, result)
	}
}
