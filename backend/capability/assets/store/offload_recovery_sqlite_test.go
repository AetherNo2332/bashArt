package store_test

// Offload recovery tests: real SQLite + real migration + real filesystem Local
// port. Three offload state-machine paths used to leave the local copy and its
// budget share behind forever:
//
//	A. a repeated OffloadLocal overwrote the done outbox row with failed;
//	B. a pending job whose resource was deleted was retried as failed forever;
//	C. a failed Remove during done-cleanup pushed the job back into the transfer
//	   branch, where it PUT again and never reached cleanup.
//
// They now end in `removed` (local copy gone, budget freed) or keep a retryable
// `done` row for cleanup without re-entering the transfer path.

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	assets "bashart/backend/capability/assets"
	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/api/contracttest"
	assetsoffload "bashart/backend/capability/assets/offload"
	assetstore "bashart/backend/capability/assets/store"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

// diskLocal is a real-filesystem api.Local for the offload tests: files live
// under a temporary root, Remove can fail a chosen number of times, and both
// whole reads and bounded head reads hit the OS.
type diskLocal struct {
	root string
	free int64

	mu          sync.Mutex
	removeCalls int
	failRemoves int
}

func newDiskLocal(t *testing.T) *diskLocal {
	t.Helper()
	return &diskLocal{root: t.TempDir(), free: 100 << 30}
}

func (d *diskLocal) path(key string) string { return filepath.Join(d.root, filepath.FromSlash(key)) }

func (d *diskLocal) FreeBytes(context.Context, string) (int64, error) { return d.free, nil }

func (d *diskLocal) Read(_ context.Context, key string) ([]byte, error) {
	return os.ReadFile(d.path(key))
}

func (d *diskLocal) ReadHead(_ context.Context, key string, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, errors.New("invalid read limit")
	}
	file, err := os.Open(d.path(key))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, limit))
}

