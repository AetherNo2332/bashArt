package assembly_test

// Real-database route tests for the administrator surfaces mounted by the
// composition root: identity /admin/users, channeladmin /admin/channel-health
// and reorder routes, and the workbench admin tool list. Every request goes
// through the real ServeMux, real stores and real identity sessions so a mount
// or method mismatch fails here instead of only in the browser.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"bashart/backend/assembly"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	identityapi "bashart/backend/capability/identity/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/foundation/outbound"
	"bashart/backend/migrations"
	workbenchapi "bashart/backend/modules/workbench/api"
)

type adminMountsGraph struct {
	graph *assembly.Workbench
	admin identityapi.Session
	user  identityapi.Session
}

func newAdminMountsGraph(t *testing.T) *adminMountsGraph {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "admin-mounts.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// Keep the pool multi-connection: the identity admin list reads its count
	// row and page rows in one call, which needs a second connection while the
	// first result set is still open (the production pool is likewise > 1).
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	objects := newMemObjects()
	outboundClient, err := outbound.New(outbound.Deps{Policy: outbound.Policy{
		Timeout: 5 * time.Minute, MaxBodyBytes: 64 << 20,
	}})
	if err != nil {
		t.Fatalf("outbound: %v", err)
	}
	now := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	deps := assembly.WorkbenchDeps{
		Slice1: assembly.Slice1Deps{
			DB: db, SQLDialect: "sqlite", KV: newMemKV(), Now: func() time.Time { return now }, NewID: slice2ASeqIDs(),
			SkipPolicySeed: false,
			Assets:         assembly.AssetsDeps{Objects: objects, Local: objects, SealKey: bytes.Repeat([]byte("s"), 32)},
			Identity: assembly.IdentityDeps{
				Providers: []identityapi.OAuthProvider{{
					Name: "test-oidc", AuthorizeURL: "https://id.example.com/authorize",
					TokenURL: "https://id.example.com/token", UserInfoURL: "https://id.example.com/userinfo",
					RedirectURL: "https://app.example.com/callback", ClientID: "cid", ClientSecret: "csecret", Scopes: "openid",
				}},
				Scopes:    []string{"user", "asset", "audit", "settings", "workbench"},
				GrantKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
				Outbound:  outboundClient,
			},
			Billing: assembly.BillingDeps{Provider: "test-provider"},
		},
		AllowInsecureChannelBaseURL: true,
	}
	graph, err := assembly.BuildWorkbench(deps)
	if err != nil {
		t.Fatalf("BuildWorkbench: %v", err)
	}
	admin, err := graph.Slice1.Identity.Register(ctx, "root", "root@example.com", "root-password-1", "Root")
	if err != nil {
		t.Fatalf("register first administrator: %v", err)
	}
	if admin.Cookie.Name == "" || admin.Token == "" {
		t.Fatalf("first registration returned no session cookie: %+v", admin)
	}
	user, err := graph.Slice1.Identity.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice")
	if err != nil {
		t.Fatalf("register plain account: %v", err)
	}
	// The workbench admin gate requires the explicit global switch in addition
	// to the administrator role, matching the existing admin CRUD routes.
	key := policysettingsapi.KeyWorkbenchEnabled
	setting, ok, err := graph.Slice1.Policy.Get(ctx, key)
	if err != nil {
		t.Fatalf("read %s: %v", key, err)
	}
	revision := int64(0)
	if ok {
		revision = setting.Revision
	}
	if _, err := graph.Slice1.Policy.Set(ctx, admin.UserID, key, json.RawMessage("true"), revision); err != nil {
		t.Fatalf("enable %s: %v", key, err)
	}
	return &adminMountsGraph{graph: graph, admin: admin, user: user}
}

func (g *adminMountsGraph) do(t *testing.T, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	g.graph.Routes.ServeHTTP(rec, req)
	return rec
}

func (g *adminMountsGraph) request(method, target, body string, account *identityapi.Session) *http.Request {
	return cookieRequest(method, target, body, account)
}

func decodeMountBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode response: %v (status=%d body=%s)", err, rec.Code, rec.Body)
	}
	return value
}

