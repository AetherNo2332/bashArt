package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"bashart/backend/capability/identity/api"
)

// adminDirectorySpy records every directory call so the admin route tests can
// prove which handler ran, with which actor and id, and that refused requests
// never reached the capability.
type adminDirectorySpy struct {
	listCalls    int
	detailCalls  int
	createCalls  int
	updateCalls  int
	disableCalls int
	bulkCalls    int

	lastActor  string
	lastID     string
	lastQuery  api.AdminUserQuery
	lastUpdate api.AdminUserUpdateRequest
	lastBulk   []string

	page       api.AdminUserPage
	detail     api.AdminUserDetail
	bulkResult api.BulkDisableResult
	err        error
}

func (s *adminDirectorySpy) List(_ context.Context, query api.AdminUserQuery) (api.AdminUserPage, error) {
	s.listCalls++
	s.lastQuery = query
	return s.page, s.err
}

func (s *adminDirectorySpy) Detail(_ context.Context, userID string) (api.AdminUserDetail, error) {
	s.detailCalls++
	s.lastID = userID
	return s.detail, s.err
}

func (s *adminDirectorySpy) Create(_ context.Context, actorID string, _ api.AdminUserCreateRequest) (api.AdminUserDetail, error) {
	s.createCalls++
	s.lastActor = actorID
	return s.detail, s.err
}

func (s *adminDirectorySpy) Update(_ context.Context, actorID, userID string, req api.AdminUserUpdateRequest) error {
	s.updateCalls++
	s.lastActor, s.lastID, s.lastUpdate = actorID, userID, req
	return s.err
}

func (s *adminDirectorySpy) Disable(_ context.Context, actorID, userID string) error {
	s.disableCalls++
	s.lastActor, s.lastID = actorID, userID
	return s.err
}

func (s *adminDirectorySpy) BulkDisable(_ context.Context, actorID string, userIDs []string) (api.BulkDisableResult, error) {
	s.bulkCalls++
	s.lastActor, s.lastBulk = actorID, userIDs
	return s.bulkResult, s.err
}

func newAdminTestHandler(t *testing.T, admin api.AdminDirectory, authorize func(context.Context, *http.Request) (string, error)) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Auth: &fakeAuth{}, Issuer: fakeIssuer{}, Avatars: newFakeAvatars(),
		PublicSettings: &fakeSettings{settings: defaultPublicSettings()},
		Admin:          admin, Policy: fakeIdentityPolicyAdmin{}, Authorize: authorize,
	})
	if err != nil {
		t.Fatalf("new admin handler: %v", err)
	}
	return handler
}

func allowAdmin(context.Context, *http.Request) (string, error) {
	return "admin-1", nil
}

func decodeObject(t *testing.T, body []byte) map[string]json.RawMessage {
	t.Helper()
	var object map[string]json.RawMessage
	if err := json.Unmarshal(body, &object); err != nil {
		t.Fatalf("response is not a JSON object: %v (body=%s)", err, body)
	}
	return object
}