func (d *diskLocal) Remove(_ context.Context, key string) error {
	d.mu.Lock()
	d.removeCalls++
	if d.failRemoves > 0 {
		d.failRemoves--
		d.mu.Unlock()
		return errors.New("disk busy")
	}
	d.mu.Unlock()
	if err := os.Remove(d.path(key)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (d *diskLocal) write(t *testing.T, key string, data []byte) {
	t.Helper()
	full := d.path(key)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func (d *diskLocal) exists(key string) bool {
	_, err := os.Stat(d.path(key))
	return err == nil
}

func (d *diskLocal) failNextRemoves(n int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.failRemoves = n
}

// newSQLiteFixtureWithLocal is newSQLiteFixture with the real-filesystem Local
// port for the offload state-machine tests. (It takes the concrete *diskLocal
// so this external test never names the api.Local port: G3 keeps api ports out
// of non-assembly/non-module code.)
func newSQLiteFixtureWithLocal(t *testing.T, local *diskLocal) *sqliteFixture {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	fake, deps := contracttest.NewFake()
	handle, err := sqldb.Open(db, "sqlite")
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
	return &sqliteFixture{t: t, db: db, store: st, fake: fake, module: module}
}

func seedOffloadResource(t *testing.T, fx *sqliteFixture, local *diskLocal, id, objectKey, localPath string, data []byte) {
	t.Helper()
	if err := fx.store.InsertResource(fx.ctx(), assets.Resource{
		ID: id, UserID: "u1", Kind: "video", ObjectKey: objectKey, StoredBytes: int64(len(data)),
		IngestMode: "store", PlaybackStatus: "ready", PlaybackObjectKey: "playback/" + id,
		UploadKey: "k-" + id, StorageLocation: assets.StorageLocationLocal, CreatedAt: fx.fake.NowTime,
	}); err != nil {
		t.Fatalf("seed %s: %v", id, err)
	}
	local.write(t, localPath, data)
}

func offloadRequest(id, objectKey, localPath string, size int64) assetsoffload.Request {
	return assetsoffload.Request{
		UserID: "u1", ResourceID: id, ObjectKey: objectKey, LocalPath: localPath, Dir: "", Size: size,
	}
}

func (fx *sqliteFixture) jobCount(resourceID, status string) int {
	fx.t.Helper()
	return fx.count(`SELECT COUNT(*) FROM resource_offload_jobs WHERE resource_id = ? AND status = ?`, resourceID, status)
}

// A. A repeated OffloadLocal is a client retry: it must not re-upload, must not
// overwrite the done outbox row with failed, and the done row must still be
// cleaned after retention (local file gone, budget back to zero).
func TestOffloadFix_RepeatedFallbackKeepsDoneAndCleanupFreesBudget(t *testing.T) {
	local := newDiskLocal(t)
	fx := newSQLiteFixtureWithLocal(t, local)
	ctx := fx.ctx()
	data := bytes.Repeat([]byte("a"), 1000)
	seedOffloadResource(t, fx, local, "r1", "objects/u1/r1", "local/r1", data)
	req := offloadRequest("r1", "objects/u1/r1", "local/r1", int64(len(data)))

	first, err := fx.module.OffloadLocal(ctx, req)
	if err != nil || !first.Offloaded {
		t.Fatalf("first offload = %+v, %v; want transferred", first, err)
	}
	if n := fx.jobCount("r1", "done"); n != 1 {
		t.Fatalf("done jobs after first offload = %d, want 1", n)
	}
	// Remove the uploaded object so a second upload is detectable.
	delete(fx.fake.Objects, "objects/u1/r1")

	second, err := fx.module.OffloadLocal(ctx, req)
	if err != nil {
		t.Fatalf("repeated offload: %v", err)
	}
	if !second.Offloaded || second.Reason != "already_transferred" {
		t.Fatalf("repeated offload = %+v, want already_transferred", second)
	}
	if _, ok := fx.fake.Objects["objects/u1/r1"]; ok {
		t.Fatal("repeated OffloadLocal re-uploaded the object")
	}
	if n := fx.jobCount("r1", "done"); n != 1 {
		t.Fatalf("done jobs after repeated offload = %d, want 1 (the done row was overwritten)", n)
	}
	if n := fx.jobCount("r1", "failed"); n != 0 {
		t.Fatalf("failed jobs after repeated offload = %d, want 0", n)
	}
	if n := fx.count(`SELECT COUNT(*) FROM resource_offload_jobs WHERE resource_id = ?`, "r1"); n != 1 {
		t.Fatalf("outbox rows = %d, want 1", n)
	}
	if used, err := fx.store.LocalOffloadBytes(ctx); err != nil || used != int64(len(data)) {
		t.Fatalf("local offload bytes before cleanup = %d, %v; want %d", used, err, len(data))
	}

	fx.advance(16 * time.Minute)
	if n, err := fx.module.DrainOffloads(ctx, "owner-a", 10); err != nil || n != 1 {
		t.Fatalf("cleanup drain = %d, %v; want 1", n, err)
	}
	if local.exists("local/r1") {
		t.Fatal("local copy survived the retention cleanup")
	}
	if n := fx.jobCount("r1", "removed"); n != 1 {
		t.Fatalf("removed jobs = %d, want 1", n)
	}
	if used, err := fx.store.LocalOffloadBytes(ctx); err != nil || used != 0 {
		t.Fatalf("local offload bytes after cleanup = %d, %v; want 0", used, err)
	}
	row, err := fx.store.Resource(ctx, "u1", "r1")
	if err != nil || row.StorageLocation != assets.StorageLocationObjectStorage {
		t.Fatalf("resource after cleanup = %+v, %v; want object_storage", row, err)
	}
}

// B. A pending local fallback whose resource was deleted must not be retried as
// a failed transfer forever: Drain removes the orphan local copy and closes the
// job as removed, freeing the budget, without uploading anything.
func TestOffloadFix_DeletedResourcePendingJobCleansLocalCopy(t *testing.T) {
	local := newDiskLocal(t)
	fx := newSQLiteFixtureWithLocal(t, local)
	ctx := fx.ctx()
	data := bytes.Repeat([]byte("b"), 1000)
	seedOffloadResource(t, fx, local, "r1", "objects/u1/r1", "local/r1", data)
	// An open breaker keeps the bytes local and records a pending job.
	fx.fake.KV["assets:offload:breaker_open"] = 1
	req := offloadRequest("r1", "objects/u1/r1", "local/r1", int64(len(data)))
	res, err := fx.module.OffloadLocal(ctx, req)
	if err != nil || res.Offloaded || res.Reason != "breaker_open" {
		t.Fatalf("offload with breaker open = %+v, %v; want local breaker_open", res, err)
	}
	if n := fx.jobCount("r1", "pending"); n != 1 {
		t.Fatalf("pending jobs = %d, want 1", n)
	}
	if used, err := fx.store.LocalOffloadBytes(ctx); err != nil || used != int64(len(data)) {
		t.Fatalf("local offload bytes before delete = %d, %v; want %d", used, err, len(data))
	}

	// The user deletes the resource while the job is still pending.
	deleted, err := fx.module.DeleteResources(ctx, "u1", []string{"r1"})
	if err != nil || len(deleted.Deleted) != 1 || deleted.Deleted[0] != "r1" {
		t.Fatalf("delete resource = %+v, %v; want r1 deleted", deleted, err)
	}
	delete(fx.fake.KV, "assets:offload:breaker_open")
	fx.advance(16 * time.Minute)
	if n, err := fx.module.DrainOffloads(ctx, "owner-a", 10); err != nil || n != 1 {
		t.Fatalf("drain after resource delete = %d, %v; want 1 cleaned job", n, err)
	}
	if local.exists("local/r1") {
		t.Fatal("orphan local copy survived after its resource was deleted")
	}
	if n := fx.jobCount("r1", "removed"); n != 1 {
		t.Fatalf("removed jobs = %d, want 1", n)
	}
	if n := fx.jobCount("r1", "failed"); n != 0 {
		t.Fatalf("failed jobs = %d, want 0 (the orphan job must not stay retryable)", n)
	}
	if used, err := fx.store.LocalOffloadBytes(ctx); err != nil || used != 0 {
		t.Fatalf("local offload bytes after orphan cleanup = %d, %v; want 0", used, err)
	}
	if _, ok := fx.fake.Objects["objects/u1/r1"]; ok {
		t.Fatal("orphan local copy was uploaded after the resource was deleted")
	}
	if n, err := fx.module.DrainOffloads(ctx, "owner-a", 10); err != nil || n != 0 {
		t.Fatalf("second drain = %d, %v; want 0", n, err)
	}
}

// C. A Remove failure during done-cleanup must keep the job in done with
// backoff and retry cleanup. The old code set it to failed, so the next claim
// entered the transfer branch, uploaded again and never re-cleaned the copy.
func TestOffloadFix_DoneCleanupRemoveFailureKeepsDoneAndRetries(t *testing.T) {
	local := newDiskLocal(t)
	fx := newSQLiteFixtureWithLocal(t, local)
	ctx := fx.ctx()
	data := bytes.Repeat([]byte("c"), 1000)
	seedOffloadResource(t, fx, local, "r1", "objects/u1/r1", "local/r1", data)
	req := offloadRequest("r1", "objects/u1/r1", "local/r1", int64(len(data)))
	if res, err := fx.module.OffloadLocal(ctx, req); err != nil || !res.Offloaded {
		t.Fatalf("offload = %+v, %v", res, err)
	}
	if n := fx.jobCount("r1", "done"); n != 1 {
		t.Fatalf("done jobs = %d, want 1", n)
	}
	// Remove the uploaded object so any re-entered transfer branch is detectable.
	delete(fx.fake.Objects, "objects/u1/r1")

	local.failNextRemoves(1)
	fx.advance(16 * time.Minute)
	n, err := fx.module.DrainOffloads(ctx, "owner-a", 10)
	if err != nil || n != 0 {
		t.Fatalf("cleanup with Remove failing = %d, %v; want 0 processed and no error", n, err)
	}
	if !local.exists("local/r1") {
		t.Fatal("local copy vanished despite Remove failing")
	}
	if got := fx.jobCount("r1", "done"); got != 1 {
		t.Fatalf("done jobs after failed cleanup = %d, want 1 (must stay in done for a cleanup retry)", got)
	}
	if got := fx.jobCount("r1", "failed"); got != 0 {
		t.Fatalf("failed jobs after failed cleanup = %d, want 0 (must not fall back into transfer)", got)
	}
	if used, err := fx.store.LocalOffloadBytes(ctx); err != nil || used != int64(len(data)) {
		t.Fatalf("local offload bytes while done is retrying cleanup = %d, %v; want %d", used, err, len(data))
	}
	if _, ok := fx.fake.Objects["objects/u1/r1"]; ok {
		t.Fatal("cleanup retry fell back into the transfer branch and re-uploaded the object")
	}

	// The first claim used attempts=2 (job attempts 1 + 1) so the backoff is 30 s.
	fx.advance(1 * time.Minute)
	if n, err := fx.module.DrainOffloads(ctx, "owner-a", 10); err != nil || n != 1 {
		t.Fatalf("cleanup retry = %d, %v; want 1 removed", n, err)
	}
	if local.exists("local/r1") {
		t.Fatal("local copy survived the cleanup retry")
	}
	if got := fx.jobCount("r1", "removed"); got != 1 {
		t.Fatalf("removed jobs = %d, want 1", got)
	}
	if used, err := fx.store.LocalOffloadBytes(ctx); err != nil || used != 0 {
		t.Fatalf("local offload bytes after cleanup retry = %d, %v; want 0", used, err)
	}
	if _, ok := fx.fake.Objects["objects/u1/r1"]; ok {
		t.Fatal("cleanup retry uploaded the object")
	}
}

// D. A failed/pending job whose resource already reached object storage is an
// orphan too (e.g. a done row was clobbered by an old binary): Drain removes its
// local copy and closes it as removed without uploading again.
func TestOffloadFix_FailedJobForAlreadyRemoteResourceIsCleaned(t *testing.T) {
	local := newDiskLocal(t)
	fx := newSQLiteFixtureWithLocal(t, local)
	ctx := fx.ctx()
	data := bytes.Repeat([]byte("d"), 500)
	if err := fx.store.InsertResource(ctx, assets.Resource{
		ID: "r2", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/r2", StoredBytes: int64(len(data)),
		IngestMode: "store", PlaybackStatus: "none", UploadKey: "k-r2",
		StorageLocation: assets.StorageLocationObjectStorage, CreatedAt: fx.fake.NowTime,
	}); err != nil {
		t.Fatalf("seed r2: %v", err)
	}
	local.write(t, "local/r2", data)
	if err := fx.store.EnqueueOffloadJob(ctx, api.OffloadJob{
		ID: "off-old", ResourceID: "r2", UserID: "u1", LocalPath: "local/r2",
		Size: int64(len(data)), Status: "failed", Attempts: 1, NextAttemptAt: fx.fake.NowTime,
	}); err != nil {
		t.Fatalf("enqueue failed job: %v", err)
	}
	if used, err := fx.store.LocalOffloadBytes(ctx); err != nil || used != int64(len(data)) {
		t.Fatalf("local offload bytes before cleanup = %d, %v; want %d", used, err, len(data))
	}
	if n, err := fx.module.DrainOffloads(ctx, "owner-a", 10); err != nil || n != 1 {
		t.Fatalf("drain of failed job for a remote resource = %d, %v; want 1 removed", n, err)
	}
	if local.exists("local/r2") {
		t.Fatal("local copy of an already-remote resource survived")
	}
	if got := fx.jobCount("r2", "removed"); got != 1 {
		t.Fatalf("removed jobs = %d, want 1", got)
	}
	if used, err := fx.store.LocalOffloadBytes(ctx); err != nil || used != 0 {
		t.Fatalf("local offload bytes after cleanup = %d, %v; want 0", used, err)
	}
	if _, ok := fx.fake.Objects["objects/u1/r2"]; ok {
		t.Fatal("Drain uploaded a local copy for a resource that was already in object storage")
	}
}
