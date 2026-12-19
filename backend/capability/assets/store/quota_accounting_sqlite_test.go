package store_test

// Quota accounting acceptance tests: quota accounting and the atomic registration commit,
// driven through the real assets.Module over a real SQLite store built by the
// real migration executor. Only the non-database ports (object store, KV,
// clock, id generator, refs) are the in-memory contracttest fake: every quota
// row, reservation, resource and chunk session checked here is a SQLite row.

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	assets "bashart/backend/capability/assets"
	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/api/contracttest"
	assetstore "bashart/backend/capability/assets/store"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

// sqliteFixture wires the real Module to the real store; the fake supplies the
// non-DB ports (objects, KV, clock, ids, refs, storage settings).
type sqliteFixture struct {
	t      *testing.T
	db     *sql.DB
	store  *assetstore.S
	fake   *contracttest.Fake
	module *assets.Module
}

func newSQLiteFixture(t *testing.T) *sqliteFixture {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1) // :memory: is per-connection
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
	module, err := assets.New(deps)
	if err != nil {
		t.Fatalf("new assets module: %v", err)
	}
	return &sqliteFixture{t: t, db: db, store: st, fake: fake, module: module}
}

func (fx *sqliteFixture) ctx() context.Context { return context.Background() }

func (fx *sqliteFixture) grant(userID string, bytes int64) {
	fx.t.Helper()
	if err := fx.module.GrantStorage(fx.ctx(), userID, bytes); err != nil {
		fx.t.Fatalf("grant %d bytes to %s: %v", bytes, userID, err)
	}
}

func (fx *sqliteFixture) status(userID string) assets.QuotaStatus {
	fx.t.Helper()
	st, err := fx.module.Status(fx.ctx(), userID)
	if err != nil {
		fx.t.Fatalf("status of %s: %v", userID, err)
	}
	return st
}

func (fx *sqliteFixture) advance(d time.Duration) {
	fx.t.Helper()
	fx.fake.NowTime = fx.fake.NowTime.Add(d)
}

func (fx *sqliteFixture) count(query string, args ...any) int {
	fx.t.Helper()
	var n int
	if err := fx.db.QueryRow(query, args...).Scan(&n); err != nil {
		fx.t.Fatalf("count %q: %v", query, err)
	}
	return n
}

func (fx *sqliteFixture) usedBytes(userID string) int64 {
	fx.t.Helper()
	var used int64
	if err := fx.db.QueryRow(`SELECT COALESCE(MAX(used_bytes), 0) FROM user_storage_states WHERE user_id = ?`, userID).Scan(&used); err != nil {
		fx.t.Fatalf("read used_bytes: %v", err)
	}
	return used
}

// TestIngest_RefusesOverQuota: once the grace window of a lowered grant has
// expired, all four ingest write paths and ReserveUpload refuse BEFORE moving
// bytes or writing rows: no resource, no used_bytes change, no object, no
// session, no reservation.
func TestIngest_RefusesOverQuota(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1000)

	seed, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k0", TotalSize: 1000, Mode: assets.IngestDirect})
	if err != nil {
		t.Fatalf("seed register: %v", err)
	}
	// Lowering the grant below used_bytes starts the grace clock; eight days
	// later the grace has expired and every write must be refused.
	if err := fx.module.GrantStorage(ctx, "u1", 500); err != nil {
		t.Fatalf("lower grant: %v", err)
	}
	if st := fx.status("u1"); !st.OverLimit || st.OverLimitSince.IsZero() {
		t.Fatalf("grant below usage did not start the grace clock: %+v", st)
	}
	fx.advance(8 * 24 * time.Hour)
	if st := fx.status("u1"); !st.GraceExpired {
		t.Fatalf("grace did not expire after 8 days: %+v", st)
	}

	// A complete-looking session for the chunk completion path: completion must
	// be refused before Join moves the joined object.
	if err := fx.store.InsertSession(ctx, assets.ChunkState{
		SessionID: "s-pre", UserID: "u1", UploadKey: "k4", TotalSize: 100, ChunkSize: assets.ChunkSize,
		Status: "open", Parts: []int32{0}, ReceivedBytes: 100, ExpiresAt: fx.fake.NowTime.Add(time.Hour),
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}

	usedBefore := fx.usedBytes("u1")
	resBefore := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1")
	objBefore := len(fx.fake.Objects)
	sessBefore := fx.count(`SELECT COUNT(*) FROM chunk_upload_sessions WHERE user_id = ?`, "u1")

	if _, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 100, Mode: assets.IngestDirect}); !errors.Is(err, api.ErrOverLimit) {
		t.Fatalf("RegisterDirect: want ErrOverLimit, got %v", err)
	}
	if _, err := fx.module.RegisterStore(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k2", TotalSize: 100, Mode: assets.IngestStore}); !errors.Is(err, api.ErrOverLimit) {
		t.Fatalf("RegisterStore: want ErrOverLimit, got %v", err)
	}
	if _, err := fx.module.UploadChunk(ctx, assets.ChunkRequest{UserID: "u1", UploadKey: "k3", TotalSize: 100, Data: make([]byte, 100)}); !errors.Is(err, api.ErrOverLimit) {
		t.Fatalf("UploadChunk: want ErrOverLimit, got %v", err)
	}
	if _, err := fx.module.CompleteChunk(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k4", TotalSize: 100}); !errors.Is(err, api.ErrOverLimit) {
		t.Fatalf("CompleteChunk: want ErrOverLimit, got %v", err)
	}
	if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k5", TotalSize: 100, Mode: assets.IngestDirect}); !errors.Is(err, api.ErrOverLimit) {
		t.Fatalf("ReserveUpload: want ErrOverLimit, got %v", err)
	}

	// Refused: no resource row, used_bytes unchanged, no byte moved, no session
	// opened, no reservation recorded.
	if got := fx.usedBytes("u1"); got != usedBefore {
		t.Fatalf("used_bytes changed on refused writes: %d -> %d", usedBefore, got)
	}
	if got := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); got != resBefore {
		t.Fatalf("resource rows changed on refused writes: %d -> %d", resBefore, got)
	}
	if n := fx.count(`SELECT COUNT(*) FROM resources WHERE upload_key IN ('k1','k2','k3','k4','k5')`); n != 0 {
		t.Fatalf("a refused upload created %d resource rows", n)
	}
	if len(fx.fake.Objects) != objBefore {
		t.Fatalf("bytes moved on refused writes: %d -> %d objects", objBefore, len(fx.fake.Objects))
	}
	if n := fx.count(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ?`, "u1"); n != 0 {
		t.Fatalf("refused ReserveUpload left %d reservation rows", n)
	}
	if got := fx.count(`SELECT COUNT(*) FROM chunk_upload_sessions WHERE user_id = ?`, "u1"); got != sessBefore {
		t.Fatalf("session rows changed on refused uploads: %d -> %d", sessBefore, got)
	}
	if st := fx.status("u1"); st.UsedBytes != usedBefore || st.ReservedBytes != 0 {
		t.Fatalf("status after refused writes = %+v", st)
	}
	if seed.ID == "" {
		t.Fatal("seed resource has no id")
	}
}

// TestReservation_ConsumedExactlyOnce: a reservation is bound to its upload
// identity and is consumed in the registration transaction. A retried
// registration must neither consume a second time nor add usage twice, and a
// second upload's reservation is untouched.
func TestReservation_ConsumedExactlyOnce(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1<<20)

	r1, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: assets.IngestDirect})
	if err != nil {
		t.Fatalf("reserve k1: %v", err)
	}
	if r1.ID == "" || r1.UploadKey != "k1" || r1.Size != 1000 {
		t.Fatalf("reservation = %+v", r1)
	}
	again, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: assets.IngestDirect})
	if err != nil || again.ID != r1.ID {
		t.Fatalf("re-reserve was not idempotent: %+v, %v", again, err)
	}
	if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k2", TotalSize: 500, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("reserve k2: %v", err)
	}
	if n := fx.count(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ?`, "u1"); n != 2 {
		t.Fatalf("reservation rows = %d, want 2", n)
	}
	if st := fx.status("u1"); st.ReservedBytes != 1500 || st.UsedBytes != 0 {
		t.Fatalf("status after reserves = %+v, want reserved 1500 / used 0", st)
	}

	direct, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: assets.IngestDirect})
	if err != nil {
		t.Fatalf("register k1: %v", err)
	}
	// k1's reservation is consumed; k2's is still live.
	if st := fx.status("u1"); st.UsedBytes != 1000 || st.ReservedBytes != 500 {
		t.Fatalf("after consuming k1: used/reserved = %d/%d, want 1000/500", st.UsedBytes, st.ReservedBytes)
	}
	if _, err := fx.store.Reservation(ctx, "u1", "k1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("consumed reservation row is still readable: %v", err)
	}
	if n := fx.count(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ?`, "u1"); n != 1 {
		t.Fatalf("reservation rows after consume = %d, want 1", n)
	}

	// Retried registration: same resource, no second charge, no second consume.
	retry, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: assets.IngestDirect})
	if err != nil || retry.ID != direct.ID {
		t.Fatalf("retried register = %+v, %v (want %s)", retry, err, direct.ID)
	}
	if st := fx.status("u1"); st.UsedBytes != 1000 || st.ReservedBytes != 500 {
		t.Fatalf("after retry: used/reserved = %d/%d, want 1000/500", st.UsedBytes, st.ReservedBytes)
	}

	// The chunk path consumes its reservation the same way, in its commit.
	if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k3", TotalSize: 300, Mode: assets.IngestChunk}); err != nil {
		t.Fatalf("reserve k3: %v", err)
	}
	if _, err := fx.module.UploadChunk(ctx, assets.ChunkRequest{UserID: "u1", UploadKey: "k3", TotalSize: 300, Data: make([]byte, 300)}); err != nil {
		t.Fatalf("upload chunk k3: %v", err)
	}
	if st := fx.status("u1"); st.ReservedBytes != 800 || st.UsedBytes != 1000 {
		t.Fatalf("after chunk upload: used/reserved = %d/%d, want 1000/800", st.UsedBytes, st.ReservedBytes)
	}
	chunkRes, err := fx.module.CompleteChunk(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k3", TotalSize: 300})
	if err != nil {
		t.Fatalf("complete k3: %v", err)
	}
	if st := fx.status("u1"); st.UsedBytes != 1300 || st.ReservedBytes != 500 {
		t.Fatalf("after consuming k3: used/reserved = %d/%d, want 1300/500", st.UsedBytes, st.ReservedBytes)
	}
	if _, err := fx.store.Reservation(ctx, "u1", "k3"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("consumed chunk reservation row is still readable: %v", err)
	}
	// Re-completing returns the same resource and consumes nothing again.
	againChunk, err := fx.module.CompleteChunk(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k3", TotalSize: 300})
	if err != nil || againChunk.ID != chunkRes.ID {
		t.Fatalf("re-complete = %+v, %v (want %s)", againChunk, err, chunkRes.ID)
	}
	if st := fx.status("u1"); st.UsedBytes != 1300 || st.ReservedBytes != 500 {
		t.Fatalf("after re-complete: used/reserved = %d/%d, want 1300/500", st.UsedBytes, st.ReservedBytes)
	}
	if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 2 {
		t.Fatalf("resources = %d, want 2", n)
	}
	if n := fx.count(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ?`, "u1"); n != 1 {
		t.Fatalf("reservation rows = %d, want 1 (only k2)", n)
	}
}

