package assembly_test

// Real-database HTTP tests for the assets surface. Every request goes through
// the real ServeMux built by BuildSlice1: the real identity session boundary,
// the real assets store backed by a migrated SQLite file, the real assets
// module, the real write guard and the real HTTP surface. The tasks cover the
// assets HTTP acceptance behaviours: anonymous 401, owner-scoped
// reads/deletes/binds, over-quota writes that leave no rows, DELETE after the
// grace window, chunk completeness and retransmission, ?d= token decoding and
// catalog ownership.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/assets"
	assetsapi "bashart/backend/capability/assets/api"
	identityapi "bashart/backend/capability/identity/api"
	storagequotaapi "bashart/backend/capability/storagequota/api"
)

// ------------------------------------------------------------ wire envelopes

type assetsReservationBody struct {
	Reservation assetsapi.Reservation `json:"reservation"`
}

type assetsSessionBody struct {
	Session assetsapi.ChunkState `json:"session"`
}

type assetsFolderBody struct {
	Folder assetsapi.AssetFolder `json:"folder"`
}

type assetsAssetBody struct {
	Asset assetsapi.Asset `json:"asset"`
}

type assetsVersionBody struct {
	Version assetsapi.AssetVersion `json:"version"`
}

type assetsRepresentationBody struct {
	Representation assetsapi.AssetRepresentation `json:"representation"`
}

type assetsProbeBody struct {
	Probe assetsapi.ProbeInfo `json:"probe"`
}

func decodeAssetsBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	return out
}

// ------------------------------------------------------------ call helpers

func (g *assetsSurfaceGraph) jsonCall(method, target string, session *identityapi.Session, body any) *httptest.ResponseRecorder {
	g.t.Helper()
	var raw string
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			g.t.Fatalf("marshal request: %v", err)
		}
		raw = string(data)
	}
	return g.do(method, target, session, raw)
}

func (g *assetsSurfaceGraph) chunkCall(session *identityapi.Session, uploadKey string, index int, total int64, data []byte) *httptest.ResponseRecorder {
	g.t.Helper()
	target := "/assets/uploads/chunk?upload_key=" + url.QueryEscape(uploadKey) +
		"&index=" + strconv.Itoa(index) +
		"&total_size=" + strconv.FormatInt(total, 10)
	return g.do(http.MethodPost, target, session, string(data))
}

// issueGrant issues one permanent admin grant through the real admin endpoint
// and returns the recorded ledger row.
func (g *assetsSurfaceGraph) issueGrant(admin *identityapi.Session, userID string, bytes int64) grantWire {
	g.t.Helper()
	rec := g.jsonCall(http.MethodPost, "/storage-quota/admin/users/"+url.QueryEscape(userID)+"/storage-grants", admin,
		map[string]any{"bytes": bytes, "duration_days": 0})
	assetsExpectStatus(g.t, rec, http.StatusCreated)
	return decodeAssetsBody[grantWire](g.t, rec)
}

// seedOverLimit inserts a states row already over the finite base with the grace
// clock backdated by backdate, bypassing admission to pre-seed the over-limit
// state the admission tests verify against.
func (g *assetsSurfaceGraph) seedOverLimit(userID string, used int64, backdate time.Duration) {
	g.t.Helper()
	ts := g.now.Add(-backdate).UTC().Format("2006-01-02T15:04:05.000000000Z07:00")
	if _, err := g.db.ExecContext(context.Background(),
		`INSERT INTO user_storage_states (user_id, used_bytes, over_limit_since, updated_at)
		  VALUES (?, ?, ?, ?)
		  ON CONFLICT(user_id) DO UPDATE SET
		    used_bytes = excluded.used_bytes,
		    over_limit_since = excluded.over_limit_since,
		    updated_at = excluded.updated_at`,
		userID, used, ts, ts); err != nil {
		g.t.Fatalf("seed over-limit state: %v", err)
	}
}

func (g *assetsSurfaceGraph) register(session *identityapi.Session, uploadKey string, size int64, kind string) assetsapi.Resource {
	g.t.Helper()
	rec := g.jsonCall(http.MethodPost, "/assets/register", session, map[string]any{
		"upload_key": uploadKey,
		"total_size": size,
		"kind":       kind,
	})
	assetsExpectStatus(g.t, rec, http.StatusCreated)
	return decodeAssetsBody[assetsResourceBody](g.t, rec).Resource
}

func (g *assetsSurfaceGraph) quota(session *identityapi.Session) quotaWire {
	g.t.Helper()
	rec := g.jsonCall(http.MethodGet, "/storage-quota/status", session, nil)
	assetsExpectStatus(g.t, rec, http.StatusOK)
	return decodeAssetsBody[quotaWire](g.t, rec)
}

func (g *assetsSurfaceGraph) createFolder(session *identityapi.Session, parentID, name string) assetsapi.AssetFolder {
	g.t.Helper()
	rec := g.jsonCall(http.MethodPost, "/assets/catalog/folders", session, map[string]any{
		"parent_id": parentID,
		"name":      name,
	})
	assetsExpectStatus(g.t, rec, http.StatusCreated)
	return decodeAssetsBody[assetsFolderBody](g.t, rec).Folder
}

func (g *assetsSurfaceGraph) createAsset(session *identityapi.Session, folderID, name, kind string) assetsapi.Asset {
	g.t.Helper()
	rec := g.jsonCall(http.MethodPost, "/assets/catalog/assets", session, map[string]any{
		"folder_id": folderID,
		"name":      name,
		"kind":      kind,
	})
	assetsExpectStatus(g.t, rec, http.StatusCreated)
	return decodeAssetsBody[assetsAssetBody](g.t, rec).Asset
}

func (g *assetsSurfaceGraph) addVersion(session *identityapi.Session, assetID, resourceID string) assetsapi.AssetVersion {
	g.t.Helper()
	rec := g.jsonCall(http.MethodPost, "/assets/catalog/assets/"+assetID+"/versions", session, map[string]any{
		"resource_id": resourceID,
	})
	assetsExpectStatus(g.t, rec, http.StatusCreated)
	return decodeAssetsBody[assetsVersionBody](g.t, rec).Version
}

func (g *assetsSurfaceGraph) pinVersion(session *identityapi.Session, assetID string, version int) assetsapi.AssetVersion {
	g.t.Helper()
	rec := g.jsonCall(http.MethodGet, fmt.Sprintf("/assets/catalog/assets/%s/versions/%d", assetID, version), session, nil)
	assetsExpectStatus(g.t, rec, http.StatusOK)
	return decodeAssetsBody[assetsVersionBody](g.t, rec).Version
}

func (g *assetsSurfaceGraph) resolveURL(session *identityapi.Session, resourceID, mode string) assetsapi.ResolvedURL {
	g.t.Helper()
	target := "/assets/resolve?resource_id=" + url.QueryEscape(resourceID)
	if mode != "" {
		target += "&mode=" + url.QueryEscape(mode)
	}
	rec := g.jsonCall(http.MethodGet, target, session, nil)
	assetsExpectStatus(g.t, rec, http.StatusOK)
	return decodeAssetsBody[assetsapi.ResolvedURL](g.t, rec)
}

