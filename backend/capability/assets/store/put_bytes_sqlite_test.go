package store_test

// Server-supplied bytes and owner-scoped resource reads driven through the real
// assets.Module over a real SQLite store built by the real migration executor.
// The object store and the non-database ports stay the in-memory contract fake,
// so the resource rows, usage and reservations checked here are real SQLite
// rows.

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

// newSQLiteFixtureWithStore is newSQLiteFixture with a decorator around the
// real store, so one test can inject a commit failure or a concurrent winner
// while every other store call still runs on SQLite.
func newSQLiteFixtureWithStore(t *testing.T, decorate func(*assetstore.S) *commitHookStore) *sqliteFixture {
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
	if decorate != nil {
		deps.Store = decorate(st)
	}
	deps.Reservations = st
	module, err := assets.New(deps)
	if err != nil {
		t.Fatalf("new assets module: %v", err)
	}
	return &sqliteFixture{t: t, db: db, store: st, fake: fake, module: module}
}

// commitHookStore overrides only CommitResource of the real store.
type commitHookStore struct {
	*assetstore.S
	commit func(ctx context.Context, r api.Resource, now time.Time) error
}

func (s *commitHookStore) CommitResource(ctx context.Context, r api.Resource, now time.Time) error {
	return s.commit(ctx, r, now)
}

// TestResource_OwnerScopedRead: the resource row is readable only by its owner;
// a foreign resource and a missing one are both ErrNotFound.
func TestResource_OwnerScopedRead(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1<<20)
	fx.grant("u2", 1<<20)

	owned, err := fx.module.PutBytes(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "owner-read", Kind: "image"}, []byte("image-bytes"))
	if err != nil {
		t.Fatalf("put owner resource: %v", err)
	}
	foreign, err := fx.module.PutBytes(ctx, assets.UploadRequest{UserID: "u2", UploadKey: "owner-read-other", Kind: "video"}, []byte("video-bytes"))
	if err != nil {
		t.Fatalf("put foreign resource: %v", err)
	}

	got, err := fx.module.Resource(ctx, "u1", owned.ID)
	if err != nil {
		t.Fatalf("owner read: %v", err)
	}
	if got.ID != owned.ID || got.UserID != "u1" || got.Kind != "image" ||
		got.StoredBytes != int64(len("image-bytes")) || got.ObjectKey != owned.ObjectKey || got.IngestMode != assets.IngestStore {
		t.Fatalf("owner resource = %+v, want the stored image row", got)
	}

	for _, tc := range []struct {
		name       string
		userID     string
		resourceID string
	}{
		{"foreign owner", "u1", foreign.ID},
		{"foreign caller", "u2", owned.ID},
		{"missing id", "u1", "no-such-resource"},
	} {
		if _, err := fx.module.Resource(ctx, tc.userID, tc.resourceID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("%s: want ErrNotFound, got %v", tc.name, err)
		}
	}
}