// TestDeleteReclaimsUsedBytes: deletion returns the bytes to the grant and
// clears the over-limit clock, and a repeated delete never reclaims twice.
func TestDeleteReclaimsUsedBytes(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1000)

	// 1200 bytes on a 1000 byte grant: the first breach is admitted and starts
	// the grace clock.
	res, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1200, Mode: assets.IngestDirect})
	if err != nil {
		t.Fatalf("register over the grant (first breach): %v", err)
	}
	fx.fake.Objects[res.ObjectKey] = []byte("stored bytes")
	if st := fx.status("u1"); st.UsedBytes != 1200 || !st.OverLimit || st.OverLimitSince.IsZero() {
		t.Fatalf("seed status = %+v", st)
	}

	result, err := fx.module.DeleteResources(ctx, "u1", []string{res.ID})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(result.Deleted) != 1 || result.Deleted[0] != res.ID || len(result.Failed) != 0 {
		t.Fatalf("delete result = %+v", result)
	}
	st := fx.status("u1")
	if st.UsedBytes != 0 || st.ReservedBytes != 0 || st.OverLimit || !st.OverLimitSince.IsZero() || st.GraceExpired {
		t.Fatalf("after delete: status = %+v, want used 0, no over-limit, no grace clock", st)
	}
	if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 0 {
		t.Fatalf("resource rows after delete = %d", n)
	}
	if n := fx.count(`SELECT COUNT(*) FROM user_storage_states WHERE user_id = ? AND over_limit_since IS NOT NULL`, "u1"); n != 0 {
		t.Fatalf("over_limit_since was not cleared: %d rows", n)
	}
	if _, ok := fx.fake.Objects[res.ObjectKey]; ok {
		t.Fatal("physical object survived the delete")
	}

	// A repeated delete is idempotent: no error, no second reclaim, used stays 0.
	result, err = fx.module.DeleteResources(ctx, "u1", []string{res.ID})
	if err != nil || len(result.Deleted) != 0 || len(result.Failed) != 0 {
		t.Fatalf("second delete = %+v, %v", result, err)
	}
	if got := fx.usedBytes("u1"); got != 0 {
		t.Fatalf("used_bytes after repeated delete = %d, want 0", got)
	}
}