func (g *assetsSurfaceGraph) decodeToken(session *identityapi.Session, token string) assetsDescriptor {
	g.t.Helper()
	rec := g.jsonCall(http.MethodGet, "/assets/resolve?d="+url.QueryEscape(token), session, nil)
	assetsExpectStatus(g.t, rec, http.StatusOK)
	return decodeAssetsBody[assetsDescriptorBody](g.t, rec).Descriptor
}

func tokenFromURL(t *testing.T, raw string) string {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse resolved url %q: %v", raw, err)
	}
	token := parsed.Query().Get("d")
	if token == "" {
		t.Fatalf("resolved url %q carries no d token", raw)
	}
	return token
}

// configureStorage writes the system storage setting through the real admin
// settings surface so signed URL resolution has a bucket to point at.
func (g *assetsSurfaceGraph) configureStorage(t *testing.T) {
	t.Helper()
	rec := g.do(http.MethodPut, "/admin/settings/storage.system", &g.admin,
		`{"bucket":"assets","endpoint":"https://oss.example.test","cdn_base_url":"https://cdn.example.test"}`)
	assetsExpectStatus(t, rec, http.StatusOK)
}

// ============================================================================
// anonymous 401 / auth-first
// ============================================================================

func TestAssetsHTTP_RequiresAuth(t *testing.T) {
	g := newAssetsSurfaceGraph(t)

	anonymous := []struct {
		name       string
		method     string
		target     string
		body       string
		anonStatus int
		anonCode   string
		adminCode  string
	}{
		{"quota read", http.MethodGet, "/storage-quota/status", "", http.StatusUnauthorized, "storagequota.unauthenticated", ""},
		{"resolve issue", http.MethodGet, "/assets/resolve?resource_id=r1&mode=file", "", http.StatusUnauthorized, "assets.unauthenticated", ""},
		{"resolve decode", http.MethodGet, "/assets/resolve?d=not-a-token", "", http.StatusUnauthorized, "assets.unauthenticated", ""},
		{"catalog asset read", http.MethodGet, "/assets/catalog/assets/a1", "", http.StatusUnauthorized, "assets.unauthenticated", ""},
		{"catalog version pin", http.MethodGet, "/assets/catalog/assets/a1/versions/1", "", http.StatusUnauthorized, "assets.unauthenticated", ""},
		{"reserve upload", http.MethodPost, "/assets/uploads/reserve", `{"upload_key":"k1","total_size":10}`, http.StatusUnauthorized, "assets.unauthenticated", ""},
		{"chunk upload", http.MethodPost, "/assets/uploads/chunk?upload_key=k1&index=0&total_size=10", "0123456789", http.StatusUnauthorized, "assets.unauthenticated", ""},
		{"complete upload", http.MethodPost, "/assets/uploads/complete", `{"upload_key":"k1","total_size":10}`, http.StatusUnauthorized, "assets.unauthenticated", ""},
		{"register resource", http.MethodPost, "/assets/register", `{"upload_key":"k1","total_size":10}`, http.StatusUnauthorized, "assets.unauthenticated", ""},
		{"probe media", http.MethodPost, "/assets/probe", "not media", http.StatusUnauthorized, "assets.unauthenticated", ""},
		{"release upload", http.MethodDelete, "/assets/uploads/k1", "", http.StatusUnauthorized, "assets.unauthenticated", ""},
		{"delete resource", http.MethodDelete, "/assets/resources/r1", "", http.StatusUnauthorized, "assets.unauthenticated", ""},
		{"create folder", http.MethodPost, "/assets/catalog/folders", `{"name":"f"}`, http.StatusUnauthorized, "assets.unauthenticated", ""},
		{"create asset", http.MethodPost, "/assets/catalog/assets", `{"name":"a"}`, http.StatusUnauthorized, "assets.unauthenticated", ""},
		{"add version", http.MethodPost, "/assets/catalog/assets/a1/versions", `{"resource_id":"r1"}`, http.StatusUnauthorized, "assets.unauthenticated", ""},
		{"add representation", http.MethodPost, "/assets/catalog/versions/v1/representations", `{"kind":"thumbnail","resource_id":"r1"}`, http.StatusUnauthorized, "assets.unauthenticated", ""},
		// The storagequota admin axis authenticates before authorizing:
		// anonymous callers get 401 and a signed-in non-administrator gets 403.
		{"admin overview", http.MethodGet, "/storage-quota/admin/users/u1/storage", "", http.StatusUnauthorized, "storagequota.unauthenticated", "storagequota.forbidden"},
		{"admin issue grant", http.MethodPost, "/storage-quota/admin/users/u1/storage-grants", `{"bytes":1}`, http.StatusUnauthorized, "storagequota.unauthenticated", "storagequota.forbidden"},
		{"admin deletion retry", http.MethodPost, "/assets/admin/deletions/retry", "", http.StatusUnauthorized, "assets.unauthenticated", "assets.forbidden"},
		{"admin offload drain", http.MethodPost, "/assets/admin/offload/drain", "", http.StatusUnauthorized, "assets.unauthenticated", "assets.forbidden"},
		{"admin probe backfill", http.MethodPost, "/assets/admin/probe/backfill", "", http.StatusUnauthorized, "assets.unauthenticated", "assets.forbidden"},
		// The legacy shape from the old guard test: an unauthenticated write on
		// an unknown path is still refused by the guard with 401.
		{"legacy write shape", http.MethodPost, "/assets/upload", "", http.StatusUnauthorized, "assets.unauthenticated", ""},
	}
	for _, tc := range anonymous {
		t.Run(tc.name, func(t *testing.T) {
			rec := g.do(tc.method, tc.target, nil, tc.body)
			assetsExpectError(t, rec, tc.anonStatus, tc.anonCode)
		})
	}

	// An authenticated non-administrator is refused (403) on the admin routes.
	for _, tc := range anonymous[16:21] {
		t.Run("non-admin "+tc.name, func(t *testing.T) {
			rec := g.do(tc.method, tc.target, &g.bob, tc.body)
			assetsExpectError(t, rec, http.StatusForbidden, tc.adminCode)
		})
	}

	// Reads that match no API route stay 404, both anonymous and authenticated;
	// a real read route is never 404 for an anonymous caller (it is 401 above).
	for _, tc := range []struct {
		name    string
		target  string
		session *identityapi.Session
	}{
		{"anonymous unknown read", "/assets/upload", nil},
		{"anonymous unknown route", "/assets/nope", nil},
		{"authenticated unknown route", "/assets/nope", &g.alice},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := g.do(http.MethodGet, tc.target, tc.session, "")
			assetsExpectStatus(t, rec, http.StatusNotFound)
		})
	}

	// The authenticated caller reads its own quota through the mounted route.
	if got := g.quota(&g.alice); got.UserID != g.alice.UserID || got.UsedBytes != 0 {
		t.Fatalf("alice quota = %+v", got)
	}

	// Auth-first means nothing was written before the 401/403 was returned.
	if got := g.scalar(`SELECT COUNT(*) FROM resources`); got != 0 {
		t.Fatalf("resources after anonymous requests = %d, want 0", got)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM upload_reservations`); got != 0 {
		t.Fatalf("reservations after anonymous requests = %d, want 0", got)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM chunk_upload_sessions`); got != 0 {
		t.Fatalf("chunk sessions after anonymous requests = %d, want 0", got)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM user_storage_grants`); got != 0 {
		t.Fatalf("grants after anonymous/non-admin requests = %d, want 0", got)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM assets`); got != 0 {
		t.Fatalf("assets after anonymous requests = %d, want 0", got)
	}
	if got := g.objectCount(); got != 0 {
		t.Fatalf("objects after anonymous requests = %d, want 0", got)
	}
}

