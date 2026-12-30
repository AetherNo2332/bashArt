package assembly_test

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
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/foundation/outbound"
	"bashart/backend/migrations"
)

type storageAdminGraph struct {
	graph *assembly.Workbench
	admin identityapi.Session
	user  identityapi.Session
}

// newStorageAdminGraph builds the real composition root over SQLite, wiring an
// in-memory active backend through the same ActiveStorageBuilder seam the
// process shell supplies, so the admin save → snapshot reconcile and draft
// probe ride the real HTTP surface.
func newStorageAdminGraph(t *testing.T) *storageAdminGraph {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "storage-admin.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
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
	graph, err := assembly.BuildWorkbench(assembly.WorkbenchDeps{
		Slice1: assembly.Slice1Deps{
			DB:         db,
			SQLDialect: "sqlite",
			KV:         newMemKV(),
			Now:        func() time.Time { return now },
			NewID:      slice2ASeqIDs(),
			CredentialKey: bytes.Repeat([]byte("k"), 32),
			Assets: assembly.AssetsDeps{
				Objects: objects,
				Local:   objects,
				SealKey: bytes.Repeat([]byte("s"), 32),
				ActiveStorageBuilder: func(_ assembly.PlatformStorageRuntime, _ assembly.StorageTuning) (assembly.Objects, assembly.Local, error) {
					return objects, objects, nil
				},
				LocationDriverBuilder: func(_ assembly.PlacementDriverConfig, _ assembly.StorageTuning) (assembly.Objects, error) {
					return objects, nil
				},
			},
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
	})
	if err != nil {
		t.Fatalf("BuildWorkbench: %v", err)
	}
	admin, err := graph.Slice1.Identity.Register(ctx, "root", "root@example.com", "root-password-1", "Root")
	if err != nil {
		t.Fatalf("register first administrator: %v", err)
	}
	user, err := graph.Slice1.Identity.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice")
	if err != nil {
		t.Fatalf("register plain account: %v", err)
	}
	return &storageAdminGraph{graph: graph, admin: admin, user: user}
}

func (g *storageAdminGraph) do(t *testing.T, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	g.graph.Routes.ServeHTTP(rec, req)
	return rec
}

func (g *storageAdminGraph) request(method, target, body string, account *identityapi.Session) *http.Request {
	return cookieRequest(method, target, body, account)
}

const s3StorageWire = `{
	"driver":"s3",
	"bucket":"media-bucket",
	"endpoint":"https://s3.example.com",
	"region":"us-east-1",
	"public_base_url":"https://pub.example.com",
	"access_key_id":"AKID-example",
	"access_key_secret":"plain-s3-secret"
}`

func TestStorageAdmin_AuthSplit(t *testing.T) {
	g := newStorageAdminGraph(t)

	// Anonymous: no resolvable session -> 401.
	rec := g.do(t, g.request(http.MethodGet, "/admin/settings/storage", "", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous GET status=%d body=%s", rec.Code, rec.Body)
	}
	// Authenticated but non-admin: -> 403.
	rec = g.do(t, g.request(http.MethodGet, "/admin/settings/storage", "", &g.user))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin GET status=%d body=%s", rec.Code, rec.Body)
	}
	// Admin: masked projection.
	rec = g.do(t, g.request(http.MethodGet, "/admin/settings/storage", "", &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin GET status=%d body=%s", rec.Code, rec.Body)
	}
}

func TestStorageAdmin_PUTSavesAndActivatesPlatformSnapshot(t *testing.T) {
	g := newStorageAdminGraph(t)

	rec := g.do(t, g.request(http.MethodPut, "/admin/settings/storage", s3StorageWire, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status=%d body=%s", rec.Code, rec.Body)
	}
	var masked struct {
		Bucket             string `json:"bucket"`
		HasAccessKeySecret bool   `json:"has_access_key_secret"`
		Revision           int64  `json:"revision"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &masked); err != nil {
		t.Fatalf("decode masked: %v", err)
	}
	if masked.Bucket != "media-bucket" || !masked.HasAccessKeySecret || masked.Revision != 1 {
		t.Fatalf("masked = %+v", masked)
	}
	if strings.Contains(rec.Body.String(), "plain-s3-secret") {
		t.Fatalf("PUT response leaks plaintext secret: %s", rec.Body)
	}

	// The persisted platform configuration is mirrored onto one active platform
	// placement snapshot by the reconcile callback.
	ctx := context.Background()
	snap, ok, err := g.graph.Slice1.Assets.ActivePlatformSnapshot(ctx)
	if err != nil || !ok {
		t.Fatalf("active snapshot: ok=%v err=%v", ok, err)
	}
	if snap.Bucket != "media-bucket" || snap.Provider != "s3" {
		t.Fatalf("snapshot = %+v", snap)
	}

	// A second save with a blank secret keeps the stored credential; the old
	// snapshot row is retained inactive rather than deleted.
	blankWire := strings.Replace(s3StorageWire, `"access_key_secret":"plain-s3-secret"`, `"access_key_secret":""`, 1)
	blankWire = strings.Replace(blankWire, `"access_key_id":"AKID-example"`, `"access_key_id":""`, 1)
	rec = g.do(t, g.request(http.MethodPut, "/admin/settings/storage?expected_revision=1", blankWire, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("second PUT status=%d body=%s", rec.Code, rec.Body)
	}
	runtime, ok, err := g.graph.Slice1.Policy.GetPlatformStorageConfig(ctx)
	if err != nil || !ok {
		t.Fatalf("runtime: ok=%v err=%v", ok, err)
	}
	if runtime.AccessKeySecretPlain != "plain-s3-secret" {
		t.Fatalf("stored secret was not kept: %q", runtime.AccessKeySecretPlain)
	}
}

func TestStorageAdmin_PUTRejectsUnknownFieldAndConflict(t *testing.T) {
	g := newStorageAdminGraph(t)

	// Unknown field: strict decoding rejects the body.
	body := strings.Replace(s3StorageWire, `"region":"us-east-1"`, `"region":"us-east-1","surprise":true`, 1)
	rec := g.do(t, g.request(http.MethodPut, "/admin/settings/storage", body, &g.admin))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status=%d body=%s", rec.Code, rec.Body)
	}

	// Seed a row, then a stale revision conflicts.
	rec = g.do(t, g.request(http.MethodPut, "/admin/settings/storage", s3StorageWire, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("seed PUT status=%d body=%s", rec.Code, rec.Body)
	}
	stale := strings.Replace(s3StorageWire, `"bucket":"media-bucket"`, `"bucket":"other-bucket"`, 1)
	rec = g.do(t, g.request(http.MethodPut, "/admin/settings/storage?expected_revision=99", stale, &g.admin))
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflict status=%d body=%s", rec.Code, rec.Body)
	}
}

func TestStorageAdmin_TESTSuccessRecordsDigest(t *testing.T) {
	g := newStorageAdminGraph(t)

	rec := g.do(t, g.request(http.MethodPut, "/admin/settings/storage", s3StorageWire, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status=%d body=%s", rec.Code, rec.Body)
	}

	// Probe the draft over the temporary in-memory backend; a blank secret keeps
	// the stored sealed credential for the round-trip.
	blankWire := strings.Replace(s3StorageWire, `"access_key_secret":"plain-s3-secret"`, `"access_key_secret":""`, 1)
	blankWire = strings.Replace(blankWire, `"access_key_id":"AKID-example"`, `"access_key_id":""`, 1)
	rec = g.do(t, g.request(http.MethodPost, "/admin/settings/storage/test", blankWire, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST test status=%d body=%s", rec.Code, rec.Body)
	}
	var verdict struct {
		OK       bool   `json:"ok"`
		Reason   string `json:"reason"`
		Digest   string `json:"digest"`
		Bytes    int64  `json:"bytes"`
		TestedAt string `json:"tested_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &verdict); err != nil {
		t.Fatalf("decode verdict: %v", err)
	}
	if !verdict.OK || verdict.Digest == "" || verdict.Bytes == 0 || verdict.TestedAt == "" {
		t.Fatalf("verdict = %+v", verdict)
	}

	masked, err := g.graph.Slice1.Policy.MaskedPlatformStorageConfig(context.Background())
	if err != nil {
		t.Fatalf("masked: %v", err)
	}
	if masked.TestedDigest != verdict.Digest || masked.TestedAt == "" {
		t.Fatalf("recorded digest/at not persisted: %+v", masked)
	}
}

func TestStorageAdmin_TESTLocalBackendSkipped(t *testing.T) {
	g := newStorageAdminGraph(t)

	rec := g.do(t, g.request(http.MethodPost, "/admin/settings/storage/test",
		`{"driver":"local","public_base_url":"https://pub.example.com"}`, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST test local status=%d body=%s", rec.Code, rec.Body)
	}
	var verdict struct {
		OK     bool   `json:"ok"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &verdict); err != nil {
		t.Fatalf("decode verdict: %v", err)
	}
	if verdict.OK || verdict.Reason != "skipped" {
		t.Fatalf("verdict = %+v", verdict)
	}
	masked, err := g.graph.Slice1.Policy.MaskedPlatformStorageConfig(context.Background())
	if err != nil {
		t.Fatalf("masked: %v", err)
	}
	if masked.TestedDigest != "" {
		t.Fatalf("skipped probe recorded a digest: %+v", masked)
	}
}