// TestGrantedZero_DoesNotAllowAll: a missing or zero user_storage_grants row
// selects the finite default base grant. It is not unlimited: once the grace
// window of the first breach has expired, a one-byte write is refused.
func TestGrantedZero_DoesNotAllowAll(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	if assets.DefaultStorageGrantBytes <= 0 {
		t.Fatalf("DefaultStorageGrantBytes = %d, must be a finite positive grant", assets.DefaultStorageGrantBytes)
	}

	// No grant row at all: the status reports the finite default, not zero.
	if st := fx.status("u1"); st.GrantedBytes != assets.DefaultStorageGrantBytes {
		t.Fatalf("granted bytes without a row = %d, want the default %d", st.GrantedBytes, assets.DefaultStorageGrantBytes)
	}
	// An explicit zero row is the same finite default.
	if _, err := fx.db.Exec(`INSERT INTO user_storage_grants (user_id, granted_bytes, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		"u0", int64(0), "2026-12-14T09:00:00.000000000Z", "2026-12-14T09:00:00.000000000Z"); err != nil {
		t.Fatalf("seed zero grant: %v", err)
	}
	if st := fx.status("u0"); st.GrantedBytes != assets.DefaultStorageGrantBytes {
		t.Fatalf("granted bytes with a zero row = %d, want the default %d", st.GrantedBytes, assets.DefaultStorageGrantBytes)
	}

	// The default grant equals the daily upload budget, so breaching it takes two
	// days on the default base: 19 GiB today, then 2 GiB tomorrow. The second
	// write is the one permitted first breach and starts the grace clock.
	dayOne := assets.DefaultStorageGrantBytes - (1 << 30)
	if _, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "day1", TotalSize: dayOne, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("day-1 register inside the default grant: %v", err)
	}
	if st := fx.status("u1"); st.UsedBytes != dayOne || st.OverLimit {
		t.Fatalf("after day-1 register: %+v", st)
	}
	fx.advance(24 * time.Hour) // next UTC day: the daily upload budget resets
	seed, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "day2", TotalSize: 2 << 30, Mode: assets.IngestDirect})
	if err != nil {
		t.Fatalf("first breach should be admitted: %v", err)
	}
	st := fx.status("u1")
	if !st.OverLimit || st.OverLimitSince.IsZero() {
		t.Fatalf("first breach past the default did not start the grace clock: %+v", st)
	}
	fx.advance(8 * 24 * time.Hour)
	if !fx.status("u1").GraceExpired {
		t.Fatalf("grace did not expire after 8 days: %+v", fx.status("u1"))
	}

	usedBefore := fx.usedBytes("u1")
	if _, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "small", TotalSize: 1, Mode: assets.IngestDirect}); !errors.Is(err, api.ErrOverLimit) {
		t.Fatalf("granted=0 behaved as unlimited after grace: %v", err)
	}
	if err := fx.module.CanWrite(ctx, "u1", 1); !errors.Is(err, api.ErrOverLimit) {
		t.Fatalf("CanWrite after grace: want ErrOverLimit, got %v", err)
	}
	if got := fx.usedBytes("u1"); got != usedBefore {
		t.Fatalf("used_bytes moved on the refused write: %d -> %d", usedBefore, got)
	}
	if n := fx.count(`SELECT COUNT(*) FROM resources WHERE upload_key = ?`, "small"); n != 0 {
		t.Fatalf("refused write created %d resource rows", n)
	}
	if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 2 {
		t.Fatalf("resources for u1 = %d, want 2", n)
	}
	if seed.ID == "" {
		t.Fatal("seed resource has no id")
	}

	// A fresh zero-grant user is bounded by the same default: a small write fits.
	if _, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u2", UploadKey: "ok", TotalSize: 1024, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("default grant should admit a small write: %v", err)
	}
	if st := fx.status("u2"); st.GrantedBytes != assets.DefaultStorageGrantBytes {
		t.Fatalf("u2 granted bytes = %d, want the default", st.GrantedBytes)
	}
}

// TestCommitUsageAndResourceInsertAtomic: the resource row, used_bytes and the
// reservation consumption are one transaction. A fault injected on either the
// usage write or the reservation delete must leave every table untouched; the
// retry after the fault clears commits everything exactly once.
func TestCommitUsageAndResourceInsertAtomic(t *testing.T) {
	t.Run("usage failure rolls back the resource insert", func(t *testing.T) {
		fx := newSQLiteFixture(t)
		ctx := fx.ctx()
		fx.grant("u1", 1<<20)
		if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: assets.IngestDirect}); err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if _, err := fx.db.Exec(`CREATE TRIGGER fail_usage BEFORE INSERT ON user_storage_states BEGIN SELECT RAISE(ABORT, 'injected usage failure'); END`); err != nil {
			t.Fatalf("create trigger: %v", err)
		}

		_, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: assets.IngestDirect})
		if err == nil {
			t.Fatal("registration succeeded although the usage write was injected to fail")
		}
		if !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("error = %v, want ErrStoreUnavailable", err)
		}
		if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 0 {
			t.Fatalf("resource row survived a failed usage commit: %d row(s)", n)
		}
		st := fx.status("u1")
		if st.UsedBytes != 0 {
			t.Fatalf("used_bytes changed although the transaction failed: %+v", st)
		}
		if st.ReservedBytes != 1000 {
			t.Fatalf("reservation lost after the failed commit: %+v", st)
		}
		if _, err := fx.store.Reservation(ctx, "u1", "k1"); err != nil {
			t.Fatalf("reservation row lost after the failed commit: %v", err)
		}

		// The fault is gone: the retry commits the row and the usage together.
		if _, err := fx.db.Exec(`DROP TRIGGER fail_usage`); err != nil {
			t.Fatalf("drop trigger: %v", err)
		}
		if _, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: assets.IngestDirect}); err != nil {
			t.Fatalf("retry after the fault: %v", err)
		}
		st = fx.status("u1")
		if st.UsedBytes != 1000 || st.ReservedBytes != 0 {
			t.Fatalf("after retry: used/reserved = %d/%d, want 1000/0", st.UsedBytes, st.ReservedBytes)
		}
		if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 1 {
			t.Fatalf("resources after retry = %d, want 1", n)
		}
	})

	t.Run("reservation consumption failure rolls back resource and usage", func(t *testing.T) {
		fx := newSQLiteFixture(t)
		ctx := fx.ctx()
		fx.grant("u1", 1<<20)
		if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: assets.IngestDirect}); err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if _, err := fx.db.Exec(`CREATE TRIGGER fail_consume BEFORE DELETE ON upload_reservations BEGIN SELECT RAISE(ABORT, 'injected reservation failure'); END`); err != nil {
			t.Fatalf("create trigger: %v", err)
		}

		_, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: assets.IngestDirect})
		if err == nil {
			t.Fatal("registration succeeded although the reservation delete was injected to fail")
		}
		if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 0 {
			t.Fatalf("resource row survived a failed reservation consumption: %d row(s)", n)
		}
		if got := fx.usedBytes("u1"); got != 0 {
			t.Fatalf("used_bytes survived a failed reservation consumption: %d", got)
		}
		if st := fx.status("u1"); st.ReservedBytes != 1000 {
			t.Fatalf("reservation changed after the failed commit: %+v", st)
		}
		if _, err := fx.store.Reservation(ctx, "u1", "k1"); err != nil {
			t.Fatalf("reservation row lost after the failed commit: %v", err)
		}

		if _, err := fx.db.Exec(`DROP TRIGGER fail_consume`); err != nil {
			t.Fatalf("drop trigger: %v", err)
		}
		if _, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: assets.IngestDirect}); err != nil {
			t.Fatalf("retry after the fault: %v", err)
		}
		st := fx.status("u1")
		if st.UsedBytes != 1000 || st.ReservedBytes != 0 {
			t.Fatalf("after retry: used/reserved = %d/%d, want 1000/0", st.UsedBytes, st.ReservedBytes)
		}
		if _, err := fx.store.Reservation(ctx, "u1", "k1"); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("reservation still present after the retry: %v", err)
		}
	})

	t.Run("unique upload key conflict rolls back usage and reservation", func(t *testing.T) {
		fx := newSQLiteFixture(t)
		ctx := fx.ctx()
		fx.grant("u1", 1<<20)
		// A live reservation exists for (u1, k1), then a competing row takes the
		// unique (user_id, upload_key) index before this commit. A second commit
		// for k1 hits the unique index and must leave used_bytes and the
		// reservation exactly as they were.
		if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: assets.IngestDirect}); err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if err := fx.store.InsertResource(ctx, assets.Resource{
			ID: "seed", UserID: "u1", Kind: "file", ObjectKey: "objects/u1/seed", StoredBytes: 10,
			IngestMode: "direct", UploadKey: "k1", CreatedAt: fx.fake.NowTime,
		}); err != nil {
			t.Fatalf("seed resource: %v", err)
		}
		err := fx.store.CommitResource(ctx, assets.Resource{
			ID: "loser", UserID: "u1", Kind: "file", ObjectKey: "objects/u1/loser", StoredBytes: 1000,
			IngestMode: "direct", UploadKey: "k1", CreatedAt: fx.fake.NowTime,
		}, fx.fake.NowTime)
		if err == nil {
			t.Fatal("a duplicate (user_id, upload_key) commit succeeded")
		}
		if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 1 {
			t.Fatalf("resources after the losing commit = %d, want 1", n)
		}
		if got := fx.usedBytes("u1"); got != 0 {
			t.Fatalf("used_bytes moved by a rolled-back commit: %d", got)
		}
		if _, err := fx.store.Reservation(ctx, "u1", "k1"); err != nil {
			t.Fatalf("reservation consumed by a rolled-back commit: %v", err)
		}
	})
}

// TestCompleteChunk_RejectsIncompleteBytes: every part index may be present
// while fewer bytes than total_size were uploaded. Completion must refuse
// before Join, before registration and before any usage is committed.
func TestCompleteChunk_RejectsIncompleteBytes(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 64<<20)

	total := int64(16 << 20)
	if _, err := fx.module.UploadChunk(ctx, assets.ChunkRequest{
		UserID: "u1", UploadKey: "k1", TotalSize: total, Index: 0, Data: make([]byte, 8<<20),
	}); err != nil {
		t.Fatalf("upload chunk 0: %v", err)
	}
	// The last chunk is 1 byte: both part indices are present, but 8 MiB - 1
	// bytes are missing from the declared total.
	state, err := fx.module.UploadChunk(ctx, assets.ChunkRequest{
		UserID: "u1", UploadKey: "k1", TotalSize: total, Index: 1, Data: make([]byte, 1),
	})
	if err != nil {
		t.Fatalf("upload chunk 1: %v", err)
	}
	if len(state.Parts) != 2 || state.ReceivedBytes != (8<<20)+1 {
		t.Fatalf("session = parts %v / received %d, want both parts and 8388609 bytes", state.Parts, state.ReceivedBytes)
	}

	objBefore := len(fx.fake.Objects)
	if _, err := fx.module.CompleteChunk(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: total}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("incomplete bytes: want ErrInvalidInput, got %v", err)
	}
	if _, err := fx.module.CompleteChunk(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 0}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("total_size=0: want ErrInvalidInput, got %v", err)
	}
	if len(fx.fake.Objects) != objBefore {
		t.Fatalf("CompleteChunk joined an incomplete upload: %d -> %d objects", objBefore, len(fx.fake.Objects))
	}
	if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 0 {
		t.Fatalf("incomplete upload registered %d resource rows", n)
	}
	if st := fx.status("u1"); st.UsedBytes != 0 || st.ReservedBytes != 0 {
		t.Fatalf("incomplete upload moved quota state: %+v", st)
	}
	// The session stays open and untouched so the client can upload the rest.
	session, err := fx.store.Session(ctx, "u1", "k1")
	if err != nil {
		t.Fatalf("read session: %v", err)
	}
	if session.Status != "open" || session.ReceivedBytes != (8<<20)+1 {
		t.Fatalf("session mutated by the refused complete: %+v", session)
	}
}

// TestExpiredSession_IsCleanedAndKeyReusable: an expired chunk session is
// deleted (row and part objects) when its upload_key is used again, and the
// key opens a fresh session instead of failing forever on the unique index.
func TestExpiredSession_IsCleanedAndKeyReusable(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1<<20)

	first, err := fx.module.UploadChunk(ctx, assets.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: 100, Data: make([]byte, 100)})
	if err != nil {
		t.Fatalf("first chunk: %v", err)
	}
	oldPart := "chunks/" + first.SessionID + "/0"
	if _, ok := fx.fake.Objects[oldPart]; !ok {
		t.Fatalf("first chunk not stored: %v", fx.fake.Objects)
	}

	fx.advance(assets.ChunkSessionTTL + time.Minute)
	second, err := fx.module.UploadChunk(ctx, assets.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: 100, Data: make([]byte, 100)})
	if err != nil {
		t.Fatalf("upload_key could not be reopened after expiry: %v", err)
	}
	if second.SessionID == first.SessionID || second.SessionID == "" {
		t.Fatalf("expired session was reused: %+v vs %+v", second, first)
	}
	if _, ok := fx.fake.Objects[oldPart]; ok {
		t.Fatal("expired session's part object survived")
	}
	if _, ok := fx.fake.Objects["chunks/"+second.SessionID+"/0"]; !ok {
		t.Fatalf("new chunk not stored: %v", fx.fake.Objects)
	}
	if n := fx.count(`SELECT COUNT(*) FROM chunk_upload_sessions WHERE user_id = ?`, "u1"); n != 1 {
		t.Fatalf("session rows = %d, want 1 (the expired row is gone)", n)
	}
	row, err := fx.store.Session(ctx, "u1", "k1")
	if err != nil || row.SessionID != second.SessionID {
		t.Fatalf("session row after reopen = %+v, %v", row, err)
	}
}

// TestReleaseUpload_RestoresReservedAndDaily: releasing an uncommitted
// reservation removes it from capacity and from the shared day counter, and a
// repeat release is a no-op.
func TestReleaseUpload_RestoresReservedAndDaily(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1<<20)

	if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if st := fx.status("u1"); st.ReservedBytes != 1000 || st.DailyUsedBytes != 1000 {
		t.Fatalf("after reserve: reserved/daily = %d/%d, want 1000/1000", st.ReservedBytes, st.DailyUsedBytes)
	}
	if err := fx.module.ReleaseUpload(ctx, "u1", "k1"); err != nil {
		t.Fatalf("release: %v", err)
	}
	if st := fx.status("u1"); st.ReservedBytes != 0 || st.DailyUsedBytes != 0 {
		t.Fatalf("after release: reserved/daily = %d/%d, want 0/0", st.ReservedBytes, st.DailyUsedBytes)
	}
	if n := fx.count(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ?`, "u1"); n != 0 {
		t.Fatalf("reservation rows after release = %d", n)
	}
	// Repeating the release is a no-op, and the upload_key can reserve again.
	if err := fx.module.ReleaseUpload(ctx, "u1", "k1"); err != nil {
		t.Fatalf("second release: %v", err)
	}
	again, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: assets.IngestDirect})
	if err != nil || again.ID == "" {
		t.Fatalf("reserve after release = %+v, %v", again, err)
	}
	if st := fx.status("u1"); st.ReservedBytes != 1000 || st.DailyUsedBytes != 1000 {
		t.Fatalf("after second reserve: reserved/daily = %d/%d, want 1000/1000", st.ReservedBytes, st.DailyUsedBytes)
	}
}