// ============================================================================
// owner scoping: a caller only reads, deletes or binds its own resources
// ============================================================================

func TestAssetsHTTP_OwnerScoped(t *testing.T) {
	g := newAssetsSurfaceGraph(t)
	g.configureStorage(t)
	aliceResource := g.register(&g.alice, "alice-photo", 10, "image")
	bobResource := g.register(&g.bob, "bob-photo", 10, "image")

	// Quota is self-scoped: each caller reads only its own 10 bytes. The status
	// endpoint resolves the caller itself; there is no user_id query to name
	// another account.
	if got := g.quota(&g.alice); got.UsedBytes != 10 || got.UserID != g.alice.UserID {
		t.Fatalf("alice quota = %+v", got)
	}
	if got := g.quota(&g.bob); got.UsedBytes != 10 || got.UserID != g.bob.UserID {
		t.Fatalf("bob quota = %+v", got)
	}

	// Resolve is owner scoped: bob cannot mint a URL for alice's resource.
	assetsExpectError(t, g.jsonCall(http.MethodGet, "/assets/resolve?resource_id="+url.QueryEscape(aliceResource.ID)+"&mode=file", &g.bob, nil),
		http.StatusNotFound, "assets.not_found")

	// Alice's own URL carries a sealed ?d= token; bob cannot decode it either.
	resolved := g.resolveURL(&g.alice, aliceResource.ID, "file")
	token := tokenFromURL(t, resolved.URL)
	if got := g.decodeToken(&g.alice, token); got.ResourceID != aliceResource.ID || got.UserID != g.alice.UserID {
		t.Fatalf("decoded descriptor = %+v", got)
	}
	assetsExpectError(t, g.jsonCall(http.MethodGet, "/assets/resolve?d="+url.QueryEscape(token), &g.bob, nil),
		http.StatusNotFound, "assets.not_found")

	// Catalog reads/writes are owner scoped.
	folder := g.createFolder(&g.alice, "", "alice-folder")
	asset := g.createAsset(&g.alice, folder.ID, "alice-asset", "image")
	version := g.addVersion(&g.alice, asset.ID, aliceResource.ID)
	bobAsset := g.createAsset(&g.bob, "", "bob-asset", "image")
	beforeVersions := g.scalar(`SELECT COUNT(*) FROM asset_versions`)

	assetsExpectError(t, g.jsonCall(http.MethodGet, "/assets/catalog/assets/"+asset.ID, &g.bob, nil),
		http.StatusNotFound, "assets.not_found")
	assetsExpectError(t, g.jsonCall(http.MethodGet, fmt.Sprintf("/assets/catalog/assets/%s/versions/%d", asset.ID, version.Version), &g.bob, nil),
		http.StatusNotFound, "assets.not_found")
	// bob cannot add a version to alice's asset (neither with his resource nor hers).
	assetsExpectError(t, g.jsonCall(http.MethodPost, "/assets/catalog/assets/"+asset.ID+"/versions", &g.bob,
		map[string]any{"resource_id": bobResource.ID}), http.StatusNotFound, "assets.not_found")
	assetsExpectError(t, g.jsonCall(http.MethodPost, "/assets/catalog/assets/"+asset.ID+"/versions", &g.bob,
		map[string]any{"resource_id": aliceResource.ID}), http.StatusNotFound, "assets.not_found")
	// bob cannot bind alice's resource into his own asset.
	assetsExpectError(t, g.jsonCall(http.MethodPost, "/assets/catalog/assets/"+bobAsset.ID+"/versions", &g.bob,
		map[string]any{"resource_id": aliceResource.ID}), http.StatusNotFound, "assets.not_found")
	// bob cannot attach a representation to alice's version.
	assetsExpectError(t, g.jsonCall(http.MethodPost, "/assets/catalog/versions/"+version.ID+"/representations", &g.bob,
		map[string]any{"kind": "thumbnail", "resource_id": bobResource.ID}), http.StatusNotFound, "assets.not_found")
	// bob cannot place an asset in alice's folder or build a folder under it.
	assetsExpectError(t, g.jsonCall(http.MethodPost, "/assets/catalog/assets", &g.bob,
		map[string]any{"folder_id": folder.ID, "name": "steal"}), http.StatusNotFound, "assets.not_found")
	assetsExpectError(t, g.jsonCall(http.MethodPost, "/assets/catalog/folders", &g.bob,
		map[string]any{"parent_id": folder.ID, "name": "steal"}), http.StatusNotFound, "assets.not_found")

	if got := g.scalar(`SELECT COUNT(*) FROM asset_versions`); got != beforeVersions {
		t.Fatalf("versions after foreign bind attempts = %d, want %d", got, beforeVersions)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM asset_representations`); got != 0 {
		t.Fatalf("representations after foreign bind attempts = %d, want 0", got)
	}

	// bob cannot delete alice's resource: the delete is a 404 and the resource,
	// the bytes and alice's used counter are untouched.
	assetsExpectError(t, g.do(http.MethodDelete, "/assets/resources/"+url.QueryEscape(aliceResource.ID), &g.bob, ""),
		http.StatusNotFound, "assets.not_found")
	if got := g.usedBytes(g.alice.UserID); got != 10 {
		t.Fatalf("alice used_bytes after foreign delete = %d, want 10", got)
	}
	if got := g.usedBytes(g.bob.UserID); got != 10 {
		t.Fatalf("bob used_bytes after foreign delete = %d, want 10", got)
	}
	if got := g.resolveURL(&g.alice, aliceResource.ID, "file"); got.URL == "" {
		t.Fatal("alice's resource disappeared after bob's delete attempt")
	}

	// The owner can delete her own resource; deletion reclaims used bytes.
	rec := g.do(http.MethodDelete, "/assets/resources/"+url.QueryEscape(bobResource.ID), &g.bob, "")
	assetsExpectStatus(t, rec, http.StatusOK)
	result := decodeAssetsBody[assetsDeleteBody](t, rec).Result
	if len(result.Deleted) != 1 || result.Deleted[0] != bobResource.ID {
		t.Fatalf("delete result = %+v", result)
	}
	if got := g.usedBytes(g.bob.UserID); got != 0 {
		t.Fatalf("bob used_bytes after own delete = %d, want 0", got)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM resources WHERE id = ?`, bobResource.ID); got != 0 {
		t.Fatalf("bob resource row survived delete: %d", got)
	}
}

// ============================================================================
// over-quota uploads write nothing
// ============================================================================