// TestPutBytes_StoresObjectAndRegistersResource: bytes reach the object store,
// the resource row and used_bytes commit together, the live reservation is
// consumed, and the owner reads the row back.
func TestPutBytes_StoresObjectAndRegistersResource(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1<<20)

	data := []byte("task-result-bytes")
	req := assets.UploadRequest{UserID: "u1", UploadKey: "result:task-1:0", TotalSize: int64(len(data)), Kind: "video"}
	if _, err := fx.module.ReserveUpload(ctx, req); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if st := fx.status("u1"); st.ReservedBytes != int64(len(data)) {
		t.Fatalf("reserved = %d, want %d", st.ReservedBytes, len(data))
	}

	resource, err := fx.module.PutBytes(ctx, req, data)
	if err != nil {
		t.Fatalf("put bytes: %v", err)
	}
	if resource.ID == "" || resource.UserID != "u1" || resource.UploadKey != req.UploadKey ||
		resource.Kind != "video" || resource.StoredBytes != int64(len(data)) ||
		resource.IngestMode != assets.IngestStore || resource.ObjectKey != "objects/u1/result:task-1:0" {
		t.Fatalf("resource = %+v", resource)
	}
	if got := fx.fake.Objects[resource.ObjectKey]; string(got) != string(data) {
		t.Fatalf("stored object = %q, want %q", got, data)
	}
	if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 1 {
		t.Fatalf("resource rows = %d, want 1", n)
	}
	if got := fx.usedBytes("u1"); got != int64(len(data)) {
		t.Fatalf("used_bytes = %d, want %d", got, len(data))
	}
	if st := fx.status("u1"); st.UsedBytes != int64(len(data)) || st.ReservedBytes != 0 {
		t.Fatalf("status after put = %+v, want used %d and no reservation", st, len(data))
	}
	if n := fx.count(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ?`, "u1"); n != 0 {
		t.Fatalf("reservation rows after put = %d, want 0", n)
	}
	readBack, err := fx.module.Resource(ctx, "u1", resource.ID)
	if err != nil || readBack.ID != resource.ID || readBack.ObjectKey != resource.ObjectKey || readBack.Kind != "video" {
		t.Fatalf("owner read back = %+v, %v", readBack, err)
	}

	// Without a prior reservation, TotalSize 0 is inferred from the payload and
	// an empty Kind defaults to "file".
	raw := []byte{1, 2, 3}
	second, err := fx.module.PutBytes(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "plain-file"}, raw)
	if err != nil {
		t.Fatalf("put inferred-size resource: %v", err)
	}
	if second.Kind != "file" || second.StoredBytes != int64(len(raw)) || second.ObjectKey != "objects/u1/plain-file" {
		t.Fatalf("inferred resource = %+v", second)
	}
	if string(fx.fake.Objects[second.ObjectKey]) != string(raw) {
		t.Fatalf("inferred object = %v, want %v", fx.fake.Objects[second.ObjectKey], raw)
	}
	if got := fx.usedBytes("u1"); got != int64(len(data))+int64(len(raw)) {
		t.Fatalf("used_bytes after second put = %d, want %d", got, len(data)+len(raw))
	}
}

// TestPutBytes_RefusesOverQuotaWithoutStoringBytes: admission runs before any
// byte moves; a refused write leaves no object, no row and used_bytes unchanged.
func TestPutBytes_RefusesOverQuotaWithoutStoringBytes(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1000)
	if _, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "seed", TotalSize: 1000, Mode: assets.IngestDirect}); err != nil {
		t.Fatalf("seed register: %v", err)
	}
	if err := fx.module.GrantStorage(ctx, "u1", 500); err != nil {
		t.Fatalf("lower grant: %v", err)
	}
	fx.advance(8 * 24 * time.Hour)
	if st := fx.status("u1"); !st.GraceExpired {
		t.Fatalf("grace did not expire after 8 days: %+v", st)
	}

	usedBefore := fx.usedBytes("u1")
	objectsBefore := len(fx.fake.Objects)
	rowsBefore := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1")

	_, err := fx.module.PutBytes(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "refused", Kind: "file"}, []byte("over-quota-bytes"))
	if !errors.Is(err, api.ErrOverLimit) {
		t.Fatalf("want ErrOverLimit, got %v", err)
	}
	if got := fx.usedBytes("u1"); got != usedBefore {
		t.Fatalf("used_bytes changed on refused put: %d -> %d", usedBefore, got)
	}
	if len(fx.fake.Objects) != objectsBefore {
		t.Fatalf("objects changed on refused put: %d -> %d", objectsBefore, len(fx.fake.Objects))
	}
	if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != rowsBefore {
		t.Fatalf("resource rows changed on refused put: %d -> %d", rowsBefore, n)
	}
	if n := fx.count(`SELECT COUNT(*) FROM resources WHERE upload_key = ?`, "refused"); n != 0 {
		t.Fatalf("refused put created %d resource rows", n)
	}
	if n := fx.count(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ?`, "u1"); n != 0 {
		t.Fatalf("refused put left %d reservation rows", n)
	}
	if st := fx.status("u1"); st.UsedBytes != usedBefore || st.ReservedBytes != 0 {
		t.Fatalf("status after refused put = %+v", st)
	}
}