// TestReleaseUpload_IsScopedToTheUser: the same upload_key on two accounts is
// two independent reservations. Releasing u1's reservation removes only u1's
// row and subtracts only u1's bytes; u2's reservation and daily usage stay
// intact, and repeating u1's release never rolls u2's day counter back again.
func TestReleaseUpload_IsScopedToTheUser(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1<<20)
	fx.grant("u2", 1<<20)

	if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "shared", TotalSize: 300, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("reserve u1: %v", err)
	}
	if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u2", UploadKey: "shared", TotalSize: 500, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("reserve u2: %v", err)
	}
	if st := fx.status("u1"); st.ReservedBytes != 300 || st.DailyUsedBytes != 300 {
		t.Fatalf("u1 before release: reserved/daily = %d/%d, want 300/300", st.ReservedBytes, st.DailyUsedBytes)
	}
	if st := fx.status("u2"); st.ReservedBytes != 500 || st.DailyUsedBytes != 500 {
		t.Fatalf("u2 before release: reserved/daily = %d/%d, want 500/500", st.ReservedBytes, st.DailyUsedBytes)
	}

	if err := fx.module.ReleaseUpload(ctx, "u1", "shared"); err != nil {
		t.Fatalf("release u1: %v", err)
	}
	if st := fx.status("u1"); st.ReservedBytes != 0 || st.DailyUsedBytes != 0 {
		t.Fatalf("u1 after release: reserved/daily = %d/%d, want 0/0", st.ReservedBytes, st.DailyUsedBytes)
	}
	if st := fx.status("u2"); st.ReservedBytes != 500 || st.DailyUsedBytes != 500 {
		t.Fatalf("u2 after u1's release: reserved/daily = %d/%d, want 500/500", st.ReservedBytes, st.DailyUsedBytes)
	}
	if n := fx.count(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ? AND upload_key = ?`, "u2", "shared"); n != 1 {
		t.Fatalf("u2 reservation rows = %d, want 1", n)
	}

	// Repeating u1's release is a no-op: u2's bytes and the day counter must not
	// be rolled back a second time.
	if err := fx.module.ReleaseUpload(ctx, "u1", "shared"); err != nil {
		t.Fatalf("repeat release u1: %v", err)
	}
	if st := fx.status("u2"); st.ReservedBytes != 500 || st.DailyUsedBytes != 500 {
		t.Fatalf("u2 after repeated u1 release: reserved/daily = %d/%d, want 500/500", st.ReservedBytes, st.DailyUsedBytes)
	}

	// u2's own release then clears only u2.
	if err := fx.module.ReleaseUpload(ctx, "u2", "shared"); err != nil {
		t.Fatalf("release u2: %v", err)
	}
	if st := fx.status("u2"); st.ReservedBytes != 0 || st.DailyUsedBytes != 0 {
		t.Fatalf("u2 after release: reserved/daily = %d/%d, want 0/0", st.ReservedBytes, st.DailyUsedBytes)
	}
	if n := fx.count(`SELECT COUNT(*) FROM upload_reservations`); n != 0 {
		t.Fatalf("reservation rows after both releases = %d, want 0", n)
	}
}

// TestGrantStorage_RaisesCapacityAndClearsClock: GrantStorage is the write path
// to user_storage_grants. Raising it above usage clears the over-limit clock;
// zero resets to the default; invalid input is refused.
func TestGrantStorage_RaisesCapacityAndClearsClock(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1000)
	if _, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1200, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("register: %v", err)
	}
	fx.advance(8 * 24 * time.Hour)
	if st := fx.status("u1"); !st.OverLimit || !st.GraceExpired {
		t.Fatalf("seed over-limit status = %+v", st)
	}
	if err := fx.module.CanWrite(ctx, "u1", 1); !errors.Is(err, api.ErrOverLimit) {
		t.Fatalf("want ErrOverLimit before raising the grant, got %v", err)
	}

	if err := fx.module.GrantStorage(ctx, "u1", 5000); err != nil {
		t.Fatalf("raise grant: %v", err)
	}
	st := fx.status("u1")
	if st.GrantedBytes != 5000 || st.OverLimit || !st.OverLimitSince.IsZero() {
		t.Fatalf("after raising the grant: %+v", st)
	}
	if err := fx.module.CanWrite(ctx, "u1", 1); err != nil {
		t.Fatalf("write still refused after raising the grant: %v", err)
	}
	if _, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k2", TotalSize: 100, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("register after raising the grant: %v", err)
	}

	// Zero resets the user to the finite default base grant (never unlimited).
	if err := fx.module.GrantStorage(ctx, "u1", 0); err != nil {
		t.Fatalf("reset grant: %v", err)
	}
	if got := fx.status("u1").GrantedBytes; got != assets.DefaultStorageGrantBytes {
		t.Fatalf("granted bytes after reset = %d, want the default %d", got, assets.DefaultStorageGrantBytes)
	}

	if err := fx.module.GrantStorage(ctx, "", 10); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("empty user: want ErrInvalidInput, got %v", err)
	}
	if err := fx.module.GrantStorage(ctx, "u1", -1); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("negative grant: want ErrInvalidInput, got %v", err)
	}
}

// TestRetryDeletions_ReclaimsUsedBytesOnSuccess: a resource whose physical
// delete failed keeps its bytes charged; the outbox retry reclaims them exactly
// once when it succeeds, and a later sweep cannot subtract them again.
func TestRetryDeletions_ReclaimsUsedBytesOnSuccess(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1000)

	res, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 500, Mode: assets.IngestDirect})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	fx.fake.Objects[res.ObjectKey] = []byte("bytes")
	fx.fake.DeleteErr = errors.New("oss down")
	result, err := fx.module.DeleteResources(ctx, "u1", []string{res.ID})
	if err != nil || len(result.Failed) != 1 || len(result.Deleted) != 0 {
		t.Fatalf("failed delete = %+v, %v", result, err)
	}
	if got := fx.usedBytes("u1"); got != 500 {
		t.Fatalf("used_bytes after a failed physical delete = %d, want 500 (bytes still stored)", got)
	}
	if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 1 {
		t.Fatalf("resource rows after a failed physical delete = %d, want 1", n)
	}

	fx.fake.DeleteErr = nil
	fx.advance(16 * time.Second)
	retried, err := fx.module.RetryDeletions(ctx, "owner-a", 32)
	if err != nil || retried != 1 {
		t.Fatalf("retry = %d, %v; want 1", retried, err)
	}
	if got := fx.usedBytes("u1"); got != 0 {
		t.Fatalf("used_bytes after the outbox delete = %d, want 0", got)
	}
	if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 0 {
		t.Fatalf("resource rows after the outbox delete = %d", n)
	}
	// A second sweep finds nothing; it must not reclaim a second time.
	again, err := fx.module.RetryDeletions(ctx, "owner-b", 32)
	if err != nil || again != 0 {
		t.Fatalf("second sweep = %d, %v; want 0", again, err)
	}
	if got := fx.usedBytes("u1"); got != 0 {
		t.Fatalf("used_bytes after a repeated sweep = %d, want 0", got)
	}
}

// TestIngest_ReservedUploadIsNotDoubleCounted (fix C1): a live reservation is
// already counted in ReservedBytes and DailyUsedBytes. Ingest's CanWrite must
// therefore only ask about the bytes the reservation does not cover; asking for
// the full TotalSize charged the same bytes twice and, under the default 20 GiB
// grant / 20 GiB daily budget, refused valid reserved uploads.
func TestIngest_ReservedUploadIsNotDoubleCounted(t *testing.T) {
	t.Run("reserve_12GiB_then_register_direct", func(t *testing.T) {
		fx := newSQLiteFixture(t)
		ctx := fx.ctx()
		const size = int64(12) << 30
		req := assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: size, Mode: assets.IngestDirect}
		if _, err := fx.module.ReserveUpload(ctx, req); err != nil {
			t.Fatalf("reserve 12GiB: %v", err)
		}
		if st := fx.status("u1"); st.ReservedBytes != size || st.DailyUsedBytes != size {
			t.Fatalf("after reserve: %+v", st)
		}
		got, err := fx.module.RegisterDirect(ctx, req)
		if err != nil {
			t.Fatalf("a reserved upload within the default grant was refused at registration: %v", err)
		}
		if got.StoredBytes != size {
			t.Fatalf("stored bytes = %d, want %d", got.StoredBytes, size)
		}
		st := fx.status("u1")
		if st.UsedBytes != size || st.ReservedBytes != 0 || st.DailyUsedBytes != size {
			t.Fatalf("after register: used/reserved/daily = %d/%d/%d, want %d/0/%d",
				st.UsedBytes, st.ReservedBytes, st.DailyUsedBytes, size, size)
		}
		if st.GrantedBytes != assets.DefaultStorageGrantBytes {
			t.Fatalf("granted = %d, want the default %d", st.GrantedBytes, assets.DefaultStorageGrantBytes)
		}
	})

	t.Run("two_8GiB_reservations_then_register_both", func(t *testing.T) {
		fx := newSQLiteFixture(t)
		ctx := fx.ctx()
		const size = int64(8) << 30
		for _, k := range []string{"k1", "k2"} {
			if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: k, TotalSize: size, Mode: assets.IngestDirect}); err != nil {
				t.Fatalf("reserve %s: %v", k, err)
			}
		}
		first, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: size, Mode: assets.IngestDirect})
		if err != nil {
			t.Fatalf("registering the first reserved upload was refused: %v", err)
		}
		second, err := fx.module.RegisterStore(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k2", TotalSize: size, Mode: assets.IngestStore})
		if err != nil {
			t.Fatalf("registering the second reserved upload was refused: %v", err)
		}
		if first.ID == "" || second.ID == "" {
			t.Fatalf("resources missing ids: %q %q", first.ID, second.ID)
		}
		st := fx.status("u1")
		if st.UsedBytes != 2*size || st.ReservedBytes != 0 || st.DailyUsedBytes != 2*size {
			t.Fatalf("after both registers: used/reserved/daily = %d/%d/%d, want %d/0/%d",
				st.UsedBytes, st.ReservedBytes, st.DailyUsedBytes, 2*size, 2*size)
		}
	})

	t.Run("chunk_upload_with_live_reservation", func(t *testing.T) {
		fx := newSQLiteFixture(t)
		ctx := fx.ctx()
		const total = int64(12) << 30
		if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Mode: assets.IngestChunk}); err != nil {
			t.Fatalf("reserve 12GiB: %v", err)
		}
		// The reservation covers the whole upload, so CanWrite must not add
		// another 12 GiB to the 20 GiB day. The first two 8 MiB chunks (of 1536)
		// exercise both the open-session and the live-session admission branch.
		for _, index := range []int32{0, 1} {
			state, err := fx.module.UploadChunk(ctx, assets.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Index: index, Data: make([]byte, 8<<20)})
			if err != nil {
				t.Fatalf("chunk %d of a reserved upload was refused: %v", index, err)
			}
			if len(state.Parts) != int(index)+1 {
				t.Fatalf("after chunk %d: parts = %v", index, state.Parts)
			}
		}
		if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 0 {
			t.Fatalf("in-flight upload created %d resource rows", n)
		}
		if st := fx.status("u1"); st.UsedBytes != 0 || st.ReservedBytes != total {
			t.Fatalf("after two chunks: used/reserved = %d/%d, want 0/%d", st.UsedBytes, st.ReservedBytes, total)
		}
	})

	t.Run("complete_chunk_with_live_reservation", func(t *testing.T) {
		fx := newSQLiteFixture(t)
		ctx := fx.ctx()
		const total = int64(12) << 30
		// A fully received 12 GiB session (1536 x 8 MiB): the admission check is
		// what is under test, so the parts live only in the session row.
		parts := make([]int32, 0, 1536)
		sizes := make(map[int32]int64, 1536)
		for i := int32(0); i < 1536; i++ {
			parts = append(parts, i)
			sizes[i] = 8 << 20
		}
		if err := fx.store.InsertSession(ctx, assets.ChunkState{
			SessionID: "s-big", UserID: "u1", UploadKey: "k-big", TotalSize: total, ChunkSize: assets.ChunkSize,
			Status: "open", Parts: parts, PartSizes: sizes, ReceivedBytes: total, ExpiresAt: fx.fake.NowTime.Add(time.Hour),
		}); err != nil {
			t.Fatalf("seed session: %v", err)
		}
		if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k-big", TotalSize: total, Mode: assets.IngestChunk}); err != nil {
			t.Fatalf("reserve 12GiB: %v", err)
		}
		res, err := fx.module.CompleteChunk(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k-big", TotalSize: total})
		if err != nil {
			t.Fatalf("completing a reserved upload was refused: %v", err)
		}
		if res.StoredBytes != total {
			t.Fatalf("stored bytes = %d, want %d", res.StoredBytes, total)
		}
		st := fx.status("u1")
		if st.UsedBytes != total || st.ReservedBytes != 0 || st.DailyUsedBytes != total {
			t.Fatalf("after complete: used/reserved/daily = %d/%d/%d, want %d/0/%d",
				st.UsedBytes, st.ReservedBytes, st.DailyUsedBytes, total, total)
		}
	})
}

// TestReleaseUpload_KeepsConsumedDailyUsage (fix C2): releasing a reservation
// (or replacing an expired one) may subtract only that reservation's share of
// the shared day counter. It must never delete the day key: the bytes of
// uploads that were reserved and registered earlier today live only in that
// counter (their reservation row is gone), and deleting it would reset the
// daily budget.
func TestReleaseUpload_KeepsConsumedDailyUsage(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1<<20)

	// A goes through reserve -> register: its 1000 bytes are consumed today.
	if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "a", TotalSize: 1000, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("reserve a: %v", err)
	}
	if _, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "a", TotalSize: 1000, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("register a: %v", err)
	}
	if st := fx.status("u1"); st.UsedBytes != 1000 || st.DailyUsedBytes != 1000 {
		t.Fatalf("after consuming a: used/daily = %d/%d, want 1000/1000", st.UsedBytes, st.DailyUsedBytes)
	}

	// B is reserved then cancelled: only B's 500 is rolled back; A's consumed
	// 1000 bytes must still count against the day.
	if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "b", TotalSize: 500, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("reserve b: %v", err)
	}
	if st := fx.status("u1"); st.DailyUsedBytes != 1500 {
		t.Fatalf("after reserving b: daily = %d, want 1500", st.DailyUsedBytes)
	}
	if err := fx.module.ReleaseUpload(ctx, "u1", "b"); err != nil {
		t.Fatalf("release b: %v", err)
	}
	st := fx.status("u1")
	if st.UsedBytes != 1000 || st.ReservedBytes != 0 || st.DailyUsedBytes != 1000 {
		t.Fatalf("after releasing b: used/reserved/daily = %d/%d/%d, want 1000/0/1000 (consumed daily usage must survive)",
			st.UsedBytes, st.ReservedBytes, st.DailyUsedBytes)
	}

	// C is reserved, its reservation expires, and Reserve replaces it. The
	// expired 500 is rolled back and the fresh 500 added; the consumed 1000
	// stays. (09:00 UTC + 91 minutes is still the same UTC day.)
	if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "c", TotalSize: 500, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("reserve c: %v", err)
	}
	if st := fx.status("u1"); st.DailyUsedBytes != 1500 || st.ReservedBytes != 500 {
		t.Fatalf("after reserving c: daily/reserved = %d/%d, want 1500/500", st.DailyUsedBytes, st.ReservedBytes)
	}
	fx.advance(91 * time.Minute)
	if st := fx.status("u1"); st.DailyUsedBytes != 1500 || st.ReservedBytes != 0 {
		t.Fatalf("after c expired: daily/reserved = %d/%d, want 1500/0", st.DailyUsedBytes, st.ReservedBytes)
	}
	if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "c", TotalSize: 500, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("re-reserve c after expiry: %v", err)
	}
	st = fx.status("u1")
	if st.DailyUsedBytes != 1500 || st.ReservedBytes != 500 || st.UsedBytes != 1000 {
		t.Fatalf("after replacing expired c: used/reserved/daily = %d/%d/%d, want 1000/500/1500",
			st.UsedBytes, st.ReservedBytes, st.DailyUsedBytes)
	}

	// Completing c keeps the day at 1500 (1000 from A + 500 from C), not 2000
	// and not 500.
	if _, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "c", TotalSize: 500, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("register c: %v", err)
	}
	st = fx.status("u1")
	if st.UsedBytes != 1500 || st.ReservedBytes != 0 || st.DailyUsedBytes != 1500 {
		t.Fatalf("after registering c: used/reserved/daily = %d/%d/%d, want 1500/0/1500",
			st.UsedBytes, st.ReservedBytes, st.DailyUsedBytes)
	}
	if n := fx.count(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ?`, "u1"); n != 0 {
		t.Fatalf("reservation rows after all steps = %d, want 0", n)
	}
}

