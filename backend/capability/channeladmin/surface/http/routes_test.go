package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/channeladmin/api"
)

// healthDirectory wraps the package's no-op directory with a controllable
// health projection and a call counter for the /admin/channel-health route.
type healthDirectory struct {
	*fakeDirectory
	health []api.ChannelHealthSnapshot
	calls  int
}

func (d *healthDirectory) ChannelHealth(context.Context) ([]api.ChannelHealthSnapshot, error) {
	d.calls++
	return d.health, nil
}
func (d *healthDirectory) ChannelModelHealth(context.Context, string) ([]api.ChannelModelHealthSnapshot, error) {
	return nil, nil
}

// routeAdmin wraps the package's no-op admin fake and records the calls the
// route-order tests care about: reorder must never fall through to the generic
// update/delete branches.
type routeAdmin struct {
	*fakeAdmin
	updateChannelCalls   int
	deleteChannelCalls   int
	reorderChannelsCalls int
	reorderActor         string
	reorderIDs           []string
	reorderModelsCalls   int
	reorderModelActor    string
	reorderModelChannel  string
	reorderModelIDs      []string
	saveModelCalls       int
	probeCalls           int
	probeErr             error
}

func (a *routeAdmin) UpdateChannel(context.Context, string, api.ChannelWrite) (api.Channel, error) {
	a.updateChannelCalls++
	return api.Channel{}, nil
}

func (a *routeAdmin) DeleteChannel(context.Context, string, string) error {
	a.deleteChannelCalls++
	return nil
}

func (a *routeAdmin) SaveChannelModel(context.Context, string, api.ChannelModelWrite) (api.ChannelModel, error) {
	a.saveModelCalls++
	return api.ChannelModel{}, nil
}

func (a *routeAdmin) ReorderChannels(_ context.Context, actor string, ids []string) error {
	a.reorderChannelsCalls++
	a.reorderActor = actor
	a.reorderIDs = append([]string(nil), ids...)
	return nil
}

func (a *routeAdmin) ReorderChannelModels(_ context.Context, actor, channelID string, ids []string) error {
	a.reorderModelsCalls++
	a.reorderModelActor = actor
	a.reorderModelChannel = channelID
	a.reorderModelIDs = append([]string(nil), ids...)
	return nil
}

func (a *routeAdmin) TestChannelModel(context.Context, string, string) (api.ProbeResult, error) {
	a.probeCalls++
	if a.probeErr != nil {
		return api.ProbeResult{}, a.probeErr
	}
	return api.ProbeResult{OK: true}, nil
}

func allowChannelAdmin(context.Context, *http.Request) (string, error) {
	return "admin-1", nil
}

func newRouteHandler(t *testing.T, directory api.Directory, admin api.Admin, authorize func(context.Context, *http.Request) (string, error)) *Handler {
	t.Helper()
	handler, err := New(Deps{Directory: directory, Admin: admin, Authorize: authorize})
	if err != nil {
		t.Fatalf("new channeladmin handler: %v", err)
	}
	return handler
}