func TestAdminMounts_IdentityUsersChannelAdminAndWorkbenchTools(t *testing.T) {
	g := newAdminMountsGraph(t)

	// Existing identity routes remain reachable next to the new /admin/users mount.
	if rec := g.do(t, httptest.NewRequest(http.MethodGet, "/identity/settings", nil)); rec.Code != http.StatusOK {
		t.Fatalf("public identity settings status=%d body=%s", rec.Code, rec.Body)
	}

	// --- identity /admin/users ------------------------------------------------
	if rec := g.do(t, g.request(http.MethodGet, "/admin/users", "", &g.admin)); rec.Code != http.StatusOK {
		t.Fatalf("admin users list status=%d body=%s", rec.Code, rec.Body)
	} else {
		page := decodeMountBody[map[string]json.RawMessage](t, rec)
		for _, key := range []string{"items", "total", "page", "page_size"} {
			if _, ok := page[key]; !ok {
				t.Fatalf("admin users list wire missing %q: %s", key, rec.Body)
			}
		}
	}
	for name, account := range map[string]*identityapi.Session{"anonymous": nil, "plain user": &g.user} {
		rec := g.do(t, g.request(http.MethodGet, "/admin/users", "", account))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s admin users list status=%d want 403 body=%s", name, rec.Code, rec.Body)
		}
		rec = g.do(t, g.request(http.MethodPatch, "/admin/users/"+g.user.UserID, `{"display_name":"Hijack"}`, account))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s admin user patch status=%d want 403 body=%s", name, rec.Code, rec.Body)
		}
	}

	patch := g.request(http.MethodPatch, "/admin/users/"+g.user.UserID,
		`{"display_name":"Alice Updated","role":"member","status":"active","user_group":"","is_promoter":false}`, &g.admin)
	if rec := g.do(t, patch); rec.Code != http.StatusNoContent {
		t.Fatalf("PATCH admin user status=%d body=%s", rec.Code, rec.Body)
	}
	detailRec := g.do(t, g.request(http.MethodGet, "/admin/users/"+g.user.UserID, "", &g.admin))
	if detailRec.Code != http.StatusOK {
		t.Fatalf("GET admin user detail status=%d body=%s", detailRec.Code, detailRec.Body)
	}
	detail := decodeMountBody[map[string]json.RawMessage](t, detailRec)
	if string(detail["display_name"]) != `"Alice Updated"` {
		t.Fatalf("PATCH did not persist display_name: %s", detailRec.Body)
	}
	if _, ok := detail["phone"]; !ok {
		t.Fatalf("admin user detail wire missing phone: %s", detailRec.Body)
	}
	if string(detail["identities"]) != "[]" {
		t.Fatalf("admin user detail identities=%s want []", detail["identities"])
	}
	// PUT remains refused: PATCH is the single update method the admin adapter sends.
	putRec := g.do(t, g.request(http.MethodPut, "/admin/users/"+g.user.UserID, `{"display_name":"Still Alice"}`, &g.admin))
	if putRec.Code != http.StatusMethodNotAllowed || putRec.Header().Get("Allow") != "GET, PATCH" {
		t.Fatalf("PUT admin user status=%d allow=%q body=%s", putRec.Code, putRec.Header().Get("Allow"), putRec.Body)
	}
	afterPutRec := g.do(t, g.request(http.MethodGet, "/admin/users/"+g.user.UserID, "", &g.admin))
	if afterPutRec.Code != http.StatusOK {
		t.Fatalf("GET admin user detail after PUT status=%d body=%s", afterPutRec.Code, afterPutRec.Body)
	}
	if after := decodeMountBody[map[string]json.RawMessage](t, afterPutRec); string(after["display_name"]) != `"Alice Updated"` {
		t.Fatalf("PUT changed the account: %s", afterPutRec.Body)
	}

	// --- channeladmin ---------------------------------------------------------
	if rec := g.do(t, g.request(http.MethodGet, "/admin/channel-health", "", &g.admin)); rec.Code != http.StatusOK {
		t.Fatalf("admin channel-health status=%d body=%s", rec.Code, rec.Body)
	} else {
		var health []channeladminapi.ChannelHealthSnapshot
		if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil || health == nil {
			t.Fatalf("channel-health body=%s err=%v", rec.Body, err)
		}
	}
	for name, account := range map[string]*identityapi.Session{"anonymous": nil, "plain user": &g.user} {
		if rec := g.do(t, g.request(http.MethodGet, "/admin/channel-health", "", account)); rec.Code != http.StatusForbidden {
			t.Fatalf("%s channel-health status=%d want 403 body=%s", name, rec.Code, rec.Body)
		}
	}

	createChannel := func(name string) channeladminapi.Channel {
		t.Helper()
		body := `{"name":"` + name + `","base_url":"https://api.example.com","api_key":"secret-` + name + `","enabled":true}`
		rec := g.do(t, g.request(http.MethodPost, "/admin/channels", body, &g.admin))
		if rec.Code != http.StatusCreated {
			t.Fatalf("create channel %s status=%d body=%s", name, rec.Code, rec.Body)
		}
		return decodeMountBody[channeladminapi.Channel](t, rec)
	}
	c1, c2 := createChannel("Primary"), createChannel("Secondary")

	reorderRec := g.do(t, g.request(http.MethodPut, "/admin/channels/reorder",
		`{"ids":["`+c2.ID+`","`+c1.ID+`"]}`, &g.admin))
	if reorderRec.Code != http.StatusOK || !strings.Contains(reorderRec.Body.String(), `"status":"reordered"`) {
		t.Fatalf("PUT channels/reorder status=%d body=%s", reorderRec.Code, reorderRec.Body)
	}
	listRec := g.do(t, g.request(http.MethodGet, "/admin/channels?include_disabled=true", "", &g.admin))
	if listRec.Code != http.StatusOK {
		t.Fatalf("list channels status=%d body=%s", listRec.Code, listRec.Body)
	}
	channels := decodeMountBody[[]channeladminapi.Channel](t, listRec)
	if len(channels) != 2 || channels[0].ID != c2.ID || channels[1].ID != c1.ID {
		t.Fatalf("channels after reorder = %+v, want [%s %s]", channels, c2.ID, c1.ID)
	}

	createModel := func(key string) channeladminapi.ChannelModel {
		t.Helper()
		body := `{"channel_id":"` + c1.ID + `","model_key":"` + key + `","display_name":"` + key +
			`","capability":"image","protocol":"image.openai","enabled":true}`
		rec := g.do(t, g.request(http.MethodPost, "/admin/channel-models", body, &g.admin))
		if rec.Code != http.StatusOK {
			t.Fatalf("create channel model %s status=%d body=%s", key, rec.Code, rec.Body)
		}
		return decodeMountBody[channeladminapi.ChannelModel](t, rec)
	}
	m1, m2 := createModel("img-a"), createModel("img-b")
	modelReorderRec := g.do(t, g.request(http.MethodPut, "/admin/channel-models/reorder",
		`{"channel_id":"`+c1.ID+`","ids":["`+m2.ID+`","`+m1.ID+`"]}`, &g.admin))
	if modelReorderRec.Code != http.StatusOK || !strings.Contains(modelReorderRec.Body.String(), `"status":"reordered"`) {
		t.Fatalf("PUT channel-models/reorder status=%d body=%s", modelReorderRec.Code, modelReorderRec.Body)
	}
	snapshotRec := g.do(t, g.request(http.MethodGet, "/admin/channel-models/snapshot?include_disabled=true", "", &g.admin))
	if snapshotRec.Code != http.StatusOK {
		t.Fatalf("model snapshot status=%d body=%s", snapshotRec.Code, snapshotRec.Body)
	}
	rows := decodeMountBody[[]channeladminapi.ChannelModelRow](t, snapshotRec)
	if len(rows) != 2 || rows[0].ChannelModelID != m2.ID || rows[1].ChannelModelID != m1.ID {
		t.Fatalf("models after reorder = %+v, want [%s %s]", rows, m2.ID, m1.ID)
	}

	// The probe port is deliberately unwired: the real route must say 503, not invent ok.
	probeRec := g.do(t, g.request(http.MethodPost, "/admin/channel-models/"+m1.ID+"/probe", "", &g.admin))
	if probeRec.Code != http.StatusServiceUnavailable || !strings.Contains(probeRec.Body.String(), `"code":"channeladmin.error"`) {
		t.Fatalf("probe status=%d want 503 body=%s", probeRec.Code, probeRec.Body)
	}

	// --- workbench admin tools ------------------------------------------------
	saveTool := func(name string, enabled bool) workbenchapi.Tool {
		t.Helper()
		body := `{"kind":"image","name":"` + name + `","enabled":` + boolWord(enabled) +
			`,"capability_json":"{\"capability\":\"image\",\"operation\":\"text_to_image\"}"}`
		rec := g.do(t, g.request(http.MethodPost, "/api/workbench/admin/tools", body, &g.admin))
		if rec.Code != http.StatusCreated {
			t.Fatalf("save tool %s status=%d body=%s", name, rec.Code, rec.Body)
		}
		return decodeMountBody[workbenchapi.Tool](t, rec)
	}
	enabledTool := saveTool("Enabled Tool", true)
	disabledTool := saveTool("Disabled Tool", false)

	adminListRec := g.do(t, g.request(http.MethodGet, "/api/workbench/admin/tools", "", &g.admin))
	if adminListRec.Code != http.StatusOK {
		t.Fatalf("GET workbench admin tools status=%d body=%s", adminListRec.Code, adminListRec.Body)
	}
	adminList := decodeMountBody[struct {
		Tools []workbenchapi.Tool `json:"tools"`
	}](t, adminListRec)
	seen := map[string]bool{}
	for _, tool := range adminList.Tools {
		seen[tool.ID] = tool.Enabled
	}
	if enabled, ok := seen[enabledTool.ID]; !ok || !enabled {
		t.Fatalf("admin tool list missing enabled tool %s: %s", enabledTool.ID, adminListRec.Body)
	}
	if enabled, ok := seen[disabledTool.ID]; !ok || enabled {
		t.Fatalf("admin tool list missing disabled tool %s: %s", disabledTool.ID, adminListRec.Body)
	}

	publicRec := g.do(t, httptest.NewRequest(http.MethodGet, "/api/workbench/tools", nil))
	if publicRec.Code != http.StatusOK {
		t.Fatalf("public tools status=%d body=%s", publicRec.Code, publicRec.Body)
	}
	publicList := decodeMountBody[struct {
		Tools []workbenchapi.Tool `json:"tools"`
	}](t, publicRec)
	if len(publicList.Tools) == 0 {
		t.Fatalf("public tools empty: %s", publicRec.Body)
	}
	for _, tool := range publicList.Tools {
		if tool.ID == disabledTool.ID || !tool.Enabled {
			t.Fatalf("public tools leaked disabled tool: %s", publicRec.Body)
		}
	}

	if rec := g.do(t, g.request(http.MethodGet, "/api/workbench/admin/tools", "", &g.user)); rec.Code != http.StatusForbidden ||
		!strings.Contains(rec.Body.String(), `"code":"workbench.denied"`) {
		t.Fatalf("plain user workbench admin tools status=%d body=%s", rec.Code, rec.Body)
	}
	if rec := g.do(t, httptest.NewRequest(http.MethodGet, "/api/workbench/admin/tools", nil)); rec.Code != http.StatusUnauthorized ||
		!strings.Contains(rec.Body.String(), `"code":"workbench.unauthenticated"`) {
		t.Fatalf("anonymous workbench admin tools status=%d body=%s", rec.Code, rec.Body)
	}

	// Existing POST/PUT/DELETE admin CRUD still works beside the new GET list.
	updateRec := g.do(t, g.request(http.MethodPut, "/api/workbench/admin/tools/"+enabledTool.ID,
		`{"kind":"image","name":"Enabled Tool v2","enabled":true,"capability_json":"{\"capability\":\"image\",\"operation\":\"text_to_image\"}"}`, &g.admin))
	if updateRec.Code != http.StatusCreated {
		t.Fatalf("PUT workbench admin tool status=%d body=%s", updateRec.Code, updateRec.Body)
	}
	if updated := decodeMountBody[workbenchapi.Tool](t, updateRec); updated.Name != "Enabled Tool v2" {
		t.Fatalf("updated tool name=%q body=%s", updated.Name, updateRec.Body)
	}
	deleteRec := g.do(t, g.request(http.MethodDelete, "/api/workbench/admin/tools/"+disabledTool.ID, "", &g.admin))
	if deleteRec.Code != http.StatusOK || !strings.Contains(deleteRec.Body.String(), `"status":"deleted"`) {
		t.Fatalf("DELETE workbench admin tool status=%d body=%s", deleteRec.Code, deleteRec.Body)
	}
	afterDelete := decodeMountBody[struct {
		Tools []workbenchapi.Tool `json:"tools"`
	}](t, g.do(t, g.request(http.MethodGet, "/api/workbench/admin/tools", "", &g.admin)))
	for _, tool := range afterDelete.Tools {
		if tool.ID == disabledTool.ID {
			t.Fatalf("deleted tool still listed: %+v", afterDelete.Tools)
		}
		if tool.ID == enabledTool.ID && tool.Name != "Enabled Tool v2" {
			t.Fatalf("updated tool not listed with new name: %+v", tool)
		}
	}
}

func boolWord(value bool) string {
	if value {
		return "true"
	}
	return "false"
}