// TestPutBytes_IsIdempotentOnUploadKey: a retry returns the existing resource
// without rewriting the object or charging again.
func TestPutBytes_IsIdempotentOnUploadKey(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1<<20)

	firstData := []byte("first-result")
	req := assets.UploadRequest{UserID: "u1", UploadKey: "result:task-2:1", Kind: "image"}
	first, err := fx.module.PutBytes(ctx, req, firstData)
	if err != nil {
		t.Fatalf("put bytes: %v", err)
	}

	secondData := []byte("other-result")
	if len(secondData) != len(firstData) {
		t.Fatalf("test bug: replay payload length %d, first %d", len(secondData), len(firstData))
	}
	second, err := fx.module.PutBytes(ctx, req, secondData)
	if err != nil {
		t.Fatalf("replay put bytes: %v", err)
	}
	if second.ID != first.ID || second.Kind != first.Kind || second.ObjectKey != first.ObjectKey || second.StoredBytes != first.StoredBytes {
		t.Fatalf("replay returned %+v, want the original %+v", second, first)
	}
	if string(fx.fake.Objects[first.ObjectKey]) != string(firstData) {
		t.Fatalf("replay rewrote the object: %q", fx.fake.Objects[first.ObjectKey])
	}
	if len(fx.fake.Objects) != 1 {
		t.Fatalf("objects after replay = %d, want 1", len(fx.fake.Objects))
	}
	if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 1 {
		t.Fatalf("resource rows after replay = %d, want 1", n)
	}
	if got := fx.usedBytes("u1"); got != int64(len(firstData)) {
		t.Fatalf("used_bytes after replay = %d, want %d", got, len(firstData))
	}
	if st := fx.status("u1"); st.UsedBytes != int64(len(firstData)) || st.ReservedBytes != 0 {
		t.Fatalf("status after replay = %+v", st)
	}
	if n := fx.count(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ?`, "u1"); n != 0 {
		t.Fatalf("reservation rows after replay = %d, want 0", n)
	}
}

// TestPutBytes_RejectsEmptyOrMismatchedSize: invalid input is refused before
// any byte, row, reservation or usage change.
func TestPutBytes_RejectsEmptyOrMismatchedSize(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1<<20)

	data := []byte("four")
	cases := []struct {
		name string
		req  assets.UploadRequest
		data []byte
	}{
		{"missing user", assets.UploadRequest{UploadKey: "k"}, data},
		{"missing upload key", assets.UploadRequest{UserID: "u1"}, data},
		{"nil data", assets.UploadRequest{UserID: "u1", UploadKey: "k"}, nil},
		{"empty data", assets.UploadRequest{UserID: "u1", UploadKey: "k"}, []byte{}},
		{"total larger", assets.UploadRequest{UserID: "u1", UploadKey: "k", TotalSize: 5}, data},
		{"total smaller", assets.UploadRequest{UserID: "u1", UploadKey: "k", TotalSize: 3}, data},
		{"negative total", assets.UploadRequest{UserID: "u1", UploadKey: "k", TotalSize: -1}, data},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := fx.module.PutBytes(ctx, tc.req, tc.data); !errors.Is(err, api.ErrInvalidInput) {
				t.Fatalf("want ErrInvalidInput, got %v", err)
			}
		})
	}
	if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 0 {
		t.Fatalf("invalid input created %d resource rows", n)
	}
	if len(fx.fake.Objects) != 0 {
		t.Fatalf("invalid input stored %d objects", len(fx.fake.Objects))
	}
	if got := fx.usedBytes("u1"); got != 0 {
		t.Fatalf("invalid input moved used_bytes to %d", got)
	}
	if n := fx.count(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ?`, "u1"); n != 0 {
		t.Fatalf("invalid input left %d reservation rows", n)
	}
}