// TestCompleteChunk_ReuploadReplacesItsLength (fix I1): re-uploading a part
// with a different length replaces that part's recorded size. A shorter
// re-upload lowers ReceivedBytes so CompleteChunk refuses the short object; a
// full-length re-upload restores the total and the joined object really has
// TotalSize bytes.
func TestCompleteChunk_ReuploadReplacesItsLength(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 64<<20)
	const total = int64(16 << 20)
	for _, index := range []int32{0, 1} {
		if _, err := fx.module.UploadChunk(ctx, assets.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Index: index, Data: make([]byte, 8<<20)}); err != nil {
			t.Fatalf("chunk %d: %v", index, err)
		}
	}
	session, err := fx.store.Session(ctx, "u1", "k1")
	if err != nil {
		t.Fatalf("read session: %v", err)
	}

	// A longer re-upload would push received past total_size: it is refused
	// before the part object is overwritten and the session stays unchanged.
	if _, err := fx.module.UploadChunk(ctx, assets.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Index: 0, Data: make([]byte, (8<<20)+1)}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("over-long re-upload: want ErrInvalidInput, got %v", err)
	}
	if got := fx.count(`SELECT COUNT(*) FROM chunk_upload_sessions WHERE user_id = ?`, "u1"); got != 1 {
		t.Fatalf("session rows after refused re-upload = %d", got)
	}
	unchanged, err := fx.store.Session(ctx, "u1", "k1")
	if err != nil || unchanged.ReceivedBytes != total || unchanged.PartSizes[0] != 8<<20 {
		t.Fatalf("session changed by refused re-upload: %+v, %v", unchanged, err)
	}
	if got := len(fx.fake.Objects["chunks/"+session.SessionID+"/0"]); got != 8<<20 {
		t.Fatalf("part 0 object = %d bytes after refused re-upload, want %d", got, 8<<20)
	}

	// Re-upload the last part as one byte: received drops to 8 MiB + 1 and the
	// stored part is that short, so completion must be refused.
	state, err := fx.module.UploadChunk(ctx, assets.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Index: 1, Data: make([]byte, 1)})
	if err != nil {
		t.Fatalf("short re-upload: %v", err)
	}
	if state.ReceivedBytes != (8<<20)+1 || state.PartSizes[1] != 1 {
		t.Fatalf("after short re-upload: received=%d sizes=%v, want %d / part1=1", state.ReceivedBytes, state.PartSizes, (8<<20)+1)
	}
	if _, err := fx.module.CompleteChunk(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: total}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("complete after short re-upload: want ErrInvalidInput, got %v", err)
	}
	if _, ok := fx.fake.Objects["objects/u1/k1"]; ok {
		t.Fatal("CompleteChunk joined an object shorter than TotalSize")
	}
	if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 0 {
		t.Fatalf("short re-upload registered %d resource rows", n)
	}
	if got := fx.usedBytes("u1"); got != 0 {
		t.Fatalf("short re-upload moved used_bytes: %d", got)
	}

	// Restore the last part at full length: received returns to total_size and
	// completion books exactly the bytes the joined object contains.
	if _, err := fx.module.UploadChunk(ctx, assets.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Index: 1, Data: make([]byte, 8<<20)}); err != nil {
		t.Fatalf("full re-upload: %v", err)
	}
	res, err := fx.module.CompleteChunk(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: total})
	if err != nil {
		t.Fatalf("complete after restoring the part: %v", err)
	}
	if res.StoredBytes != total {
		t.Fatalf("stored bytes = %d, want %d", res.StoredBytes, total)
	}
	if got := int64(len(fx.fake.Objects[res.ObjectKey])); got != total {
		t.Fatalf("joined object = %d bytes, declared %d", got, total)
	}
	if st := fx.status("u1"); st.UsedBytes != total || st.ReservedBytes != 0 {
		t.Fatalf("after complete: used/reserved = %d/%d, want %d/0", st.UsedBytes, st.ReservedBytes, total)
	}
}