func TestAssetsHTTP_UploadOverQuotaWritesNothing(t *testing.T) {
	g := newAssetsSurfaceGraph(t)
	// The quota rule admits the first breach that starts the grace window; once
	// that window is over, writes are refused. Pre-seed the account over the finite
	// base with the grace clock already backdated past the seven-day window.
	seed := g.register(&g.alice, "seed-photo", 1000, "image")
	used := storagequotaapi.DefaultBaseBytes + 1000
	g.seedOverLimit(g.alice.UserID, used, storagequotaapi.StorageOverLimitGracePeriod+time.Minute)
	*g.now = g.now.Add(storagequotaapi.StorageOverLimitGracePeriod + time.Minute)
	// Seven days later the old sessions are past their lifetime.
	g.refreshSessions(t)
	if status := g.quota(&g.alice); !status.OverLimit || !status.GraceExpired || status.UsedBytes != used {
		t.Fatalf("quota before over-quota writes = %+v", status)
	}
	objectsBefore := g.objectCount()
	sessionsBefore := g.scalar(`SELECT COUNT(*) FROM chunk_upload_sessions`)
	reservationsBefore := g.scalar(`SELECT COUNT(*) FROM upload_reservations`)
	resourcesBefore := g.scalar(`SELECT COUNT(*) FROM resources`)

	// reserve: refused by the write guard before a reservation row exists.
	rec := g.jsonCall(http.MethodPost, "/assets/uploads/reserve", &g.alice,
		map[string]any{"upload_key": "over-reserve", "total_size": 100})
	assetsExpectError(t, rec, 507, "assets.over_limit")

	// register (direct): refused before the commit transaction, so there is no
	// resource row and no used_bytes increment.
	rec = g.jsonCall(http.MethodPost, "/assets/register", &g.alice,
		map[string]any{"upload_key": "over-direct", "total_size": 100, "kind": "image"})
	assetsExpectError(t, rec, 507, "assets.over_limit")

	// register (store): same refusal.
	rec = g.jsonCall(http.MethodPost, "/assets/register", &g.alice,
		map[string]any{"upload_key": "over-store", "total_size": 100, "kind": "image", "mode": "store"})
	assetsExpectError(t, rec, 507, "assets.over_limit")

	// chunk: refused before the session row or the part object exists.
	rec = g.chunkCall(&g.alice, "over-chunk", 0, 100, bytes.Repeat([]byte("x"), 100))
	assetsExpectError(t, rec, 507, "assets.over_limit")

	// Nothing was written: the seed resource is the only row, used_bytes is
	// unchanged and no reservation, session or object appeared.
	for _, check := range []struct {
		table string
		want  int64
	}{
		{"resources", resourcesBefore},
		{"upload_reservations", reservationsBefore},
		{"chunk_upload_sessions", sessionsBefore},
	} {
		if got := g.scalar("SELECT COUNT(*) FROM " + check.table); got != check.want {
			t.Fatalf("%s rows after over-quota uploads = %d, want %d", check.table, got, check.want)
		}
	}
	if got := g.scalar(`SELECT COUNT(*) FROM resources WHERE id = ?`, seed.ID); got != 1 {
		t.Fatalf("seed resource rows = %d, want 1", got)
	}
	if got := g.usedBytes(g.alice.UserID); got != used {
		t.Fatalf("alice used_bytes after over-quota uploads = %d, want unchanged %d", got, used)
	}
	if got := g.objectCount(); got != objectsBefore {
		t.Fatalf("stored objects after over-quota uploads = %d, want %d", got, objectsBefore)
	}
	if got := g.quota(&g.alice); got.UsedBytes != used || got.ReservedBytes != 0 {
		t.Fatalf("quota after over-quota uploads = %+v", got)
	}

	// A second, clean account shows the same rule one layer down: a single
	// request above the daily upload budget passes the status guard and is
	// refused by the capability's admission check, with no row written.
	rec = g.jsonCall(http.MethodPost, "/assets/uploads/reserve", &g.bob,
		map[string]any{"upload_key": "daily-over", "total_size": storagequotaapi.DailyUploadBudgetBytes + 1})
	assetsExpectError(t, rec, 507, "storagequota.daily_budget_exceeded")
	rec = g.jsonCall(http.MethodPost, "/assets/register", &g.bob,
		map[string]any{"upload_key": "daily-over-direct", "total_size": storagequotaapi.DailyUploadBudgetBytes + 1, "kind": "image"})
	assetsExpectError(t, rec, 507, "storagequota.daily_budget_exceeded")
	if got := g.scalar(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ?`, g.bob.UserID); got != 0 {
		t.Fatalf("bob reservation rows = %d, want 0", got)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, g.bob.UserID); got != 0 {
		t.Fatalf("bob resource rows = %d, want 0", got)
	}
	if got := g.usedBytes(g.bob.UserID); got != 0 {
		t.Fatalf("bob used_bytes = %d, want 0", got)
	}
}

// ============================================================================
// DELETE stays possible after the grace window; used bytes are reclaimed
// ============================================================================

func TestAssetsHTTP_DeleteAllowedWhenOverLimit(t *testing.T) {
	g := newAssetsSurfaceGraph(t)
	resource := g.register(&g.alice, "photo", 1000, "image")
	// Pre-seed the account over the finite base with the grace clock backdated.
	used := storagequotaapi.DefaultBaseBytes + 1000
	g.seedOverLimit(g.alice.UserID, used, storagequotaapi.StorageOverLimitGracePeriod+time.Minute)
	*g.now = g.now.Add(storagequotaapi.StorageOverLimitGracePeriod + time.Minute)
	g.refreshSessions(t)

	status := g.quota(&g.alice)
	if !status.OverLimit || !status.GraceExpired {
		t.Fatalf("quota = %+v, want over limit with expired grace", status)
	}

	// Byte-adding writes are refused by the guard before they reach the store.
	rec := g.jsonCall(http.MethodPost, "/assets/uploads/reserve", &g.alice,
		map[string]any{"upload_key": "blocked", "total_size": 10})
	assetsExpectError(t, rec, 507, "assets.over_limit")
	rec = g.chunkCall(&g.alice, "blocked-chunk", 0, 10, bytes.Repeat([]byte("x"), 10))
	assetsExpectError(t, rec, 507, "assets.over_limit")
	rec = g.jsonCall(http.MethodPost, "/assets/catalog/assets", &g.alice,
		map[string]any{"name": "blocked-asset"})
	assetsExpectError(t, rec, 507, "assets.over_limit")
	if got := g.scalar(`SELECT COUNT(*) FROM upload_reservations`); got != 0 {
		t.Fatalf("reservations written while over limit = %d, want 0", got)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM chunk_upload_sessions`); got != 0 {
		t.Fatalf("chunk sessions written while over limit = %d, want 0", got)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM assets`); got != 0 {
		t.Fatalf("assets written while over limit = %d, want 0", got)
	}

	// An administrator can still read the storage overview while the account is
	// over limit: the admin routes are not behind the write guard. The overview
	// projects usage/effective/base and the grant ledger, not the grace flags
	// (those stay on the self status read model).
	rec = g.do(http.MethodGet, "/storage-quota/admin/users/"+url.QueryEscape(g.alice.UserID)+"/storage", &g.admin, "")
	assetsExpectStatus(t, rec, http.StatusOK)
	if got := decodeAssetsBody[overviewWire](t, rec); got.UsedBytes != used {
		t.Fatalf("admin overview = %+v, want used bytes %d", got, used)
	}

	// DELETE is the guard's explicit exemption: the over-limit account can free
	// storage, the row and object go away and used_bytes is reclaimed.
	rec = g.do(http.MethodDelete, "/assets/resources/"+url.QueryEscape(resource.ID), &g.alice, "")
	assetsExpectStatus(t, rec, http.StatusOK)
	result := decodeAssetsBody[assetsDeleteBody](t, rec).Result
	if len(result.Deleted) != 1 || result.Deleted[0] != resource.ID {
		t.Fatalf("delete result = %+v", result)
	}
	if got := g.usedBytes(g.alice.UserID); got != storagequotaapi.DefaultBaseBytes {
		t.Fatalf("used_bytes after delete = %d, want the finite base %d", got, storagequotaapi.DefaultBaseBytes)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM resources WHERE id = ?`, resource.ID); got != 0 {
		t.Fatalf("resource row survived delete: %d", got)
	}
	if g.hasObject("objects/" + g.alice.UserID + "/photo") {
		t.Fatal("object bytes survived delete")
	}
	after := g.quota(&g.alice)
	if after.OverLimit || after.GraceExpired || after.UsedBytes != storagequotaapi.DefaultBaseBytes {
		t.Fatalf("quota after delete = %+v, want writable again", after)
	}

	// The account is writable again after the delete.
	rec = g.jsonCall(http.MethodPost, "/assets/uploads/reserve", &g.alice,
		map[string]any{"upload_key": "after-delete", "total_size": 10})
	assetsExpectStatus(t, rec, http.StatusCreated)
}