// TestPutBytes_PutFailureLeavesNoResource: a failed object write leaves no row
// and no usage; a later retry can still register the upload.
func TestPutBytes_PutFailureLeavesNoResource(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1<<20)
	fx.fake.PutErr = errors.New("object storage down")

	req := assets.UploadRequest{UserID: "u1", UploadKey: "put-fails"}
	data := []byte("bytes")
	if _, err := fx.module.PutBytes(ctx, req, data); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("want ErrStoreUnavailable, got %v", err)
	}
	if len(fx.fake.Objects) != 0 {
		t.Fatalf("failed put stored %d objects", len(fx.fake.Objects))
	}
	if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 0 {
		t.Fatalf("failed put created %d resource rows", n)
	}
	if got := fx.usedBytes("u1"); got != 0 {
		t.Fatalf("failed put moved used_bytes to %d", got)
	}
	if n := fx.count(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ?`, "u1"); n != 0 {
		t.Fatalf("failed put left %d reservation rows", n)
	}

	fx.fake.PutErr = nil
	if _, err := fx.module.PutBytes(ctx, req, data); err != nil {
		t.Fatalf("retry after put failure: %v", err)
	}
	if got := fx.usedBytes("u1"); got != int64(len(data)) {
		t.Fatalf("used_bytes after retry = %d, want %d", got, len(data))
	}
}

// TestPutBytes_CommitFailureDeletesOrphanOrReturnsWinner: when the atomic
// commit fails, an object with no visible row is removed best-effort; when a
// concurrent winner row is visible, that row is returned and its object kept.
func TestPutBytes_CommitFailureDeletesOrphanOrReturnsWinner(t *testing.T) {
	t.Run("orphan object is removed when no row is visible", func(t *testing.T) {
		fx := newSQLiteFixtureWithStore(t, func(st *assetstore.S) *commitHookStore {
			return &commitHookStore{S: st, commit: func(context.Context, api.Resource, time.Time) error {
				return errors.New("commit failed")
			}}
		})
		ctx := fx.ctx()
		fx.grant("u1", 1<<20)

		_, err := fx.module.PutBytes(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "orphan"}, []byte("orphan-bytes"))
		if !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("want ErrStoreUnavailable, got %v", err)
		}
		if len(fx.fake.Objects) != 0 {
			t.Fatalf("orphan object left after failed commit: %v", fx.fake.Objects)
		}
		if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 0 {
			t.Fatalf("failed commit created %d resource rows", n)
		}
		if got := fx.usedBytes("u1"); got != 0 {
			t.Fatalf("failed commit moved used_bytes to %d", got)
		}
		if n := fx.count(`SELECT COUNT(*) FROM upload_reservations WHERE user_id = ?`, "u1"); n != 0 {
			t.Fatalf("failed commit left %d reservation rows", n)
		}
	})

	t.Run("concurrent winner is returned and its object is kept", func(t *testing.T) {
		calls := 0
		fx := newSQLiteFixtureWithStore(t, func(st *assetstore.S) *commitHookStore {
			return &commitHookStore{S: st, commit: func(ctx context.Context, r api.Resource, now time.Time) error {
				calls++
				winner := r
				winner.ID = "winner-resource"
				if err := st.CommitResource(ctx, winner, now); err != nil {
					return err
				}
				return errors.New("duplicate upload_key")
			}}
		})
		ctx := fx.ctx()
		fx.grant("u1", 1<<20)
		payload := []byte("winner-bytes")

		resource, err := fx.module.PutBytes(ctx, assets.UploadRequest{UserID: "u1", UploadKey: "raced"}, payload)
		if err != nil {
			t.Fatalf("put bytes: %v", err)
		}
		if resource.ID != "winner-resource" || calls != 1 {
			t.Fatalf("resource = %+v, commit calls = %d; want the concurrent winner from one commit", resource, calls)
		}
		if string(fx.fake.Objects[resource.ObjectKey]) != string(payload) {
			t.Fatalf("winner's object was removed or rewritten: %q", fx.fake.Objects[resource.ObjectKey])
		}
		if n := fx.count(`SELECT COUNT(*) FROM resources WHERE user_id = ?`, "u1"); n != 1 {
			t.Fatalf("resource rows = %d, want 1", n)
		}
		if got := fx.usedBytes("u1"); got != int64(len(payload)) {
			t.Fatalf("used_bytes = %d, want %d", got, len(payload))
		}
	})
}