func TestAdminUsersRoutes_ListDetailCreatePatchAndWireShape(t *testing.T) {
	spy := &adminDirectorySpy{
		page: api.AdminUserPage{
			Items: []api.AdminUserSummary{{UserID: "u1", Username: "alice", Email: "alice@example.com"}},
			Total: 1, Page: 2, PageSize: 5,
		},
		detail: api.AdminUserDetail{
			AdminUserSummary: api.AdminUserSummary{UserID: "u2", Username: "bob"},
			Phone:            "13800000000",
			Identities:       nil,
		},
		bulkResult: api.BulkDisableResult{Disabled: []string{"u2"}, Skipped: []string{"admin-1"}},
	}
	handler := newAdminTestHandler(t, spy, allowAdmin)

	// GET /admin/users reaches the admin directory and emits the snake_case
	// page wire the admin web adapter consumes (items/total/page/page_size).
	rec := request(t, handler, http.MethodGet,
		"/admin/users?search=alice&role=admin&status=active&group=g1&page=2&page_size=5", "", "")
	if rec.Code != http.StatusOK || spy.listCalls != 1 {
		t.Fatalf("list status=%d calls=%d body=%s", rec.Code, spy.listCalls, rec.Body)
	}
	if spy.lastQuery != (api.AdminUserQuery{Search: "alice", Role: "admin", Status: "active", Group: "g1", Page: 2, PageSize: 5}) {
		t.Fatalf("list query = %+v", spy.lastQuery)
	}
	keys := decodeObject(t, rec.Body.Bytes())
	for _, key := range []string{"items", "total", "page", "page_size"} {
		if _, ok := keys[key]; !ok {
			t.Fatalf("list wire missing %q: %s", key, rec.Body)
		}
	}
	for _, key := range []string{"Items", "Total", "Page", "PageSize"} {
		if _, ok := keys[key]; ok {
			t.Fatalf("list wire leaked Go field name %q: %s", key, rec.Body)
		}
	}
	if !strings.Contains(rec.Body.String(), `"user_id":"u1"`) || !strings.Contains(rec.Body.String(), `"page_size":5`) {
		t.Fatalf("list wire body = %s", rec.Body)
	}

	// GET /admin/users/{id} emits lowercase phone and a non-null identities array.
	rec = request(t, handler, http.MethodGet, "/admin/users/u2", "", "")
	if rec.Code != http.StatusOK || spy.detailCalls != 1 || spy.lastID != "u2" {
		t.Fatalf("detail status=%d calls=%d id=%q body=%s", rec.Code, spy.detailCalls, spy.lastID, rec.Body)
	}
	keys = decodeObject(t, rec.Body.Bytes())
	if string(keys["identities"]) != "[]" || string(keys["phone"]) != `"13800000000"` {
		t.Fatalf("detail wire = %s", rec.Body)
	}
	for _, key := range []string{"Phone", "Identities"} {
		if _, ok := keys[key]; ok {
			t.Fatalf("detail wire leaked Go field name %q: %s", key, rec.Body)
		}
	}

	// POST /admin/users creates through the authorized actor and returns 201.
	rec = request(t, handler, http.MethodPost, "/admin/users",
		`{"username":"carol","email":"carol@example.com","phone":"13900000000","password":"correct-horse","display_name":"Carol","role":"member","user_group":"g1","is_promoter":true}`, "")
	if rec.Code != http.StatusCreated || spy.createCalls != 1 || spy.lastActor != "admin-1" {
		t.Fatalf("create status=%d calls=%d actor=%q body=%s", rec.Code, spy.createCalls, spy.lastActor, rec.Body)
	}

	// PATCH /admin/users/{id} is the single update method (frontend sends PATCH).
	rec = request(t, handler, http.MethodPatch, "/admin/users/u2",
		`{"display_name":"Robert","role":"member","status":"active","user_group":"g2","is_promoter":true}`, "")
	if rec.Code != http.StatusNoContent || spy.updateCalls != 1 || spy.lastActor != "admin-1" || spy.lastID != "u2" {
		t.Fatalf("patch status=%d calls=%d actor=%q id=%q body=%s", rec.Code, spy.updateCalls, spy.lastActor, spy.lastID, rec.Body)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("patch body = %q, want empty 204", rec.Body)
	}
	wantUpdate := api.AdminUserUpdateRequest{
		DisplayName: stringPointer("Robert"), Role: stringPointer("member"), Status: stringPointer("active"),
		UserGroup: stringPointer("g2"), IsPromoter: boolPointer(true),
	}
	if !reflect.DeepEqual(spy.lastUpdate, wantUpdate) {
		t.Fatalf("patch request = %+v, want %+v", spy.lastUpdate, wantUpdate)
	}

	// PUT is not the admin update method: it is refused before the directory.
	rec = request(t, handler, http.MethodPut, "/admin/users/u2", `{"display_name":"Robert"}`, "")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, PATCH" || spy.updateCalls != 1 {
		t.Fatalf("put status=%d allow=%q calls=%d body=%s", rec.Code, rec.Header().Get("Allow"), spy.updateCalls, rec.Body)
	}

	// POST /admin/users/{id}/disable and bulk-disable keep their own methods and wire.
	rec = request(t, handler, http.MethodPost, "/admin/users/u2/disable", "", "")
	if rec.Code != http.StatusNoContent || spy.disableCalls != 1 || spy.lastActor != "admin-1" || spy.lastID != "u2" {
		t.Fatalf("disable status=%d calls=%d actor=%q id=%q body=%s", rec.Code, spy.disableCalls, spy.lastActor, spy.lastID, rec.Body)
	}
	rec = request(t, handler, http.MethodPost, "/admin/users/bulk-disable", `{"user_ids":["u2","admin-1"]}`, "")
	if rec.Code != http.StatusOK || spy.bulkCalls != 1 || spy.lastActor != "admin-1" || len(spy.lastBulk) != 2 {
		t.Fatalf("bulk status=%d calls=%d actor=%q ids=%v body=%s", rec.Code, spy.bulkCalls, spy.lastActor, spy.lastBulk, rec.Body)
	}
	keys = decodeObject(t, rec.Body.Bytes())
	if string(keys["disabled"]) != `["u2"]` || string(keys["skipped"]) != `["admin-1"]` || keys["Disabled"] != nil {
		t.Fatalf("bulk wire = %s", rec.Body)
	}
}

