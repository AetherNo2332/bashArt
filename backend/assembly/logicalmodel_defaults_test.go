package assembly

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	logicalmodel "bashart/backend/capability/logicalmodel"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	logicalmodelstore "bashart/backend/capability/logicalmodel/store"
	logicalsurface "bashart/backend/capability/logicalmodel/surface/http"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

type defaultsTestAudit struct{}

func (defaultsTestAudit) Record(context.Context, string, string, string, string, string, map[string]string) error {
	return nil
}

type defaultsTestChannels struct{}

func (defaultsTestChannels) ChannelAccess(context.Context, string) (logicalmodelapi.ChannelAccess, error) {
	return logicalmodelapi.ChannelAccess{}, logicalmodelapi.ErrNotFound
}

// TestModelDefaultsHTTPRoundTrip wires the real logicalmodel store, module and
// ValidateModel adapter behind the real HTTP surface and proves the user ->
// system resolution, fail-closed invalid writes and revision CAS.
func TestModelDefaultsHTTPRoundTrip(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "defaults.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer func() { _ = db.Close() }()
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	store, err := logicalmodelstore.New(logicalmodelstore.Deps{DB: handle})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	var seq int64
	newID := func() (string, error) {
		seq++
		return fmt.Sprintf("00000000-0000-7000-8000-%012d", seq), nil
	}
	module, err := logicalmodel.New(logicalmodelapi.Deps{
		Store: store, Audit: defaultsTestAudit{}, Channels: defaultsTestChannels{},
		Now: func() time.Time { return now }, NewID: newID,
		DefaultStore: store, ValidateModel: logicalModelDefaultValidator(store),
	})
	if err != nil {
		t.Fatal(err)
	}
	image, err := module.CreateModel(ctx, "admin", logicalmodelapi.LogicalModel{
		Code: "image-default", Name: "Image Default", Capability: "image", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	userID := "user-1"
	h, err := logicalsurface.New(logicalsurface.Deps{
		Directory: module, Admin: module, Groups: module,
		Authorize: func(context.Context, *http.Request) (string, error) { return "admin", nil },
		Defaults:  module.Defaults(),
		Principal: func(*http.Request) (string, error) { return userID, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	resolve := func(rec *httptest.ResponseRecorder) struct {
		ModelID  string `json:"model_id"`
		Scope    string `json:"scope"`
		Found    bool   `json:"found"`
		Revision int64  `json:"revision"`
	} {
		var out struct {
			ModelID  string `json:"model_id"`
			Scope    string `json:"scope"`
			Found    bool   `json:"found"`
			Revision int64  `json:"revision"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode resolve: %v (%s)", err, rec.Body.String())
		}
		return out
	}

	// A user write never carries a scope: the surface forces the principal's
	// user scope and a client-supplied scope is not accepted by the input DTO.
	rec := do(http.MethodPut, "/api/model-defaults",
		`{"capability":"image","model_id":"`+image.ID+`","expected_revision":0}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("user put status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodGet, "/api/model-defaults?capability=image", "")
	got := resolve(rec)
	if rec.Code != http.StatusOK || !got.Found || got.Scope != logicalmodelapi.ScopeUser || got.ModelID != image.ID {
		t.Fatalf("user resolve status=%d dto=%+v body=%s", rec.Code, got, rec.Body.String())
	}
	// The resolve wire carries the stored CAS watermark, so a client can write
	// again after a reload instead of colliding at revision 0.
	if got.Revision != 1 {
		t.Fatalf("user resolve revision=%d want 1 body=%s", got.Revision, rec.Body.String())
	}

	// An admin writes the system fallback; a user with no row resolves to system.
	rec = do(http.MethodPut, "/admin/model-defaults",
		`{"scope":"system","scope_id":"","capability":"image","model_id":"`+image.ID+`","expected_revision":0}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("system put status=%d body=%s", rec.Code, rec.Body.String())
	}
	userID = "user-without-row"
	rec = do(http.MethodGet, "/api/model-defaults?capability=image", "")
	got = resolve(rec)
	if rec.Code != http.StatusOK || !got.Found || got.Scope != logicalmodelapi.ScopeSystem || got.ModelID != image.ID {
		t.Fatalf("system fallback status=%d dto=%+v body=%s", rec.Code, got, rec.Body.String())
	}
	rec = do(http.MethodGet, "/admin/model-defaults?scope=system&scope_id=", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"model_id":"`+image.ID+`"`) {
		t.Fatalf("admin list status=%d body=%s", rec.Code, rec.Body.String())
	}

	// An invalid model is rejected with 400 and leaves no row behind.
	userID = "user-invalid"
	rec = do(http.MethodPut, "/api/model-defaults",
		`{"capability":"image","model_id":"ghost","expected_revision":0}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid model status=%d body=%s", rec.Code, rec.Body.String())
	}
	_, found, err := module.Defaults().Get(ctx, logicalmodelapi.ScopeUser, "user-invalid", "image")
	if err != nil || found {
		t.Fatalf("invalid write persisted: found=%v err=%v", found, err)
	}

	// A stale expected_revision loses the CAS and returns 409.
	userID = "user-conflict"
	put := `{"capability":"image","model_id":"` + image.ID + `","expected_revision":0}`
	if rec = do(http.MethodPut, "/api/model-defaults", put); rec.Code != http.StatusOK {
		t.Fatalf("first put status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec = do(http.MethodPut, "/api/model-defaults", put); rec.Code != http.StatusConflict {
		t.Fatalf("conflict status=%d body=%s", rec.Code, rec.Body.String())
	}

	// An unset default resolves with found=false and no error.
	userID = "user-unset"
	rec = do(http.MethodGet, "/api/model-defaults?capability=video", "")
	got = resolve(rec)
	if rec.Code != http.StatusOK || got.Found || got.ModelID != "" {
		t.Fatalf("unset resolve status=%d dto=%+v body=%s", rec.Code, got, rec.Body.String())
	}
}