// ============================================================================
// chunk upload: completeness, retransmission, idempotent completion
// ============================================================================

func TestAssetsHTTP_ChunkComplete(t *testing.T) {
	g := newAssetsSurfaceGraph(t)
	const chunkSize = int64(8 << 20)
	const tailSize = 1000
	total := chunkSize + tailSize
	data0 := bytes.Repeat([]byte("A"), int(chunkSize))
	data1 := bytes.Repeat([]byte("B"), tailSize)

	// reserve first (201 + durable reservation row).
	rec := g.jsonCall(http.MethodPost, "/assets/uploads/reserve", &g.alice,
		map[string]any{"upload_key": "video-1", "total_size": total})
	assetsExpectStatus(t, rec, http.StatusCreated)
	reservation := decodeAssetsBody[assetsReservationBody](t, rec).Reservation
	if reservation.Size != total || reservation.UserID != g.alice.UserID || reservation.UploadKey != "video-1" || reservation.ID == "" {
		t.Fatalf("reservation = %+v", reservation)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM upload_reservations WHERE upload_key = ?`, "video-1"); got != 1 {
		t.Fatalf("reservation rows = %d, want 1", got)
	}
	if got := g.quota(&g.alice); got.ReservedBytes != total || got.UsedBytes != 0 {
		t.Fatalf("quota after reserve = %+v", got)
	}

	// A chunk outside the 8 MiB +- 64 KiB geometry is refused and opens no session.
	rec = g.chunkCall(&g.alice, "bad-geometry", 0, total, data0[:100])
	assetsExpectError(t, rec, http.StatusBadRequest, "assets.invalid_input")
	if got := g.scalar(`SELECT COUNT(*) FROM chunk_upload_sessions WHERE upload_key = ?`, "bad-geometry"); got != 0 {
		t.Fatalf("bad-geometry session rows = %d, want 0", got)
	}

	// Chunk 0 (a full 8 MiB part) opens the session and stores one part object.
	rec = g.chunkCall(&g.alice, "video-1", 0, total, data0)
	assetsExpectStatus(t, rec, http.StatusOK)
	state := decodeAssetsBody[assetsSessionBody](t, rec).Session
	if state.SessionID == "" || state.UploadKey != "video-1" || len(state.Parts) != 1 || state.Parts[0] != 0 {
		t.Fatalf("session after chunk 0 = %+v", state)
	}
	if state.ReceivedBytes != chunkSize || state.TotalSize != total {
		t.Fatalf("session bytes = %d of %d, want %d of %d", state.ReceivedBytes, state.TotalSize, chunkSize, total)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM chunk_upload_sessions WHERE upload_key = ?`, "video-1"); got != 1 {
		t.Fatalf("chunk session rows = %d, want 1", got)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM resources`); got != 0 {
		t.Fatalf("resources before completion = %d, want 0", got)
	}

	// Completing before every byte arrived is refused and leaves no resource.
	rec = g.jsonCall(http.MethodPost, "/assets/uploads/complete", &g.alice,
		map[string]any{"upload_key": "video-1", "total_size": total, "kind": "video"})
	assetsExpectError(t, rec, http.StatusBadRequest, "assets.invalid_input")
	if got := g.scalar(`SELECT COUNT(*) FROM resources`); got != 0 {
		t.Fatalf("resources after incomplete complete = %d, want 0", got)
	}
	if got := g.usedBytes(g.alice.UserID); got != 0 {
		t.Fatalf("used_bytes after incomplete complete = %d, want 0", got)
	}

	// Chunk 1 (the tail) raises received bytes to the total.
	rec = g.chunkCall(&g.alice, "video-1", 1, total, data1)
	assetsExpectStatus(t, rec, http.StatusOK)
	state = decodeAssetsBody[assetsSessionBody](t, rec).Session
	if len(state.Parts) != 2 || state.ReceivedBytes != total {
		t.Fatalf("session after chunk 1 = parts %v bytes %d, want [0 1] / %d", state.Parts, state.ReceivedBytes, total)
	}

	// Retransmitting chunk 1 with a shorter body replaces that part's length:
	// the received counter drops and completion refuses the short upload.
	rec = g.chunkCall(&g.alice, "video-1", 1, total, data1[:500])
	assetsExpectStatus(t, rec, http.StatusOK)
	state = decodeAssetsBody[assetsSessionBody](t, rec).Session
	if state.ReceivedBytes != chunkSize+500 {
		t.Fatalf("received bytes after short retransmit = %d, want %d", state.ReceivedBytes, chunkSize+500)
	}
	rec = g.jsonCall(http.MethodPost, "/assets/uploads/complete", &g.alice,
		map[string]any{"upload_key": "video-1", "total_size": total, "kind": "video"})
	assetsExpectError(t, rec, http.StatusBadRequest, "assets.invalid_input")

	// Re-uploading the full tail makes the session complete again.
	rec = g.chunkCall(&g.alice, "video-1", 1, total, data1)
	assetsExpectStatus(t, rec, http.StatusOK)
	state = decodeAssetsBody[assetsSessionBody](t, rec).Session
	if state.ReceivedBytes != total || len(state.Parts) != 2 {
		t.Fatalf("session after full retransmit = parts %v bytes %d, want [0 1] / %d", state.Parts, state.ReceivedBytes, total)
	}

	// Complete registers exactly one resource, joins the parts into the object,
	// consumes the reservation and moves used_bytes.
	rec = g.jsonCall(http.MethodPost, "/assets/uploads/complete", &g.alice,
		map[string]any{"upload_key": "video-1", "total_size": total, "kind": "video"})
	assetsExpectStatus(t, rec, http.StatusCreated)
	resource := decodeAssetsBody[assetsResourceBody](t, rec).Resource
	if resource.UserID != g.alice.UserID || resource.StoredBytes != total || resource.Kind != "video" ||
		resource.IngestMode != assets.IngestChunk || resource.UploadKey != "video-1" {
		t.Fatalf("resource = %+v", resource)
	}
	if resource.ObjectKey != "objects/"+g.alice.UserID+"/video-1" {
		t.Fatalf("object key = %q", resource.ObjectKey)
	}
	joined, ok := g.objectBytes(resource.ObjectKey)
	if !ok {
		t.Fatalf("joined object %q missing", resource.ObjectKey)
	}
	if int64(len(joined)) != total || !bytes.Equal(joined, append(append([]byte(nil), data0...), data1...)) {
		t.Fatalf("joined object length = %d, want %d with chunk 0 then chunk 1", len(joined), total)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM resources`); got != 1 {
		t.Fatalf("resource rows after complete = %d, want 1", got)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM upload_reservations WHERE upload_key = ?`, "video-1"); got != 0 {
		t.Fatalf("reservation rows after complete = %d, want 0", got)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM chunk_upload_sessions WHERE upload_key = ? AND status = 'complete'`, "video-1"); got != 1 {
		t.Fatalf("completed session rows = %d, want 1", got)
	}
	if got := g.usedBytes(g.alice.UserID); got != total {
		t.Fatalf("used_bytes after complete = %d, want %d", got, total)
	}
	if got := g.quota(&g.alice); got.UsedBytes != total || got.ReservedBytes != 0 {
		t.Fatalf("quota after complete = %+v", got)
	}

	// A retried completion returns the same resource and never charges twice.
	rec = g.jsonCall(http.MethodPost, "/assets/uploads/complete", &g.alice,
		map[string]any{"upload_key": "video-1", "total_size": total, "kind": "video"})
	assetsExpectStatus(t, rec, http.StatusCreated)
	if got := decodeAssetsBody[assetsResourceBody](t, rec).Resource.ID; got != resource.ID {
		t.Fatalf("retried complete resource = %q, want %q", got, resource.ID)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM resources`); got != 1 {
		t.Fatalf("resource rows after retried complete = %d, want 1", got)
	}
	if got := g.usedBytes(g.alice.UserID); got != total {
		t.Fatalf("used_bytes after retried complete = %d, want %d", got, total)
	}

	// Releasing an upload reservation (DELETE) drops the durable row and the
	// reserved bytes without touching used bytes.
	rec = g.jsonCall(http.MethodPost, "/assets/uploads/reserve", &g.alice,
		map[string]any{"upload_key": "cancelled", "total_size": 64})
	assetsExpectStatus(t, rec, http.StatusCreated)
	rec = g.do(http.MethodDelete, "/assets/uploads/cancelled", &g.alice, "")
	assetsExpectStatus(t, rec, http.StatusNoContent)
	if got := g.scalar(`SELECT COUNT(*) FROM upload_reservations WHERE upload_key = ?`, "cancelled"); got != 0 {
		t.Fatalf("reservation rows after release = %d, want 0", got)
	}
	if got := g.quota(&g.alice); got.ReservedBytes != 0 || got.UsedBytes != total {
		t.Fatalf("quota after release = %+v", got)
	}
}

// ============================================================================
// resolve: the signed URL is decodable through ?d=
// ============================================================================

func TestAssetsHTTP_ResolveDecodes(t *testing.T) {
	g := newAssetsSurfaceGraph(t)
	// A read URL needs a configured bucket; an administrator writes the system
	// storage setting through the real settings surface.
	g.configureStorage(t)

	resource := g.register(&g.alice, "photo.png", 12, "image")

	resolved := g.resolveURL(&g.alice, resource.ID, "")
	if resolved.URL == "" || resolved.ExpiresAt == nil {
		t.Fatalf("resolved url = %+v", resolved)
	}
	parsed, err := url.Parse(resolved.URL)
	if err != nil {
		t.Fatalf("parse resolved url: %v", err)
	}
	// The storage.system row written above carries no cdn_auth_mode, so the
	// delivery policy reads the origin directly: the URL is the endpoint plus
	// bucket-path style object key, still sealed with the ?d= descriptor token.
	// A CDN link requires an explicit public/qiniu cdn_auth_mode on the
	// platform storage configuration.
	if parsed.Scheme != "https" || parsed.Host != "oss.example.test" || parsed.Path != "/assets/objects/"+g.alice.UserID+"/photo.png" {
		t.Fatalf("resolved url = %q", resolved.URL)
	}
	token := tokenFromURL(t, resolved.URL)

	// The ?d= decode endpoint authenticates the token and returns the descriptor
	// for the owner. The expiry is the same instant the resolve response reported.
	descriptor := g.decodeToken(&g.alice, token)
	if descriptor.ResourceID != resource.ID || descriptor.UserID != g.alice.UserID ||
		descriptor.ObjectKey != "objects/"+g.alice.UserID+"/photo.png" || descriptor.Mode != "file" {
		t.Fatalf("descriptor = %+v", descriptor)
	}
	if resolved.ExpiresAt == nil || !descriptor.ExpiresAt.Equal(*resolved.ExpiresAt) {
		t.Fatalf("descriptor expiry = %s, want %s", descriptor.ExpiresAt, *resolved.ExpiresAt)
	}

	// The decode endpoint also accepts the same live session as a bearer token.
	rec := g.doBearer(http.MethodGet, "/assets/resolve?d="+url.QueryEscape(token), g.alice.Token, "")
	assetsExpectStatus(t, rec, http.StatusOK)

	// Resolving again inside the same signing window returns the identical URL.
	if again := g.resolveURL(&g.alice, resource.ID, "file"); again.URL != resolved.URL {
		t.Fatalf("second resolve URL = %q, want stable %q", again.URL, resolved.URL)
	}

	// A foreign owner cannot decode the token (404, never a confirmation) and
	// cannot mint a URL for the resource either.
	assetsExpectError(t, g.jsonCall(http.MethodGet, "/assets/resolve?d="+url.QueryEscape(token), &g.bob, nil),
		http.StatusNotFound, "assets.not_found")
	assetsExpectError(t, g.jsonCall(http.MethodGet, "/assets/resolve?resource_id="+url.QueryEscape(resource.ID), &g.bob, nil),
		http.StatusNotFound, "assets.not_found")

	// A tampered token fails authentication; the surface maps that to 400 and
	// never leaks the descriptor. Flip a base64 character in the middle: the
	// trailing character may only carry padding bits and decode to the very
	// same bytes, so it is not a reliable tamper.
	tampered := []byte(token)
	mid := len(tampered) / 2
	if tampered[mid] == 'A' {
		tampered[mid] = 'B'
	} else {
		tampered[mid] = 'A'
	}
	assetsExpectError(t, g.jsonCall(http.MethodGet, "/assets/resolve?d="+url.QueryEscape(string(tampered)), &g.alice, nil),
		http.StatusBadRequest, "assets.invalid_input")
	assetsExpectError(t, g.jsonCall(http.MethodGet, "/assets/resolve?d=not-a-token", &g.alice, nil),
		http.StatusBadRequest, "assets.invalid_input")

	// Ambiguous or missing parameters are rejected.
	assetsExpectError(t, g.jsonCall(http.MethodGet, "/assets/resolve", &g.alice, nil),
		http.StatusBadRequest, "assets.invalid_input")
	assetsExpectError(t, g.jsonCall(http.MethodGet, "/assets/resolve?resource_id="+url.QueryEscape(resource.ID)+"&d="+url.QueryEscape(token), &g.alice, nil),
		http.StatusBadRequest, "assets.invalid_input")
	assetsExpectError(t, g.jsonCall(http.MethodGet, "/assets/resolve?resource_id="+url.QueryEscape(resource.ID)+"&mode=bogus", &g.alice, nil),
		http.StatusBadRequest, "assets.invalid_input")

	// A playback read needs a playback object; this resource has none.
	assetsExpectError(t, g.jsonCall(http.MethodGet, "/assets/resolve?resource_id="+url.QueryEscape(resource.ID)+"&mode=playback", &g.alice, nil),
		http.StatusNotFound, "assets.not_found")
}

// ============================================================================
// catalog: owner scoping for create/read/version/representation/pin
// ============================================================================

func TestAssetsHTTP_CatalogOwnerScoped(t *testing.T) {
	g := newAssetsSurfaceGraph(t)
	g.configureStorage(t)
	aliceResource := g.register(&g.alice, "alice-photo", 10, "image")
	aliceDerivative := g.register(&g.alice, "alice-thumb", 11, "image")
	bobResource := g.register(&g.bob, "bob-photo", 12, "image")

	folder := g.createFolder(&g.alice, "", "stills")
	if folder.ID == "" || folder.OwnerUserID != g.alice.UserID || folder.Name != "stills" {
		t.Fatalf("folder = %+v", folder)
	}
	asset := g.createAsset(&g.alice, folder.ID, "hero", "image")
	if asset.ID == "" || asset.OwnerUserID != g.alice.UserID || asset.FolderID != folder.ID || asset.Status != "active" || asset.Kind != "image" {
		t.Fatalf("asset = %+v", asset)
	}

	// Owner read works.
	rec := g.jsonCall(http.MethodGet, "/assets/catalog/assets/"+asset.ID, &g.alice, nil)
	assetsExpectStatus(t, rec, http.StatusOK)
	if got := decodeAssetsBody[assetsAssetBody](t, rec).Asset; got.ID != asset.ID || got.OwnerUserID != g.alice.UserID {
		t.Fatalf("asset read = %+v", got)
	}

	// Add version 1 and pin it: Pin returns the version with its representations.
	first := g.addVersion(&g.alice, asset.ID, aliceResource.ID)
	if first.Version != 1 || first.AssetID != asset.ID || first.ResourceID != aliceResource.ID {
		t.Fatalf("first version = %+v", first)
	}
	pinned := g.pinVersion(&g.alice, asset.ID, 1)
	if pinned.ID != first.ID || pinned.Version != 1 || len(pinned.Representations) != 0 {
		t.Fatalf("pinned version = %+v", pinned)
	}

	// Add a representation (thumbnail -> derivative resource) and see it in Pin.
	rec = g.jsonCall(http.MethodPost, "/assets/catalog/versions/"+first.ID+"/representations", &g.alice,
		map[string]any{"kind": "thumbnail", "resource_id": aliceDerivative.ID})
	assetsExpectStatus(t, rec, http.StatusCreated)
	representation := decodeAssetsBody[assetsRepresentationBody](t, rec).Representation
	if representation.ID == "" || representation.AssetVersionID != first.ID || representation.Kind != "thumbnail" ||
		representation.ResourceID != aliceDerivative.ID {
		t.Fatalf("representation = %+v", representation)
	}
	pinned = g.pinVersion(&g.alice, asset.ID, 1)
	if len(pinned.Representations) != 1 || pinned.Representations[0].ResourceID != aliceDerivative.ID {
		t.Fatalf("pinned representations = %+v", pinned.Representations)
	}
	second := g.addVersion(&g.alice, asset.ID, aliceDerivative.ID)
	if second.Version != 2 {
		t.Fatalf("second version number = %d, want 2", second.Version)
	}

	// bob owns a resource and an asset, but none of alice's catalog rows.
	bobAsset := g.createAsset(&g.bob, "", "bob-asset", "image")
	before := map[string]int64{
		"asset_versions":        g.scalar(`SELECT COUNT(*) FROM asset_versions`),
		"asset_representations": g.scalar(`SELECT COUNT(*) FROM asset_representations`),
		"asset_folders":         g.scalar(`SELECT COUNT(*) FROM asset_folders`),
	}

	assetsExpectError(t, g.jsonCall(http.MethodGet, "/assets/catalog/assets/"+asset.ID, &g.bob, nil),
		http.StatusNotFound, "assets.not_found")
	assetsExpectError(t, g.jsonCall(http.MethodGet, fmt.Sprintf("/assets/catalog/assets/%s/versions/%d", asset.ID, 1), &g.bob, nil),
		http.StatusNotFound, "assets.not_found")
	assetsExpectError(t, g.jsonCall(http.MethodPost, "/assets/catalog/assets/"+asset.ID+"/versions", &g.bob,
		map[string]any{"resource_id": bobResource.ID}), http.StatusNotFound, "assets.not_found")
	assetsExpectError(t, g.jsonCall(http.MethodPost, "/assets/catalog/assets/"+bobAsset.ID+"/versions", &g.bob,
		map[string]any{"resource_id": aliceResource.ID}), http.StatusNotFound, "assets.not_found")
	assetsExpectError(t, g.jsonCall(http.MethodPost, "/assets/catalog/versions/"+first.ID+"/representations", &g.bob,
		map[string]any{"kind": "thumbnail", "resource_id": bobResource.ID}), http.StatusNotFound, "assets.not_found")
	assetsExpectError(t, g.jsonCall(http.MethodPost, "/assets/catalog/assets", &g.bob,
		map[string]any{"folder_id": folder.ID, "name": "steal"}), http.StatusNotFound, "assets.not_found")
	assetsExpectError(t, g.jsonCall(http.MethodPost, "/assets/catalog/folders", &g.bob,
		map[string]any{"parent_id": folder.ID, "name": "steal"}), http.StatusNotFound, "assets.not_found")

	// None of the foreign attempts changed a catalog row.
	for table, want := range before {
		if got := g.scalar("SELECT COUNT(*) FROM " + table); got != want {
			t.Fatalf("%s rows after foreign catalog attempts = %d, want %d", table, got, want)
		}
	}
	// The owner's rows are intact and still owner-scoped.
	if got := g.scalar(`SELECT COUNT(*) FROM assets WHERE id = ? AND owner_user_id = ?`, asset.ID, g.alice.UserID); got != 1 {
		t.Fatalf("alice asset ownership changed: %d", got)
	}
	if got := g.pinVersion(&g.alice, asset.ID, 1); got.ID != first.ID || len(got.Representations) != 1 {
		t.Fatalf("alice pinned version after foreign attempts = %+v", got)
	}

	// Catalog references arbitrate deletion: a resource pinned by a version is
	// reported as referenced (409) and is never touched.
	rec = g.do(http.MethodDelete, "/assets/resources/"+url.QueryEscape(aliceResource.ID), &g.alice, "")
	assetsExpectError(t, rec, http.StatusConflict, "assets.referenced")
	if got := g.scalar(`SELECT COUNT(*) FROM resources WHERE id = ?`, aliceResource.ID); got != 1 {
		t.Fatalf("referenced resource rows = %d, want 1", got)
	}
	if got := g.resolveURL(&g.alice, aliceResource.ID, "file"); got.URL == "" {
		t.Fatal("referenced resource became unresolvable")
	}
}

// ============================================================================
// probe endpoint, admin-only sweeps and grants, malformed input
// ============================================================================

func TestAssetsHTTP_ProbeAdminAndMaintenance(t *testing.T) {
	g := newAssetsSurfaceGraph(t)

	// probe: the pure-Go parser verdict is exposed over raw bytes.
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	rec := g.do(http.MethodPost, "/assets/probe", &g.alice, pngBytes.String())
	assetsExpectStatus(t, rec, http.StatusOK)
	info := decodeAssetsBody[assetsProbeBody](t, rec).Probe
	if info.Container != "image:png" || info.Width != 4 || info.Height != 3 {
		t.Fatalf("probe info = %+v", info)
	}
	rec = g.do(http.MethodPost, "/assets/probe", &g.alice, "not media")
	assetsExpectStatus(t, rec, http.StatusBadRequest)

	// Admin grant ledger routes: live admin succeeds, a non-admin is refused.
	grant := g.issueGrant(&g.admin, g.alice.UserID, 500)
	if grant.Bytes != 500 || grant.UserID != g.alice.UserID {
		t.Fatalf("grant response = %+v", grant)
	}
	rec = g.do(http.MethodGet, "/storage-quota/admin/users/"+url.QueryEscape(g.alice.UserID)+"/storage", &g.admin, "")
	assetsExpectStatus(t, rec, http.StatusOK)
	overview := decodeAssetsBody[overviewWire](t, rec)
	if overview.BaseBytes != storagequotaapi.DefaultBaseBytes ||
		overview.EffectiveBytes != storagequotaapi.DefaultBaseBytes+500 ||
		len(overview.Grants) != 1 || overview.Grants[0].Bytes != 500 {
		t.Fatalf("admin storage overview = %+v", overview)
	}
	// The admin overview route refuses a non-administrator.
	assetsExpectError(t, g.jsonCall(http.MethodGet, "/storage-quota/admin/users/"+url.QueryEscape(g.alice.UserID)+"/storage", &g.bob, nil),
		http.StatusForbidden, "storagequota.forbidden")
	// Grant issuance validation: bytes are required and positive.
	assetsExpectError(t, g.jsonCall(http.MethodPost, "/storage-quota/admin/users/"+url.QueryEscape(g.alice.UserID)+"/storage-grants", &g.admin,
		map[string]any{"duration_days": 0}), http.StatusBadRequest, "storagequota.invalid_input")
	assetsExpectError(t, g.jsonCall(http.MethodPost, "/storage-quota/admin/users/"+url.QueryEscape(g.alice.UserID)+"/storage-grants", &g.admin,
		map[string]any{"bytes": -1, "duration_days": 0}), http.StatusBadRequest, "storagequota.invalid_input")

	// Maintenance sweeps: each is the capability's existing rule, triggered as
	// the live administrator. With no due work they report zero.
	for _, tc := range []struct {
		path string
		key  string
	}{
		{"/assets/admin/deletions/retry", "retried"},
		{"/assets/admin/offload/drain", "drained"},
	} {
		rec = g.do(http.MethodPost, tc.path, &g.admin, "")
		assetsExpectStatus(t, rec, http.StatusOK)
		var body map[string]int
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s body: %v", tc.path, err)
		}
		if _, ok := body[tc.key]; !ok {
			t.Fatalf("%s body = %v, want key %q", tc.path, body, tc.key)
		}
		assetsExpectError(t, g.jsonCall(http.MethodPost, tc.path, &g.bob, nil),
			http.StatusForbidden, "assets.forbidden")
	}
	rec = g.do(http.MethodPost, "/assets/admin/probe/backfill", &g.admin, "")
	assetsExpectStatus(t, rec, http.StatusOK)
	var backfill map[string]int
	if err := json.Unmarshal(rec.Body.Bytes(), &backfill); err != nil {
		t.Fatalf("backfill body: %v", err)
	}
	if _, ok := backfill["processed"]; !ok {
		t.Fatalf("backfill body = %v, want key processed", backfill)
	}
	assetsExpectError(t, g.jsonCall(http.MethodPost, "/assets/admin/probe/backfill", &g.bob, nil),
		http.StatusForbidden, "assets.forbidden")
}

// Malformed bodies, unknown fields and unsafe upload keys are rejected before
// any capability state is written.
func TestAssetsHTTP_RejectsMalformedRequests(t *testing.T) {
	g := newAssetsSurfaceGraph(t)

	cases := []struct {
		name    string
		method  string
		target  string
		session *identityapi.Session
		body    string
	}{
		{"unknown field", http.MethodPost, "/assets/uploads/reserve", &g.alice, `{"upload_key":"k1","total_size":10,"bogus":true}`},
		{"two values", http.MethodPost, "/assets/uploads/reserve", &g.alice, `{"upload_key":"k1","total_size":10}{"x":1}`},
		{"not json", http.MethodPost, "/assets/uploads/reserve", &g.alice, `not-json`},
		{"missing total size", http.MethodPost, "/assets/uploads/reserve", &g.alice, `{"upload_key":"k1"}`},
		{"unsafe upload key slash", http.MethodPost, "/assets/uploads/reserve", &g.alice, `{"upload_key":"../vic/tim","total_size":10}`},
		{"unsafe upload key dotdot", http.MethodPost, "/assets/uploads/reserve", &g.alice, `{"upload_key":"a..b","total_size":10}`},
		{"long upload key", http.MethodPost, "/assets/uploads/reserve", &g.alice, `{"upload_key":"` + strings.Repeat("a", 129) + `","total_size":10}`},
		{"unknown register mode", http.MethodPost, "/assets/register", &g.alice, `{"upload_key":"k1","total_size":10,"mode":"magic"}`},
		{"bad chunk index", http.MethodPost, "/assets/uploads/chunk?upload_key=k1&index=x&total_size=10", &g.alice, "0123456789"},
		{"bad chunk total", http.MethodPost, "/assets/uploads/chunk?upload_key=k1&index=0&total_size=x", &g.alice, "0123456789"},
		{"bad pin version", http.MethodGet, "/assets/catalog/assets/a1/versions/x", &g.alice, ``},
		{"unknown route get", http.MethodGet, "/assets/nope", &g.alice, ``},
		{"unknown route delete", http.MethodDelete, "/assets/nope", &g.alice, ``},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := g.do(tc.method, tc.target, tc.session, tc.body)
			if rec.Code == http.StatusOK || rec.Code == http.StatusCreated || rec.Code == http.StatusNoContent {
				t.Fatalf("malformed request accepted: status=%d body=%s", rec.Code, rec.Body.String())
			}
		})
	}

	// The unsafe upload key produced by the HTTP boundary can never reach a row
	// or an object.
	if got := g.scalar(`SELECT COUNT(*) FROM upload_reservations WHERE upload_key LIKE '%..%' OR upload_key LIKE '%/%'`); got != 0 {
		t.Fatalf("unsafe upload key rows = %d, want 0", got)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM chunk_upload_sessions`); got != 0 {
		t.Fatalf("chunk sessions after malformed requests = %d, want 0", got)
	}
	if got := g.scalar(`SELECT COUNT(*) FROM resources`); got != 0 {
		t.Fatalf("resources after malformed requests = %d, want 0", got)
	}
	if got := g.objectCount(); got != 0 {
		t.Fatalf("objects after malformed requests = %d, want 0", got)
	}
}