func stringPointer(value string) *string { return &value }
func boolPointer(value bool) *bool       { return &value }

// TestAdminUsersPatch_OmittedFieldsStayNilAndExplicitEmptyValuesAreForwarded
// pins the tri-state wire contract of PATCH /admin/users/:id: a field that is
// absent from the JSON body reaches the directory as nil (unchanged), while an
// explicit empty string / false is a real value the directory can apply.
func TestAdminUsersPatch_OmittedFieldsStayNilAndExplicitEmptyValuesAreForwarded(t *testing.T) {
	spy := &adminDirectorySpy{}
	handler := newAdminTestHandler(t, spy, allowAdmin)

	// Only display_name is sent: every other field stays nil, so the capability
	// keeps the stored promoter flag and the other directory fields.
	rec := request(t, handler, http.MethodPatch, "/admin/users/u2", `{"display_name":"Renamed"}`, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("partial patch status = %d body=%s", rec.Code, rec.Body)
	}
	if spy.lastUpdate.DisplayName == nil || *spy.lastUpdate.DisplayName != "Renamed" {
		t.Fatalf("display_name = %v, want Renamed", spy.lastUpdate.DisplayName)
	}
	if spy.lastUpdate.IsPromoter != nil || spy.lastUpdate.Role != nil || spy.lastUpdate.Status != nil || spy.lastUpdate.UserGroup != nil {
		t.Fatalf("omitted fields must stay nil: %+v", spy.lastUpdate)
	}

	// Explicit empty strings and false are values, not "not provided".
	rec = request(t, handler, http.MethodPatch, "/admin/users/u2",
		`{"display_name":"","role":"member","status":"active","user_group":"","is_promoter":false}`, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("explicit empty patch status = %d body=%s", rec.Code, rec.Body)
	}
	want := api.AdminUserUpdateRequest{
		DisplayName: stringPointer(""), Role: stringPointer("member"), Status: stringPointer("active"),
		UserGroup: stringPointer(""), IsPromoter: boolPointer(false),
	}
	if !reflect.DeepEqual(spy.lastUpdate, want) {
		t.Fatalf("explicit patch request = %+v, want %+v", spy.lastUpdate, want)
	}
}