// TestReserveUpload_AfterCompletionIsIdempotent (fix I2): re-reserving an
// upload that already materialised a resource must not create a ghost
// reservation that holds capacity and daily budget until its TTL.
func TestReserveUpload_AfterCompletionIsIdempotent(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1<<20)
	req := assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: assets.IngestDirect}
	if _, err := fx.module.ReserveUpload(ctx, req); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	res, err := fx.module.RegisterDirect(ctx, req)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	before := fx.status("u1")

	again, err := fx.module.ReserveUpload(ctx, req)
	if err != nil {
		t.Fatalf("reserve after completion: %v", err)
	}
	if again.ID != "" || again.Size != 0 {
		t.Fatalf("a completed upload got a ghost reservation: %+v", again)
	}
	after := fx.status("u1")
	if after.ReservedBytes != 0 || after.UsedBytes != 1000 || after.DailyUsedBytes != 1000 || after.DailyUsedBytes != before.DailyUsedBytes {
		t.Fatalf("after reserve-after-complete: %+v (before daily %d)", after, before.DailyUsedBytes)
	}
	if n := fx.count(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ?`, "u1"); n != 0 {
		t.Fatalf("ghost reservation rows = %d, want 0", n)
	}

	// The idempotent registration retry still returns the same resource and
	// charges nothing.
	retry, err := fx.module.RegisterDirect(ctx, req)
	if err != nil || retry.ID != res.ID {
		t.Fatalf("register retry = %+v, %v (want %s)", retry, err, res.ID)
	}
	if got := fx.status("u1"); got.UsedBytes != 1000 || got.ReservedBytes != 0 || got.DailyUsedBytes != 1000 {
		t.Fatalf("after register retry: %+v", got)
	}
}

// TestCompleteChunk_RetryAfterSessionTTLReturnsExistingResource: the upload
// already has its resource, so a retried CompleteChunk after the session TTL
// must return that resource instead of failing with "session expired".
func TestCompleteChunk_RetryAfterSessionTTLReturnsExistingResource(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1<<20)
	req := assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 100, Mode: assets.IngestChunk}
	if _, err := fx.module.UploadChunk(ctx, assets.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: 100, Data: make([]byte, 100)}); err != nil {
		t.Fatalf("chunk: %v", err)
	}
	res, err := fx.module.CompleteChunk(ctx, req)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	fx.advance(assets.ChunkSessionTTL + time.Minute)
	again, err := fx.module.CompleteChunk(ctx, req)
	if err != nil {
		t.Fatalf("retry of a completed chunk upload after the session TTL: %v", err)
	}
	if again.ID != res.ID {
		t.Fatalf("retry returned resource %q, want %q", again.ID, res.ID)
	}
	if st := fx.status("u1"); st.UsedBytes != 100 || st.ReservedBytes != 0 {
		t.Fatalf("after retry: used/reserved = %d/%d, want 100/0", st.UsedBytes, st.ReservedBytes)
	}
}

// TestIngest_ExpiredReservationIsRenewedNotDoubleCounted (fix N1): after the
// 90 minute reservation TTL the upload's bytes may still sit in today's shared
// day counter (KV keeps a day's increments until the UTC day ends). Ingest
// admission therefore renews an expired reservation of the same upload through
// the release-and-rebook path instead of charging the full size again.
func TestIngest_ExpiredReservationIsRenewedNotDoubleCounted(t *testing.T) {
	t.Run("register_direct_after_reservation_expired", func(t *testing.T) {
		fx := newSQLiteFixture(t)
		ctx := fx.ctx()
		const size = int64(12) << 30
		req := assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: size, Mode: assets.IngestDirect}
		if _, err := fx.module.ReserveUpload(ctx, req); err != nil {
			t.Fatalf("reserve 12GiB: %v", err)
		}
		fx.advance(assets.ReservationTTL + time.Minute)

		// The reservation expired: it no longer counts against capacity, but its
		// 12 GiB is still in the day counter (the day is not over).
		st := fx.status("u1")
		if st.UsedBytes != 0 || st.ReservedBytes != 0 || st.DailyUsedBytes != size {
			t.Fatalf("after reservation expiry: used/reserved/daily = %d/%d/%d, want 0/0/%d",
				st.UsedBytes, st.ReservedBytes, st.DailyUsedBytes, size)
		}
		got, err := fx.module.RegisterDirect(ctx, req)
		if err != nil {
			t.Fatalf("registering after the reservation TTL was refused (daily double count): %v", err)
		}
		if got.StoredBytes != size {
			t.Fatalf("stored bytes = %d, want %d", got.StoredBytes, size)
		}
		st = fx.status("u1")
		if st.UsedBytes != size || st.ReservedBytes != 0 || st.DailyUsedBytes != size {
			t.Fatalf("after register: used/reserved/daily = %d/%d/%d, want %d/0/%d",
				st.UsedBytes, st.ReservedBytes, st.DailyUsedBytes, size, size)
		}
		if n := fx.count(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ?`, "u1"); n != 0 {
			t.Fatalf("reservation rows after register = %d, want 0", n)
		}
	})

	t.Run("chunk_upload_continues_after_reservation_expired", func(t *testing.T) {
		fx := newSQLiteFixture(t)
		ctx := fx.ctx()
		const total = int64(12) << 30
		if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Mode: assets.IngestChunk}); err != nil {
			t.Fatalf("reserve 12GiB: %v", err)
		}
		fx.advance(5 * time.Minute)
		if _, err := fx.module.UploadChunk(ctx, assets.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Index: 0, Data: make([]byte, 8<<20)}); err != nil {
			t.Fatalf("chunk 0: %v", err)
		}
		fx.advance(86 * time.Minute) // t0+91m: reservation expired, session alive until t0+95m

		if st := fx.status("u1"); st.ReservedBytes != 0 || st.DailyUsedBytes != total {
			t.Fatalf("at t0+91m: reserved/daily = %d/%d, want 0/%d", st.ReservedBytes, st.DailyUsedBytes, total)
		}
		state, err := fx.module.UploadChunk(ctx, assets.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Index: 1, Data: make([]byte, 8<<20)})
		if err != nil {
			t.Fatalf("live chunk session could not continue after the reservation TTL: %v", err)
		}
		if len(state.Parts) != 2 || state.ReceivedBytes != 16<<20 {
			t.Fatalf("after chunk 1: parts/received = %v/%d, want [0 1]/%d", state.Parts, state.ReceivedBytes, 16<<20)
		}
		st := fx.status("u1")
		if st.UsedBytes != 0 || st.ReservedBytes != total || st.DailyUsedBytes != total {
			t.Fatalf("after renewal: used/reserved/daily = %d/%d/%d, want 0/%d/%d",
				st.UsedBytes, st.ReservedBytes, st.DailyUsedBytes, total, total)
		}
		reservation, err := fx.store.Reservation(ctx, "u1", "k1")
		if err != nil {
			t.Fatalf("renewed reservation missing: %v", err)
		}
		if reservation.Size != total || !reservation.ExpiresAt.After(fx.fake.NowTime) {
			t.Fatalf("renewed reservation = %+v, want a live %d byte reservation", reservation, total)
		}
	})

	t.Run("complete_chunk_after_reservation_expired", func(t *testing.T) {
		fx := newSQLiteFixture(t)
		ctx := fx.ctx()
		const total = int64(100)
		req := assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Mode: assets.IngestChunk}
		if _, err := fx.module.ReserveUpload(ctx, req); err != nil {
			t.Fatalf("reserve: %v", err)
		}
		fx.advance(5 * time.Minute)
		if _, err := fx.module.UploadChunk(ctx, assets.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Data: make([]byte, total)}); err != nil {
			t.Fatalf("chunk: %v", err)
		}
		fx.advance(86 * time.Minute) // t0+91m: reservation expired, session alive until t0+95m
		if st := fx.status("u1"); st.ReservedBytes != 0 || st.DailyUsedBytes != total {
			t.Fatalf("at t0+91m: reserved/daily = %d/%d, want 0/%d", st.ReservedBytes, st.DailyUsedBytes, total)
		}
		res, err := fx.module.CompleteChunk(ctx, req)
		if err != nil {
			t.Fatalf("complete after the reservation TTL: %v", err)
		}
		if res.StoredBytes != total {
			t.Fatalf("stored bytes = %d, want %d", res.StoredBytes, total)
		}
		if got := int64(len(fx.fake.Objects[res.ObjectKey])); got != total {
			t.Fatalf("joined object = %d bytes, want %d", got, total)
		}
		st := fx.status("u1")
		if st.UsedBytes != total || st.ReservedBytes != 0 || st.DailyUsedBytes != total {
			t.Fatalf("after complete: used/reserved/daily = %d/%d/%d, want %d/0/%d",
				st.UsedBytes, st.ReservedBytes, st.DailyUsedBytes, total, total)
		}
	})
}