func TestServeHTTPChannelHealthRouteUsesDirectoryAndRejectsOtherMethods(t *testing.T) {
	dir := &healthDirectory{
		fakeDirectory: &fakeDirectory{},
		health: []api.ChannelHealthSnapshot{{
			ChannelID: "c1", ChannelName: "Primary", Enabled: true,
			Calls24h: 3, Success24h: 2, Failure24h: 1, RecentFailures: []api.RecentCallFailure{},
		}},
	}
	deny := false
	h := newRouteHandler(t, dir, &routeAdmin{fakeAdmin: &fakeAdmin{}}, func(context.Context, *http.Request) (string, error) {
		if deny {
			return "", errors.New("not admin")
		}
		return "admin-1", nil
	})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/channel-health", nil))
	if rec.Code != http.StatusOK || dir.calls != 1 {
		t.Fatalf("GET channel-health status=%d calls=%d body=%s", rec.Code, dir.calls, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"channel_id":"c1"`) || !strings.Contains(rec.Body.String(), `"calls_24h":3`) {
		t.Fatalf("channel-health body = %s", rec.Body)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/channel-health", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" || dir.calls != 1 {
		t.Fatalf("POST channel-health status=%d allow=%q calls=%d body=%s",
			rec.Code, rec.Header().Get("Allow"), dir.calls, rec.Body)
	}

	deny = true
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/channel-health", nil))
	if rec.Code != http.StatusForbidden || dir.calls != 1 {
		t.Fatalf("denied channel-health status=%d calls=%d body=%s", rec.Code, dir.calls, rec.Body)
	}
}

func TestServeHTTPChannelReorderIsNotShadowedByGenericUpdate(t *testing.T) {
	admin := &routeAdmin{fakeAdmin: &fakeAdmin{}}
	h := newRouteHandler(t, &fakeDirectory{}, admin, allowChannelAdmin)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/admin/channels/reorder",
		strings.NewReader(`{"ids":["c2","c1"]}`)))
	if rec.Code != http.StatusOK || admin.reorderChannelsCalls != 1 || admin.updateChannelCalls != 0 {
		t.Fatalf("reorder status=%d reorderCalls=%d updateCalls=%d body=%s",
			rec.Code, admin.reorderChannelsCalls, admin.updateChannelCalls, rec.Body)
	}
	if admin.reorderActor != "admin-1" || strings.Join(admin.reorderIDs, ",") != "c2,c1" ||
		!strings.Contains(rec.Body.String(), `"status":"reordered"`) {
		t.Fatalf("reorder actor=%q ids=%v body=%s", admin.reorderActor, admin.reorderIDs, rec.Body)
	}

	// A non-PUT on the exact reorder path is a method error, never a channel
	// delete or update addressed by the id "reorder".
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/admin/channels/reorder", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "PUT" ||
		admin.deleteChannelCalls != 0 || admin.updateChannelCalls != 0 {
		t.Fatalf("DELETE reorder status=%d allow=%q deleteCalls=%d updateCalls=%d body=%s",
			rec.Code, rec.Header().Get("Allow"), admin.deleteChannelCalls, admin.updateChannelCalls, rec.Body)
	}
}

func TestServeHTTPChannelModelReorderAndProbeRoutes(t *testing.T) {
	admin := &routeAdmin{fakeAdmin: &fakeAdmin{}}
	h := newRouteHandler(t, &fakeDirectory{}, admin, allowChannelAdmin)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/admin/channel-models/reorder",
		strings.NewReader(`{"channel_id":"c1","ids":["m2","m1"]}`)))
	if rec.Code != http.StatusOK || admin.reorderModelsCalls != 1 || admin.saveModelCalls != 0 {
		t.Fatalf("model reorder status=%d reorderCalls=%d saveCalls=%d body=%s",
			rec.Code, admin.reorderModelsCalls, admin.saveModelCalls, rec.Body)
	}
	if admin.reorderModelActor != "admin-1" || admin.reorderModelChannel != "c1" ||
		strings.Join(admin.reorderModelIDs, ",") != "m2,m1" || !strings.Contains(rec.Body.String(), `"status":"reordered"`) {
		t.Fatalf("model reorder actor=%q channel=%q ids=%v body=%s",
			admin.reorderModelActor, admin.reorderModelChannel, admin.reorderModelIDs, rec.Body)
	}

	// The probe port is unwired in the composition root; the surface maps that
	// classified error to an honest 503.
	admin.probeErr = api.ErrOutboundUnavailable
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/channel-models/m1/probe", nil))
	if rec.Code != http.StatusServiceUnavailable || admin.probeCalls != 1 ||
		!strings.Contains(rec.Body.String(), `"code":"channeladmin.error"`) {
		t.Fatalf("probe status=%d calls=%d body=%s", rec.Code, admin.probeCalls, rec.Body)
	}
}
