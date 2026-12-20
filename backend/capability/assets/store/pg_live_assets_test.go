//go:build pg_live

package store_test

// PostgreSQL live smoke for the assets changes (and the adjacent
// quota SQL): real pgx + real PostgreSQL 17 schema built by the real migration
// runner, exercising every new SQL statement with its production dialect.
//
// Run (dedicated test database; the test resets the public schema):
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:5432/bashart_slice1_test?sslmode=disable \
//	  go test -tags pg_live ./capability/assets/store -run '^TestPG_Live_Assets$' -count=1 -v
//
// The SQLite suite is the normal gate; this file only runs under the pg_live
// build tag so SQLite-only runs never skip silently.

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	assets "bashart/backend/capability/assets"
	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/api/contracttest"
	assetsoffload "bashart/backend/capability/assets/offload"
	assetstore "bashart/backend/capability/assets/store"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

func pgLiveCount(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

func TestPG_Live_Assets(t *testing.T) {
	ctx := context.Background()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations (postgres): %v", err)
	}
	// A second run is a no-op (the ledger is the single source of applied state).
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations second time: %v", err)
	}
	all, err := migrations.All()
	if err != nil {
		t.Fatalf("list migrations: %v", err)
	}
	if got := pgLiveCount(t, db, `SELECT COUNT(*) FROM schema_migrations`); got != len(all) {
		t.Fatalf("schema_migrations rows = %d, want %d", got, len(all))
	}
	// 00010 applied: old-row defaults on the new columns and the offload index.
	if got := pgLiveCount(t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_name = 'resources' AND column_name IN ('probed_at','storage_location','needs_transcode','width','height')`); got != 5 {
		t.Fatalf("00010 resource columns present = %d, want 5", got)
	}
	if got := pgLiveCount(t, db, `SELECT COUNT(*) FROM pg_indexes WHERE indexname = 'idx_resource_offload_jobs_resource'`); got != 1 {
		t.Fatalf("offload resource unique index present = %d, want 1", got)
	}

	// Build the real assets Module over the real PG store; only the non-DB ports
	// (objects, filesystem Local, KV, clock, ids, refs) are in-memory/real-disk.
	local := newDiskLocal(t)
	fake, deps := contracttest.NewFake()
	fake.States["u1"] = contracttest.State{Granted: 1 << 30}
	handle, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	st, err := assetstore.New(assetstore.Deps{DB: handle, Now: fake.Now})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	deps.Store = st
	deps.Reservations = st
	deps.Local = local
	module, err := assets.New(deps)
	if err != nil {
		t.Fatalf("new assets module: %v", err)
	}

	// --- quota + registration: CommitResource transaction, reservation consume,
	// --- used_bytes scan, UpdateResourceProbe's 22-column scanResourc e ---
	if err := module.GrantStorage(ctx, "u1", 1<<30); err != nil {
		t.Fatalf("grant storage: %v", err)
	}
	if _, err := module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "pg-k-res", TotalSize: 1000, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("reserve upload: %v", err)
	}
	res, err := module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "pg-k-res", TotalSize: 1000, Mode: assets.IngestDirect})
	if err != nil {
		t.Fatalf("register direct: %v", err)
	}
	if got := pgLiveCount(t, db, `SELECT COUNT(*) FROM upload_reservations WHERE user_id = 'u1' AND upload_key = 'pg-k-res'`); got != 0 {
		t.Fatalf("reservation not consumed by the PG commit: %d row(s)", got)
	}
	status, err := module.Status(ctx, "u1")
	if err != nil || status.UsedBytes != 1000 || status.ReservedBytes != 0 {
		t.Fatalf("status after registration = %+v, %v; want used 1000 reserved 0", status, err)
	}

	// --- catalog write side on PG: CreateFolder / AddVersion / AddRepresentation /
	// --- Pin, owner scoping, concurrent AddVersion retry on unique conflict ---
	folder, err := module.CreateFolder(ctx, "u1", "", "covers")
	if err != nil || folder.ID == "" {
		t.Fatalf("create folder: %+v, %v", folder, err)
	}
	asset, err := module.Create(ctx, "u1", folder.ID, "hero.png", "image")
	if err != nil {
		t.Fatalf("create asset: %v", err)
	}
	v1, err := module.AddVersion(ctx, "u1", asset.ID, res.ID)
	if err != nil || v1.Version != 1 {
		t.Fatalf("add version: %+v, %v; want version 1", v1, err)
	}
	if _, err := module.AddRepresentation(ctx, "u1", v1.ID, "thumbnail", res.ID); err != nil {
		t.Fatalf("add representation: %v", err)
	}
	pinned, err := module.Pin(ctx, "u1", asset.ID, 1)
	if err != nil || pinned.ResourceID != res.ID || len(pinned.Representations) != 1 {
		t.Fatalf("pin = %+v, %v; want the version with one representation", pinned, err)
	}
	if _, err := module.Get(ctx, "u2", asset.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign Get = %v, want ErrNotFound", err)
	}
	if _, err := module.Pin(ctx, "u2", asset.ID, 1); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign Pin = %v, want ErrNotFound", err)
	}
	// Two concurrent AddVersion calls both succeed: the loser of the
	// (asset_id, version) unique race re-reads MAX(version) and retries (the
	// PG autocommit error must not poison the pool).
	type versionResult struct {
		version int32
		err     error
	}
	results := make(chan versionResult, 2)
	for i := 0; i < 2; i++ {
		go func() {
			v, addErr := module.AddVersion(ctx, "u1", asset.ID, res.ID)
			results <- versionResult{version: v.Version, err: addErr}
		}()
	}
	seenVersions := map[int32]bool{}
	for i := 0; i < 2; i++ {
		got := <-results
		if got.err != nil {
			t.Fatalf("concurrent AddVersion: %v", got.err)
		}
		seenVersions[got.version] = true
	}
	if !seenVersions[2] || !seenVersions[3] || len(seenVersions) != 2 {
		t.Fatalf("concurrent AddVersion versions = %v, want {2,3}", seenVersions)
	}
	if got, err := module.Pin(ctx, "u1", asset.ID, 3); err != nil || got.Version != 3 {
		t.Fatalf("pin version 3 = %+v, %v", got, err)
	}

	// --- BackfillProbe on PG: candidate query (id > $n LIMIT $m), UpdateResourceProbe,
	// --- probed_at timestamp read/write and the 22-column resource scan ---
	mp4 := sampleMP4Bytes("hvc1")
	if err := st.InsertResource(ctx, assets.Resource{
		ID: "r-video", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/r-video", StoredBytes: int64(len(mp4)),
		IngestMode: "direct", UploadKey: "pg-k-video", StorageLocation: assets.StorageLocationLocal, CreatedAt: fake.NowTime,
	}); err != nil {
		t.Fatalf("seed r-video: %v", err)
	}
	fake.Objects["objects/u1/r-video"] = mp4
	updated, err := module.BackfillProbe(ctx, "pg-owner")
	if err != nil || updated != 1 {
		t.Fatalf("backfill probe = %d, %v; want 1", updated, err)
	}
	video, err := st.Resource(ctx, "u1", "r-video")
	if err != nil {
		t.Fatalf("read probed video: %v", err)
	}
	if video.Container != "mp4:isom" || video.VideoCodec != "hvc1" || video.Width != 640 || video.Height != 480 ||
		video.DurationMillis != 5000 || !video.FastStart || !video.NeedsTranscode || video.ProbedAt.IsZero() || video.ProbeError != "" {
		t.Fatalf("probed video row = %+v", video)
	}
	if got := pgLiveCount(t, db, `SELECT COUNT(*) FROM resources WHERE kind IN ('video','image') AND probed_at = ''`); got != 0 {
		t.Fatalf("unprobed video/image rows left = %d, want 0", got)
	}
	// The Backfill lease is now held by pg-owner; a second owner is skipped.
	if again, err := module.BackfillProbe(ctx, "pg-other"); err != nil || again != 0 {
		t.Fatalf("second backfill = %d, %v; want 0", again, err)
	}

	// --- offload: upsert on resource_id (unique index inference + PK update), size
	// --- round-trip, LocalOffloadBytes, SwitchResourceToObjectStorage CAS,
	// --- switch/cleanup and LocalOffloadBytes going back to zero ---
	offloadData := bytes.Repeat([]byte("o"), 1000)
	if err := st.InsertResource(ctx, assets.Resource{
		ID: "r-offload", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/r-offload", StoredBytes: int64(len(offloadData)),
		IngestMode: "store", PlaybackStatus: "ready", PlaybackObjectKey: "playback/r-offload",
		UploadKey: "pg-k-offload", StorageLocation: assets.StorageLocationLocal, CreatedAt: fake.NowTime,
	}); err != nil {
		t.Fatalf("seed r-offload: %v", err)
	}
	local.write(t, "local/r-offload", offloadData)
	for _, id := range []string{"pg-off-a", "pg-off-b"} {
		if err := st.EnqueueOffloadJob(ctx, api.OffloadJob{
			ID: id, ResourceID: "r-offload", UserID: "u1", LocalPath: "local/r-offload",
			Size: int64(len(offloadData)), Status: "failed", Attempts: 1, NextAttemptAt: fake.NowTime,
		}); err != nil {
			t.Fatalf("enqueue %s: %v", id, err)
		}
	}
	if got := pgLiveCount(t, db, `SELECT COUNT(*) FROM resource_offload_jobs WHERE resource_id = 'r-offload'`); got != 1 {
		t.Fatalf("offload upsert rows = %d, want 1", got)
	}
	if got := pgLiveCount(t, db, `SELECT COUNT(*) FROM resource_offload_jobs WHERE id = 'pg-off-b' AND resource_id = 'r-offload'`); got != 1 {
		t.Fatalf("offload upsert did not replace the primary key with the new id: %d", got)
	}
	if used, err := st.LocalOffloadBytes(ctx); err != nil || used != int64(len(offloadData)) {
		t.Fatalf("local offload bytes after upsert = %d, %v; want %d", used, err, len(offloadData))
	}
	// CAS semantics on real PG rows.
	if ok, err := st.SwitchResourceToObjectStorage(ctx, "u1", "r-offload", "objects/u1/wrong", fake.NowTime); err != nil || ok {
		t.Fatalf("switch with a changed key = %v, %v; want false", ok, err)
	}
	// Remove the seeded failed row, then offload for real.
	if _, err := db.ExecContext(ctx, `DELETE FROM resource_offload_jobs WHERE resource_id = 'r-offload'`); err != nil {
		t.Fatalf("clear seeded offload row: %v", err)
	}
	req := assetsoffload.Request{UserID: "u1", ResourceID: "r-offload", ObjectKey: "objects/u1/r-offload", LocalPath: "local/r-offload", Size: int64(len(offloadData))}
	if out, err := module.OffloadLocal(ctx, req); err != nil || !out.Offloaded {
		t.Fatalf("offload local = %+v, %v; want transferred", out, err)
	}
	if got := len(fake.Objects["objects/u1/r-offload"]); got != len(offloadData) {
		t.Fatalf("uploaded object bytes = %d, want %d", got, len(offloadData))
	}
	offloaded, err := st.Resource(ctx, "u1", "r-offload")
	if err != nil || offloaded.StorageLocation != assets.StorageLocationObjectStorage || offloaded.PlaybackStatus != "none" || offloaded.PlaybackObjectKey != "" {
		t.Fatalf("switched resource = %+v, %v", offloaded, err)
	}
	if got := pgLiveCount(t, db, `SELECT COUNT(*) FROM resource_offload_jobs WHERE resource_id = 'r-offload' AND status = 'done' AND size = 1000`); got != 1 {
		t.Fatalf("done offload rows = %d, want 1 with size 1000", got)
	}
	if used, err := st.LocalOffloadBytes(ctx); err != nil || used != int64(len(offloadData)) {
		t.Fatalf("local offload bytes after transfer = %d, %v; want %d (retained copy)", used, err, len(offloadData))
	}
	// A repeated OffloadLocal must keep the done row, then the retention cleanup
	// removes the local copy and frees the budget.
	if again, err := module.OffloadLocal(ctx, req); err != nil || !again.Offloaded || again.Reason != "already_transferred" {
		t.Fatalf("repeated offload = %+v, %v; want already_transferred", again, err)
	}
	if got := pgLiveCount(t, db, `SELECT COUNT(*) FROM resource_offload_jobs WHERE resource_id = 'r-offload' AND status = 'done'`); got != 1 {
		t.Fatalf("done rows after repeated offload = %d, want 1", got)
	}
	fake.NowTime = fake.NowTime.Add(16 * time.Minute)
	if n, err := module.DrainOffloads(ctx, "pg-owner", 10); err != nil || n != 1 {
		t.Fatalf("drain cleanup = %d, %v; want 1", n, err)
	}
	if local.exists("local/r-offload") {
		t.Fatal("local copy survived the retention cleanup")
	}
	if got := pgLiveCount(t, db, `SELECT COUNT(*) FROM resource_offload_jobs WHERE resource_id = 'r-offload' AND status = 'removed'`); got != 1 {
		t.Fatalf("removed offload rows = %d, want 1", got)
	}
	if used, err := st.LocalOffloadBytes(ctx); err != nil || used != 0 {
		t.Fatalf("local offload bytes after cleanup = %d, %v; want 0", used, err)
	}

	// --- deletion arbitration + reclaim + retry outbox on PG ---
	if err := st.InsertResource(ctx, assets.Resource{
		ID: "r-pinned", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/r-pinned", StoredBytes: 10,
		IngestMode: "direct", UploadKey: "pg-k-pinned", StorageLocation: assets.StorageLocationLocal, CreatedAt: fake.NowTime,
	}); err != nil {
		t.Fatalf("seed r-pinned: %v", err)
	}
	if err := st.InsertResource(ctx, assets.Resource{
		ID: "r-free", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/r-free", StoredBytes: 20,
		IngestMode: "direct", UploadKey: "pg-k-free", StorageLocation: assets.StorageLocationLocal, CreatedAt: fake.NowTime,
	}); err != nil {
		t.Fatalf("seed r-free: %v", err)
	}
	fake.Objects["objects/u1/r-pinned"] = []byte("pinned")
	fake.Objects["objects/u1/r-free"] = []byte("free")
	// A third version pins r-pinned through the catalog (the capability's own ref source).
	pinAsset, err := module.Create(ctx, "u1", "", "pinned", "image")
	if err != nil {
		t.Fatalf("create pinned asset: %v", err)
	}
	if _, err := module.AddVersion(ctx, "u1", pinAsset.ID, "r-pinned"); err != nil {
		t.Fatalf("add version for r-pinned: %v", err)
	}
	deleted, err := module.DeleteResources(ctx, "u1", []string{"r-pinned", "r-free"})
	if err != nil {
		t.Fatalf("delete resources: %v", err)
	}
	if len(deleted.Deleted) != 1 || deleted.Deleted[0] != "r-free" {
		t.Fatalf("deleted = %v, want [r-free]", deleted.Deleted)
	}
	if len(deleted.Referenced) != 1 || deleted.Referenced[0] != "r-pinned" {
		t.Fatalf("referenced = %v, want [r-pinned]", deleted.Referenced)
	}
	if _, err := st.Resource(ctx, "u1", "r-pinned"); err != nil {
		t.Fatalf("catalog-pinned resource missing after delete: %v", err)
	}
	if _, err := st.Resource(ctx, "u1", "r-free"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("unreferenced resource survived delete: %v", err)
	}
	if _, ok := fake.Objects["objects/u1/r-pinned"]; !ok {
		t.Fatal("catalog-pinned object was deleted")
	}
	if _, ok := fake.Objects["objects/u1/r-free"]; ok {
		t.Fatal("unreferenced object survived delete")
	}
	// DeleteResourceRow reclaims used_bytes in the same PG transaction: register
	// then delete a fresh resource and see used go back to its prior value. (The
	// raw-seeded r-pinned/r-free rows above were never committed to used_bytes,
	// but deleting r-free still ran the reclaim path, so the baseline is whatever
	// Status reports now rather than the original 1000.)
	beforeReclaim, err := module.Status(ctx, "u1")
	if err != nil {
		t.Fatalf("status before reclaim: %v", err)
	}
	reclaim, err := module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "pg-k-reclaim", TotalSize: 50, Mode: assets.IngestDirect})
	if err != nil {
		t.Fatalf("register reclaim: %v", err)
	}
	if got, err := module.Status(ctx, "u1"); err != nil || got.UsedBytes != beforeReclaim.UsedBytes+50 {
		t.Fatalf("used before reclaim = %+v, %v; want %d", got, err, beforeReclaim.UsedBytes+50)
	}
	fake.Objects["objects/u1/"+reclaim.ID] = []byte("reclaim")
	if out, err := module.DeleteResources(ctx, "u1", []string{reclaim.ID}); err != nil || len(out.Deleted) != 1 {
		t.Fatalf("delete reclaim = %+v, %v; want deleted", out, err)
	}
	if got, err := module.Status(ctx, "u1"); err != nil || got.UsedBytes != beforeReclaim.UsedBytes {
		t.Fatalf("used after reclaim = %+v, %v; want %d", got, err, beforeReclaim.UsedBytes)
	}
	// Deletion outbox claim/delete on PG (ClaimDeletionJobs UPDATE..RETURNING path).
	if err := st.InsertResource(ctx, assets.Resource{
		ID: "r-retry", UserID: "u1", Kind: "file", ObjectKey: "objects/u1/r-retry", StoredBytes: 1,
		IngestMode: "direct", UploadKey: "pg-k-retry", StorageLocation: assets.StorageLocationLocal, CreatedAt: fake.NowTime,
	}); err != nil {
		t.Fatalf("seed r-retry: %v", err)
	}
	if err := st.FailDeletionJob(ctx, api.DeletionJob{
		ID: "pg-del-job", ResourceID: "r-retry", UserID: "u1", ObjectKey: "objects/u1/r-retry",
		Status: "failed", Attempts: 1, NextAttemptAt: fake.NowTime,
	}); err != nil {
		t.Fatalf("seed deletion job: %v", err)
	}
	if n, err := module.RetryDeletions(ctx, "pg-owner", 10); err != nil || n != 1 {
		t.Fatalf("retry deletions = %d, %v; want 1", n, err)
	}
	if _, err := st.Resource(ctx, "u1", "r-retry"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("retried resource row survived: %v", err)
	}

	// Cross-domain asset reference ledger (00044): acquire on PG, delete is
	// refused while the ledger holds the binding, release then delete succeeds,
	// and a sealed resource refuses a concurrent acquire.
	ledgerRes, err := module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "pg-k-ledger", TotalSize: 60, Mode: assets.IngestDirect})
	if err != nil {
		t.Fatalf("register ledger resource: %v", err)
	}
	fake.Objects["objects/u1/"+ledgerRes.ID] = []byte("ledger")
	if err := module.AcquireAssetReference(ctx, "u1", "pg-ref-1", ledgerRes.ID, "project", "asset-pg", "ver-pg"); err != nil {
		t.Fatalf("PG acquire asset reference: %v", err)
	}
	if err := module.AcquireAssetReference(ctx, "u2", "pg-ref-x", ledgerRes.ID, "project", "asset-pg", "ver-pg"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("PG foreign acquire err=%v, want ErrNotFound", err)
	}
	out, err := module.DeleteResources(ctx, "u1", []string{ledgerRes.ID})
	if err != nil || len(out.Deleted) != 0 || len(out.Referenced) != 1 {
		t.Fatalf("PG delete with ledger binding = %+v err=%v", out, err)
	}
	if err := module.ReleaseAssetReference(ctx, "u1", "pg-ref-1"); err != nil {
		t.Fatalf("PG release asset reference: %v", err)
	}
	if sealed, referenced, err := st.SealResourceForDelete(ctx, "u1", ledgerRes.ID, fake.NowTime); err != nil || !sealed || referenced {
		t.Fatalf("PG seal = %v/%v err=%v", sealed, referenced, err)
	}
	if err := module.AcquireAssetReference(ctx, "u1", "pg-ref-2", ledgerRes.ID, "project", "a", "v"); !errors.Is(err, api.ErrReferenced) {
		t.Fatalf("PG acquire after seal err=%v, want ErrReferenced", err)
	}
	out, err = module.DeleteResources(ctx, "u1", []string{ledgerRes.ID})
	if err != nil || len(out.Deleted) != 1 {
		t.Fatalf("PG delete after release = %+v err=%v", out, err)
	}

	fmt.Printf("PG_LIVE_OK assets migrations=%d probed=%s/%dx%d versions={2,3} offload_removed=true references=[r-pinned] used=%d\n",
		len(all), video.VideoCodec, video.Width, video.Height, beforeReclaim.UsedBytes)
}

// TestPG_Live_AssetsLibrary exercises the resource listing/scope/trash/restore/
// purge SQL and the owner-scoped folder page against a real PostgreSQL schema.
// It is the PG counterpart of the SQLite resource-library and recycle-bin tests
// (run with BASHART_TEST_PG_DSN and -tags pg_live).
func TestPG_Live_AssetsLibrary(t *testing.T) {
	ctx := context.Background()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations (postgres): %v", err)
	}
	handle, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	fake, deps := contracttest.NewFake()
	fake.States["u1"] = contracttest.State{Granted: 1 << 30}
	st, err := assetstore.New(assetstore.Deps{DB: handle, Now: fake.Now})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	deps.Store = st
	deps.Reservations = st
	module, err := assets.New(deps)
	if err != nil {
		t.Fatalf("new assets module: %v", err)
	}
	if err := module.GrantStorage(ctx, "u1", 1<<30); err != nil {
		t.Fatalf("grant: %v", err)
	}

	r1, err := module.PutBytes(ctx, api.UploadRequest{UserID: "u1", UploadKey: "pg-lib-1", Kind: "image"}, make([]byte, 100))
	if err != nil {
		t.Fatalf("put r1: %v", err)
	}
	r2, err := module.PutBytes(ctx, api.UploadRequest{UserID: "u1", UploadKey: "pg-lib-2", Kind: "video"}, make([]byte, 200))
	if err != nil {
		t.Fatalf("put r2: %v", err)
	}
	r3, err := module.PutBytes(ctx, api.UploadRequest{UserID: "u1", UploadKey: "pg-lib-3", Kind: "image"}, make([]byte, 300))
	if err != nil {
		t.Fatalf("put r3: %v", err)
	}

	for _, scope := range []api.ResourceScope{{Type: "project", ID: "p1"}, {Type: "canvas", ID: "c1"}} {
		if err := module.BindResourceScope(ctx, "u1", r2.ID, scope); err != nil {
			t.Fatalf("bind %+v: %v", scope, err)
		}
	}
	if err := module.BindResourceScope(ctx, "u1", r3.ID, api.ResourceScope{Type: "project", ID: "p1"}); err != nil {
		t.Fatalf("bind r3: %v", err)
	}
	scoped, err := module.ListResources(ctx, api.AdminResourceFilter{
		UserID: "u1", State: api.ResourceStateActive,
		Scopes: []api.ResourceScope{{Type: "project", ID: "p1"}, {Type: "canvas", ID: "c1"}},
		Sort:   api.SortStoredBytesDesc,
	})
	if err != nil || scoped.Total != 1 || scoped.Items[0].ID != r2.ID {
		t.Fatalf("PG scoped listing = %+v err=%v, want [r2]", scoped.Items, err)
	}
	if got := pgLiveCount(t, db, `SELECT COUNT(*) FROM asset_references WHERE resource_id = $1 AND substr(kind, 1, 6) = 'scope:'`, r2.ID); got != 2 {
		t.Fatalf("PG scope ledger rows = %d, want 2", got)
	}

	fake.RefSet[r1.ID] = true
	trashed, err := module.TrashResources(ctx, "u1", []string{r1.ID, r2.ID, r3.ID})
	if err != nil {
		t.Fatalf("PG trash: %v", err)
	}
	if len(trashed.Trashed) != 2 || len(trashed.Referenced) != 1 || trashed.Referenced[0] != r1.ID ||
		len(trashed.Outcomes) != 3 || trashed.Outcomes[1].Outcome != api.OutcomeTrashed {
		t.Fatalf("PG trash result = %+v", trashed)
	}
	if used := pgLiveCount(t, db, `SELECT COUNT(*) FROM resources WHERE user_id = 'u1' AND delete_sealed_at <> ''`); used != 2 {
		t.Fatalf("PG sealed rows = %d, want 2", used)
	}
	trashPage, err := module.ListResources(ctx, api.AdminResourceFilter{UserID: "u1", State: api.ResourceStateTrashed})
	if err != nil || trashPage.Total != 2 || trashPage.Items[0].ID != r3.ID || trashPage.Items[0].TrashedAt.IsZero() {
		t.Fatalf("PG trash page = %+v err=%v, want [r3 r2]", trashPage.Items, err)
	}
	active, err := module.ListResources(ctx, api.AdminResourceFilter{UserID: "u1", State: api.ResourceStateActive})
	if err != nil || active.Total != 1 || active.Items[0].ID != r1.ID {
		t.Fatalf("PG active page = %+v err=%v, want [r1]", active.Items, err)
	}

	restored, err := module.RestoreResources(ctx, "u1", []string{r2.ID, r1.ID})
	if err != nil || len(restored.Restored) != 2 || len(restored.Failed) != 0 {
		t.Fatalf("PG restore = %+v err=%v", restored, err)
	}
	if got := pgLiveCount(t, db, `SELECT COUNT(*) FROM resources WHERE id = $1 AND delete_sealed_at = ''`, r2.ID); got != 1 {
		t.Fatalf("PG r2 not unsealed after restore")
	}
	purged, err := module.DeleteResources(ctx, "u1", []string{r2.ID})
	if err != nil || len(purged.Deleted) != 1 || len(purged.Outcomes) != 1 || purged.Outcomes[0].Outcome != api.OutcomeDeleted {
		t.Fatalf("PG purge = %+v err=%v", purged, err)
	}
	if got := pgLiveCount(t, db, `SELECT COUNT(*) FROM asset_references WHERE resource_id = $1`, r2.ID); got != 0 {
		t.Fatalf("PG scope rows left after purge = %d, want 0", got)
	}
	status, err := module.Status(ctx, "u1")
	if err != nil || status.UsedBytes != 400 {
		t.Fatalf("PG used after purge = %d err=%v, want 400", status.UsedBytes, err)
	}

	if err := st.InsertAssetFolder(ctx, api.AssetFolder{ID: "pg-f1", OwnerUserID: "u1", Name: "Inbox", CreatedAt: fake.NowTime}); err != nil {
		t.Fatalf("PG insert folder: %v", err)
	}
	if err := st.InsertAssetFolder(ctx, api.AssetFolder{ID: "pg-f2", OwnerUserID: "u1", ParentID: "pg-f1", Name: "Shots", CreatedAt: fake.NowTime.Add(time.Minute)}); err != nil {
		t.Fatalf("PG insert child folder: %v", err)
	}
	folders, err := module.ListFolders(ctx, "u1", api.AssetFolderFilter{Sort: api.SortNameAsc, PageSize: 1, Page: 2})
	if err != nil || folders.Total != 2 || len(folders.Items) != 1 || folders.Items[0].ID != "pg-f2" {
		t.Fatalf("PG folder page = %+v err=%v, want page 2 [pg-f2]", folders, err)
	}
}