// TestReleaseUpload_ZeroRowDeleteDoesNotDoubleRollBack (fix N2): store.Release
// must trust the DELETE's affected-row count. Two racing releases may both
// SELECT the row, but only the one whose DELETE removed it may report it as
// released; otherwise the already-consumed day usage is rolled back twice.
func TestReleaseUpload_ZeroRowDeleteDoesNotDoubleRollBack(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1<<20)

	// A is reserved and registered today: its 1000 bytes are consumed and only
	// the shared day counter remembers them.
	if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "a", TotalSize: 1000, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("reserve a: %v", err)
	}
	if _, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "a", TotalSize: 1000, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("register a: %v", err)
	}
	// B holds a 500 byte reservation (daily = 1500).
	if _, err := fx.module.ReserveUpload(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 500, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("reserve k1: %v", err)
	}

	// Simulate the losing side of a concurrent release: the DELETE is skipped
	// (0 rows affected) while the row stays in place, just like a Postgres
	// DELETE that waits for the winner and then re-checks to 0 rows.
	if _, err := fx.db.Exec(`CREATE TRIGGER skip_delete BEFORE DELETE ON upload_reservations BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	if _, err := fx.store.Release(ctx, "u1", "k1", fx.fake.NowTime); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("store.Release with 0 affected rows: want ErrNotFound, got %v", err)
	}
	for i := 0; i < 2; i++ {
		if err := fx.module.ReleaseUpload(ctx, "u1", "k1"); err != nil {
			t.Fatalf("release %d with 0 affected rows: %v", i, err)
		}
	}
	st := fx.status("u1")
	if st.DailyUsedBytes != 1500 || st.ReservedBytes != 500 || st.UsedBytes != 1000 {
		t.Fatalf("after zero-row deletes: used/reserved/daily = %d/%d/%d, want 1000/500/1500 (no rollback happened)",
			st.UsedBytes, st.ReservedBytes, st.DailyUsedBytes)
	}
	if n := fx.count(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ?`, "u1"); n != 1 {
		t.Fatalf("reservation rows after zero-row deletes = %d, want 1 (the row was not deleted)", n)
	}

	// With the fault gone, one real release deletes the row and rolls back
	// exactly its 500 bytes; repeating it is a no-op, not a second rollback.
	if _, err := fx.db.Exec(`DROP TRIGGER skip_delete`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}
	if err := fx.module.ReleaseUpload(ctx, "u1", "k1"); err != nil {
		t.Fatalf("real release: %v", err)
	}
	st = fx.status("u1")
	if st.DailyUsedBytes != 1000 || st.ReservedBytes != 0 || st.UsedBytes != 1000 {
		t.Fatalf("after the real release: used/reserved/daily = %d/%d/%d, want 1000/0/1000",
			st.UsedBytes, st.ReservedBytes, st.DailyUsedBytes)
	}
	if err := fx.module.ReleaseUpload(ctx, "u1", "k1"); err != nil {
		t.Fatalf("repeated release: %v", err)
	}
	if st := fx.status("u1"); st.DailyUsedBytes != 1000 || st.ReservedBytes != 0 {
		t.Fatalf("after repeated release: reserved/daily = %d/%d, want 0/1000", st.ReservedBytes, st.DailyUsedBytes)
	}
}
