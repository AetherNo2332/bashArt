package assembly

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	audit "bashart/backend/capability/audit"
	auditapi "bashart/backend/capability/audit/api"
	auditstore "bashart/backend/capability/audit/store"
	logicalmodel "bashart/backend/capability/logicalmodel"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	logicalmodelstore "bashart/backend/capability/logicalmodel/store"
	logicalsurface "bashart/backend/capability/logicalmodel/surface/http"
	"bashart/backend/foundation/redact"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

type failingTxAudit struct {
	sawTx bool
	err   error
}

func (f *failingTxAudit) Record(context.Context, string, string, string, string, string, map[string]string) error {
	return nil
}

func (f *failingTxAudit) RecordTx(_ context.Context, txn tx.Tx, _, _, _, _, _ string, _ map[string]string) error {
	f.sawTx = txn != nil
	return f.err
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
	auditStore, err := auditstore.New(auditstore.Deps{DB: handle})
	if err != nil {
		t.Fatal(err)
	}
	auditMod, err := audit.New(auditapi.Deps{Journal: auditStore, Now: func() time.Time { return now }, NewID: newID, Redact: redact.Scrub})
	if err != nil {
		t.Fatal(err)
	}
	module, err := logicalmodel.New(logicalmodelapi.Deps{
		Store: store, Audit: auditSink{recorder: auditMod}, Channels: defaultsTestChannels{},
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

	// Real SQLite audit rows landed in the same transaction as the 3 successful writes.
	var auditCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_audit_events WHERE action = 'defaultmodels.set'`).Scan(&auditCount); err != nil {
		t.Fatalf("count defaultmodels audit rows: %v", err)
	}
	if auditCount != 3 {
		t.Fatalf("defaultmodels.set audit count=%d want 3", auditCount)
	}
}

// TestModelDefaultsAuditFailureRollsBack proves that Set passes the live tx.Tx
// to Audit.RecordTx and rolls back the model_defaults write when audit fails.
func TestModelDefaultsAuditFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "defaults-rollback.db"))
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
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	var seq int64
	newID := func() (string, error) {
		seq++
		return fmt.Sprintf("00000000-0000-7000-8000-%012d", seq), nil
	}
	auditDouble := &failingTxAudit{err: errors.New("audit down")}
	module, err := logicalmodel.New(logicalmodelapi.Deps{
		Store: store, Audit: auditDouble, Channels: defaultsTestChannels{},
		Now: func() time.Time { return now }, NewID: newID,
		DefaultStore: store, ValidateModel: logicalModelDefaultValidator(store),
	})
	if err != nil {
		t.Fatal(err)
	}
	textModel, err := module.CreateModel(ctx, "admin", logicalmodelapi.LogicalModel{
		Code: "text-default", Name: "Text Default", Capability: "text", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Defaults().Set(ctx, "admin", logicalmodelapi.ScopeSystem, "", "text", textModel.ID, 0); err == nil {
		t.Fatal("expected audit failure to fail Set")
	}
	if !auditDouble.sawTx {
		t.Fatal("expected RecordTx to receive a non-nil tx.Tx")
	}
	_, found, err := module.Defaults().Get(ctx, logicalmodelapi.ScopeSystem, "", "text")
	if err != nil || found {
		t.Fatalf("expected model_defaults write to roll back, found=%v err=%v", found, err)
	}
}