func TestAdminUsersRoutes_RefuseWrongMethodsAndUnknownShapes(t *testing.T) {
	spy := &adminDirectorySpy{}
	handler := newAdminTestHandler(t, spy, allowAdmin)
	cases := []struct {
		name           string
		method, target string
		body           string
		want           int
		allow          string
	}{
		{"collection put", http.MethodPut, "/admin/users", `{}`, http.StatusMethodNotAllowed, "GET, POST"},
		{"collection delete", http.MethodDelete, "/admin/users", "", http.StatusMethodNotAllowed, "GET, POST"},
		{"detail delete", http.MethodDelete, "/admin/users/u2", "", http.StatusMethodNotAllowed, "GET, PATCH"},
		{"detail post", http.MethodPost, "/admin/users/u2", `{}`, http.StatusMethodNotAllowed, "GET, PATCH"},
		{"disable get", http.MethodGet, "/admin/users/u2/disable", "", http.StatusMethodNotAllowed, "POST"},
		{"disable patch", http.MethodPatch, "/admin/users/u2/disable", `{}`, http.StatusMethodNotAllowed, "POST"},
		{"bulk-disable get", http.MethodGet, "/admin/users/bulk-disable", "", http.StatusMethodNotAllowed, "POST"},
		{"trailing slash only", http.MethodGet, "/admin/users/", "", http.StatusNotFound, ""},
		{"extra detail segment", http.MethodPatch, "/admin/users/u2/extra", `{}`, http.StatusNotFound, ""},
		{"extra disable segment", http.MethodPost, "/admin/users/u2/disable/extra", "", http.StatusNotFound, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := request(t, handler, tc.method, tc.target, tc.body, "")
			if rec.Code != tc.want {
				t.Fatalf("status=%d want=%d body=%s", rec.Code, tc.want, rec.Body)
			}
			if tc.allow != "" && rec.Header().Get("Allow") != tc.allow {
				t.Fatalf("Allow=%q want=%q", rec.Header().Get("Allow"), tc.allow)
			}
		})
	}
	if spy.listCalls+spy.detailCalls+spy.createCalls+spy.updateCalls+spy.disableCalls+spy.bulkCalls != 0 {
		t.Fatalf("refused routes reached the directory: %+v", spy)
	}
}

func TestAdminUsersRoutes_AuthorizationFailsClosedBeforeDirectory(t *testing.T) {
	authorizers := []struct {
		name      string
		authorize func(context.Context, *http.Request) (string, error)
		want      int
	}{
		{"non-admin gate error", func(context.Context, *http.Request) (string, error) {
			return "", fmt.Errorf("%w: not an administrator", api.ErrDenied)
		}, http.StatusForbidden},
		{"gate resolves no actor", func(context.Context, *http.Request) (string, error) {
			return "", nil
		}, http.StatusForbidden},
		{"gate returns unauthenticated", func(context.Context, *http.Request) (string, error) {
			return "", fmt.Errorf("%w: no session", api.ErrUnauthenticated)
		}, http.StatusUnauthorized},
	}
	endpoints := []struct {
		method, target, body string
	}{
		{http.MethodGet, "/admin/users", ""},
		{http.MethodGet, "/admin/users/u2", ""},
		{http.MethodPost, "/admin/users", `{"username":"x"}`},
		{http.MethodPatch, "/admin/users/u2", `{"display_name":"X"}`},
		{http.MethodPut, "/admin/users/u2", `{"display_name":"X"}`},
		{http.MethodPost, "/admin/users/u2/disable", ""},
		{http.MethodPost, "/admin/users/bulk-disable", `{"user_ids":["u2"]}`},
	}
	for _, auth := range authorizers {
		t.Run(auth.name, func(t *testing.T) {
			spy := &adminDirectorySpy{}
			handler := newAdminTestHandler(t, spy, auth.authorize)
			for _, ep := range endpoints {
				rec := request(t, handler, ep.method, ep.target, ep.body, "")
				if rec.Code != auth.want {
					t.Fatalf("%s %s status=%d want=%d body=%s", ep.method, ep.target, rec.Code, auth.want, rec.Body)
				}
			}
			if spy.listCalls+spy.detailCalls+spy.createCalls+spy.updateCalls+spy.disableCalls+spy.bulkCalls != 0 {
				t.Fatalf("unauthorized request reached the directory: %+v", spy)
			}
		})
	}
}
