package store

// This file proves the store against a real SQLite database built by the real
// migration executor. Nothing here uses fakeDB: a typo in a statement, a missing
// index, a NULL in a NOT NULL column or a placeholder that the dialect keeps as
// `?` fails in this file instead of in production. fakeDB still covers the
// statement-shape branches in store_test.go; real rows cover the SQL itself.

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/store/internal/query"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

// openSQLiteStore opens a real in-memory SQLite database, applies every embedded
// migration through the production executor and returns a store on top of it.
func openSQLiteStore(t *testing.T) *S {
	t.Helper()
	sqlDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	sqlDB.SetMaxOpenConns(1) // :memory: is per-connection
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := migrations.Apply(context.Background(), sqlDB); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	handle, err := sqldb.Open(sqlDB, "sqlite")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	store, err := New(Deps{DB: handle})
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	return store
}

// sqliteBaseTime is the fixed instant every test compares against.
func sqliteBaseTime() time.Time {
	return time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
}

// rawExec seeds a row the store only reads (grants, folders, versions,
// representations) through the same connection the store uses.
func rawExec(t *testing.T, s *S, statement string, args ...any) {
	t.Helper()
	if _, err := s.db.Exec(context.Background(), statement, args...); err != nil {
		t.Fatalf("seed %q: %v", statement, err)
	}
}

// rawRow reads one seeded/written row straight from the table, so a test checks
// what the store wrote and not only what its own read path returns.
func rawRow(t *testing.T, s *S, dest []any, statement string, args ...any) {
	t.Helper()
	rows, err := s.db.Query(context.Background(), statement, args...)
	if err != nil {
		t.Fatalf("raw query %q: %v", statement, err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			t.Fatalf("raw query %q: %v", statement, err)
		}
		t.Fatalf("raw query %q: no row", statement)
	}
	if err := rows.Scan(dest...); err != nil {
		t.Fatalf("raw scan %q: %v", statement, err)
	}
}

func rawText(t *testing.T, s *S, statement string, args ...any) string {
	t.Helper()
	var value string
	rawRow(t, s, []any{&value}, statement, args...)
	return value
}

func rawInt(t *testing.T, s *S, statement string, args ...any) int64 {
	t.Helper()
	var value int64
	rawRow(t, s, []any{&value}, statement, args...)
	return value
}

// ---------------------------------------------------------------- resources

func TestResources_SQLiteRoundTripAndPartialUploadKeyIndex(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	at := sqliteBaseTime()

	first := api.Resource{
		ID: "res-1", UserID: "usr-1", Kind: "video", ObjectKey: "objects/usr-1/res-1.mp4",
		StoredBytes: 42 << 20, IngestMode: "direct", PlaybackStatus: "ready",
		PlaybackObjectKey: "objects/usr-1/res-1.play", UploadKey: "upload-1", CreatedAt: at,
	}
	if err := s.InsertResource(ctx, first); err != nil {
		t.Fatalf("insert first resource: %v", err)
	}

	// The unique index is partial (upload_key <> ''): two empty upload keys of the
	// same user must both land. A non-partial index rejects the second one.
	for _, id := range []string{"res-2", "res-3"} {
		blank := first
		blank.ID = id
		blank.ObjectKey = "objects/usr-1/" + id
		blank.UploadKey = ""
		if err := s.InsertResource(ctx, blank); err != nil {
			t.Fatalf("insert %s with an empty upload_key: %v", id, err)
		}
	}

	got, err := s.Resource(ctx, "usr-1", "res-1")
	if err != nil {
		t.Fatalf("read resource: %v", err)
	}
	if got.ID != first.ID || got.UserID != first.UserID || got.Kind != first.Kind ||
		got.ObjectKey != first.ObjectKey || got.StoredBytes != first.StoredBytes ||
		got.IngestMode != first.IngestMode || got.PlaybackStatus != first.PlaybackStatus ||
		got.PlaybackObjectKey != first.PlaybackObjectKey || got.UploadKey != first.UploadKey {
		t.Fatalf("resource round trip = %+v, want %+v", got, first)
	}
	if !got.CreatedAt.Equal(at) {
		t.Fatalf("created_at = %v, want %v", got.CreatedAt, at)
	}
	// The TEXT timestamp is fixed width, so the string order is the instant order
	// every WHERE clause in sql.go relies on.
	if raw := rawText(t, s, `SELECT created_at FROM resources WHERE id = ?`, "res-1"); raw != "2026-12-14T09:00:00.000000000Z" {
		t.Fatalf("created_at text = %q, want the fixed-width UTC form", raw)
	}

	byKey, err := s.ResourceByUploadKey(ctx, "usr-1", "upload-1")
	if err != nil {
		t.Fatalf("read by upload key: %v", err)
	}
	if byKey.ID != "res-1" {
		t.Fatalf("upload key resolved to %+v", byKey)
	}
	if _, err := s.Resource(ctx, "usr-2", "res-1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("another user read res-1: %v", err)
	}
	if _, err := s.Resource(ctx, "usr-1", "res-404"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing resource = %v, want ErrNotFound", err)
	}

	// A second live row with the same (user_id, upload_key) is refused.
	duplicate := first
	duplicate.ID = "res-dup"
	if err := s.InsertResource(ctx, duplicate); err == nil {
		t.Fatal("a second row with the same (user_id, upload_key) was accepted")
	} else if !strings.Contains(strings.ToLower(err.Error()), "unique") {
		t.Fatalf("want a unique-index violation, got %v", err)
	}
	if competing, err := s.ResourceByUploadKey(ctx, "usr-1", "upload-1"); err != nil || competing.ID != "res-1" {
		t.Fatalf("the rejected row replaced the winner: %+v, %v", competing, err)
	}

	// The same upload key of a different user is its own identity.
	other := first
	other.ID = "res-4"
	other.UserID = "usr-2"
	other.UploadKey = "upload-1"
	if err := s.InsertResource(ctx, other); err != nil {
		t.Fatalf("insert the same upload key for another user: %v", err)
	}

	if err := s.DeleteResourceRow(ctx, "res-1"); err != nil {
		t.Fatalf("delete resource: %v", err)
	}
	if _, err := s.Resource(ctx, "usr-1", "res-1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("deleted resource = %v, want ErrNotFound", err)
	}
	if _, err := s.ResourceByUploadKey(ctx, "usr-1", "upload-1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("deleted upload key = %v, want ErrNotFound", err)
	}
	if err := s.DeleteResourceRow(ctx, "res-1"); err != nil {
		t.Fatalf("second delete is not idempotent: %v", err)
	}
	// The rows with an empty upload key are untouched by all of the above.
	if count := rawInt(t, s, `SELECT COUNT(*) FROM resources WHERE user_id = ? AND upload_key = ''`, "usr-1"); count != 2 {
		t.Fatalf("empty upload key rows = %d, want 2", count)
	}
}

// ------------------------------------------------------------------ quota rows

func TestReservations_SQLiteUsageAggregatesTheLiveWindow(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	now := sqliteBaseTime()
	day := "2026-12-14"

	reserve := func(id, user, reservationDay string, size int64, expires time.Time) {
		t.Helper()
		if err := s.Insert(ctx, api.Reservation{
			ID: id, UserID: user, Size: size, Day: reservationDay,
			ExpiresAt: expires, CreatedAt: now,
		}); err != nil {
			t.Fatalf("insert reservation %s: %v", id, err)
		}
	}
	reserve("resv-1", "usr-1", day, 100, now.Add(time.Hour))
	reserve("resv-2", "usr-1", "2026-12-15", 50, now.Add(2*time.Hour))
	reserve("resv-3", "usr-1", day, 7, now.Add(-time.Second))          // already expired
	reserve("resv-4", "usr-2", day, 999, now.Add(time.Hour))           // another user
	reserve("resv-5", "usr-1", day, 11, now.Add(500*time.Millisecond)) // live, sub-second

	// Capacity spans every day of the user; the daily figure is the same instant
	// filtered by day. The sub-second row is live, so it counts in both.
	capacity, daily, err := s.Usage(ctx, "usr-1", day, now)
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if capacity != 161 || daily != 111 {
		t.Fatalf("usage(12-14) = %d/%d, want 161/111", capacity, daily)
	}
	capacity, daily, err = s.Usage(ctx, "usr-1", "2026-12-15", now)
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if capacity != 161 || daily != 50 {
		t.Fatalf("usage(12-15) = %d/%d, want 161/50", capacity, daily)
	}
	if capacity, daily, err = s.Usage(ctx, "usr-3", day, now); err != nil || capacity != 0 || daily != 0 {
		t.Fatalf("usage of a user without reservations = %d/%d, %v", capacity, daily, err)
	}
	// Past every expiry the whole window is empty.
	if capacity, daily, err = s.Usage(ctx, "usr-1", day, now.Add(3*time.Hour)); err != nil || capacity != 0 || daily != 0 {
		t.Fatalf("usage after expiry = %d/%d, %v", capacity, daily, err)
	}
}

func TestCommitUsage_SQLiteSetsUsedAndTheGraceClockAtTheBreach(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	t0 := sqliteBaseTime()
	rawExec(t, s, `INSERT INTO user_storage_grants (user_id, granted_bytes, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		"usr-1", int64(1000), query.Timestamp(t0), query.Timestamp(t0))

	steps := []struct {
		label    string
		size     int64
		at       time.Time
		wantUsed int64
		wantOver time.Time
	}{
		{"well under the grant", 400, t0, 400, time.Time{}},
		{"exactly at the grant", 600, t0.Add(time.Second), 1000, time.Time{}},
		{"the byte that breaches", 1, t0.Add(2 * time.Second), 1001, t0.Add(2 * time.Second)},
		{"a later commit keeps the first breach", 5, t0.Add(3 * time.Second), 1006, t0.Add(2 * time.Second)},
	}
	for _, step := range steps {
		overSince, err := s.CommitUsage(ctx, "usr-1", step.size, step.at)
		if err != nil {
			t.Fatalf("%s: commit usage: %v", step.label, err)
		}
		if !overSince.Equal(step.wantOver) {
			t.Fatalf("%s: over since = %v, want %v", step.label, overSince, step.wantOver)
		}
		used, granted, stateOver, err := s.State(ctx, "usr-1")
		if err != nil {
			t.Fatalf("%s: state: %v", step.label, err)
		}
		if used != step.wantUsed || granted != 1000 {
			t.Fatalf("%s: state used/granted = %d/%d, want %d/1000", step.label, used, granted, step.wantUsed)
		}
		if !stateOver.Equal(step.wantOver) {
			t.Fatalf("%s: state over limit since = %v, want %v", step.label, stateOver, step.wantOver)
		}
	}

	// No grant row is the finite default base grant, not unlimited: a small
	// commit stays inside it and does not start the grace clock.
	overSince, err := s.CommitUsage(ctx, "usr-2", 10, t0)
	if err != nil {
		t.Fatalf("commit usage without a grant: %v", err)
	}
	if !overSince.IsZero() {
		t.Fatalf("over since without a grant = %v, want zero (10 bytes is inside the default base grant)", overSince)
	}
	// The first byte past the default base grant starts the clock.
	overSince, err = s.CommitUsage(ctx, "usr-2", api.DefaultStorageGrantBytes, t0.Add(time.Second))
	if err != nil {
		t.Fatalf("commit over the default grant: %v", err)
	}
	if !overSince.Equal(t0.Add(time.Second)) {
		t.Fatalf("over since past the default grant = %v, want %v", overSince, t0.Add(time.Second))
	}

	// An unknown user reads as zeros, not as an error.
	used, granted, over, err := s.State(ctx, "usr-404")
	if err != nil || used != 0 || granted != 0 || !over.IsZero() {
		t.Fatalf("state of an unknown user = %d/%d %v %v", used, granted, over, err)
	}
}

// ------------------------------------------------------------------ sessions

func TestSessions_SQLiteRoundTripAndLiveCount(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	now := sqliteBaseTime()

	session := api.ChunkState{
		SessionID: "sess-1", UserID: "usr-1", UploadKey: "up-1",
		TotalSize: 3 << 20, ChunkSize: 1 << 20, Status: "open",
		Parts: []int32{0, 2}, PartSizes: map[int32]int64{0: 1 << 20, 2: 1 << 20},
		ReceivedBytes: 2 << 20, ExpiresAt: now.Add(2 * time.Hour),
	}
	if err := s.InsertSession(ctx, session); err != nil {
		t.Fatalf("insert session: %v", err)
	}
	got, err := s.Session(ctx, "usr-1", "up-1")
	if err != nil {
		t.Fatalf("read session: %v", err)
	}
	if got.SessionID != session.SessionID || got.UserID != session.UserID || got.UploadKey != session.UploadKey ||
		got.TotalSize != session.TotalSize || got.ChunkSize != session.ChunkSize || got.Status != session.Status {
		t.Fatalf("session round trip = %+v, want %+v", got, session)
	}
	if !slices.Equal(got.Parts, session.Parts) || got.ReceivedBytes != session.ReceivedBytes {
		t.Fatalf("parts round trip = %v/%d, want %v/%d", got.Parts, got.ReceivedBytes, session.Parts, session.ReceivedBytes)
	}
	if !maps.Equal(got.PartSizes, session.PartSizes) {
		t.Fatalf("part sizes round trip = %v, want %v", got.PartSizes, session.PartSizes)
	}
	if !got.ExpiresAt.Equal(session.ExpiresAt) {
		t.Fatalf("expires_at = %v, want %v", got.ExpiresAt, session.ExpiresAt)
	}
	if _, err := s.Session(ctx, "usr-1", "up-404"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing session = %v, want ErrNotFound", err)
	}

	// A completed session is still stored but is not a live upload any more.
	if err := s.InsertSession(ctx, api.ChunkState{
		SessionID: "sess-2", UserID: "usr-1", UploadKey: "up-2",
		TotalSize: 1 << 20, ChunkSize: 1 << 20, Status: "complete", ExpiresAt: now.Add(2 * time.Hour),
	}); err != nil {
		t.Fatalf("insert completed session: %v", err)
	}
	// An expired open session does not count either.
	if err := s.InsertSession(ctx, api.ChunkState{
		SessionID: "sess-3", UserID: "usr-1", UploadKey: "up-3",
		TotalSize: 1 << 20, ChunkSize: 1 << 20, Status: "open", ExpiresAt: now.Add(-time.Second),
	}); err != nil {
		t.Fatalf("insert expired session: %v", err)
	}
	count, err := s.ActiveSessionCount(ctx, "usr-1", now)
	if err != nil {
		t.Fatalf("active session count: %v", err)
	}
	if count != 1 {
		t.Fatalf("live sessions = %d, want 1 (only the open, unexpired one)", count)
	}

	// A live open session whose expiry is half a second away still counts.
	if err := s.InsertSession(ctx, api.ChunkState{
		SessionID: "sess-4", UserID: "usr-1", UploadKey: "up-4",
		TotalSize: 1 << 20, ChunkSize: 1 << 20, Status: "open", ExpiresAt: now.Add(500 * time.Millisecond),
	}); err != nil {
		t.Fatalf("insert sub-second session: %v", err)
	}
	if count, err = s.ActiveSessionCount(ctx, "usr-1", now); err != nil || count != 2 {
		t.Fatalf("live sessions = %d, %v, want 2", count, err)
	}

	// Rewriting the parts document also closes the session.
	patchSizes := map[int32]int64{0: 1 << 20, 1: 1 << 20, 2: 1 << 20}
	if err := s.UpdateSessionParts(ctx, "sess-1", []int32{0, 1, 2}, patchSizes, 3<<20, "complete", now); err != nil {
		t.Fatalf("update session parts: %v", err)
	}
	got, err = s.Session(ctx, "usr-1", "up-1")
	if err != nil {
		t.Fatalf("read updated session: %v", err)
	}
	if !slices.Equal(got.Parts, []int32{0, 1, 2}) || got.ReceivedBytes != 3<<20 || got.Status != "complete" {
		t.Fatalf("updated session = %v/%d/%s", got.Parts, got.ReceivedBytes, got.Status)
	}
	if !maps.Equal(got.PartSizes, patchSizes) {
		t.Fatalf("updated part sizes = %v, want %v", got.PartSizes, patchSizes)
	}
	if count, err = s.ActiveSessionCount(ctx, "usr-1", now); err != nil || count != 1 {
		t.Fatalf("live sessions after close = %d, %v, want 1", count, err)
	}

	// The column default is a bare index array; the store decodes that shape too.
	rawExec(t, s, `INSERT INTO chunk_upload_sessions
		(id, user_id, upload_key, total_size, chunk_size, status, parts_json, expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, '[]', ?, ?, ?)`,
		"sess-legacy", "usr-1", "up-5", int64(1<<20), int64(1<<20), "open",
		query.Timestamp(now.Add(time.Hour)), query.Timestamp(now), query.Timestamp(now))
	legacy, err := s.Session(ctx, "usr-1", "up-5")
	if err != nil {
		t.Fatalf("read legacy session: %v", err)
	}
	if len(legacy.Parts) != 0 || legacy.ReceivedBytes != 0 || len(legacy.PartSizes) != 0 {
		t.Fatalf("legacy parts = %v/%d/%v, want empty", legacy.Parts, legacy.ReceivedBytes, legacy.PartSizes)
	}
}

func TestSessions_SQLiteRejectsASecondRowForTheSameUploadKey(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	now := sqliteBaseTime()

	open := api.ChunkState{
		SessionID: "sess-1", UserID: "usr-1", UploadKey: "up-1",
		TotalSize: 1 << 20, ChunkSize: 1 << 20, Status: "open", ExpiresAt: now.Add(time.Hour),
	}
	if err := s.InsertSession(ctx, open); err != nil {
		t.Fatalf("insert session: %v", err)
	}
	second := open
	second.SessionID = "sess-dup"
	if err := s.InsertSession(ctx, second); err == nil {
		t.Fatal("a second session with the same (user_id, upload_key) was accepted")
	} else if !strings.Contains(strings.ToLower(err.Error()), "unique") {
		t.Fatalf("want a unique-index violation, got %v", err)
	}
	// Another user has its own identity for the same key.
	other := open
	other.SessionID = "sess-2"
	other.UserID = "usr-2"
	if err := s.InsertSession(ctx, other); err != nil {
		t.Fatalf("insert the same upload key for another user: %v", err)
	}
	// The index is partial, so empty upload keys never collide.
	for _, id := range []string{"sess-blank-1", "sess-blank-2"} {
		blank := open
		blank.SessionID = id
		blank.UploadKey = ""
		if err := s.InsertSession(ctx, blank); err != nil {
			t.Fatalf("insert %s with an empty upload_key: %v", id, err)
		}
	}
	// The loser of the conflict did not overwrite the winner.
	winner, err := s.Session(ctx, "usr-1", "up-1")
	if err != nil || winner.SessionID != "sess-1" {
		t.Fatalf("session after conflict = %+v, %v", winner, err)
	}
}

// ----------------------------------------------------------- deletion outbox

func TestDeletionOutbox_SQLiteClaimLeaseBackoffAndDone(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	t0 := sqliteBaseTime()
	lease := 2 * time.Minute

	// FailDeletionJob is the outbox's single write path (an upsert on resource_id),
	// so it also seeds a brand-new pending job.
	enqueue := func(id, resourceID string, next time.Time) {
		t.Helper()
		if err := s.FailDeletionJob(ctx, api.DeletionJob{
			ID: id, ResourceID: resourceID, UserID: "usr-1",
			ObjectKey: "objects/usr-1/" + resourceID, Status: "pending",
			Attempts: 0, NextAttemptAt: next,
		}); err != nil {
			t.Fatalf("enqueue %s: %v", id, err)
		}
	}
	enqueue("job-1", "res-1", t0)
	enqueue("job-2", "res-2", t0.Add(time.Hour))
	enqueue("job-3", "res-3", t0.Add(2*time.Hour))

	claimed, err := s.ClaimDeletionJobs(ctx, "owner-a", t0, 10, lease)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if len(claimed) != 1 || claimed[0].ID != "job-1" {
		t.Fatalf("first claim = %+v, want only job-1 (the other two are not due)", claimed)
	}
	job := claimed[0]
	if job.Status != "pending" || job.Attempts != 0 || job.LeaseOwner != "owner-a" {
		t.Fatalf("claimed job = %+v", job)
	}
	if !job.NextAttemptAt.Equal(t0) || !job.LeaseExpiresAt.Equal(t0.Add(lease)) {
		t.Fatalf("claim instants = %v/%v, want %v/%v", job.NextAttemptAt, job.LeaseExpiresAt, t0, t0.Add(lease))
	}
	if raw := rawText(t, s, `SELECT lease_expires_at FROM resource_deletion_jobs WHERE id = ?`, "job-1"); raw != query.Timestamp(t0.Add(lease)) {
		t.Fatalf("stored lease = %q, want %q", raw, query.Timestamp(t0.Add(lease)))
	}

	// A second owner cannot take the row while the first lease holds it.
	other, err := s.ClaimDeletionJobs(ctx, "owner-b", t0, 10, lease)
	if err != nil {
		t.Fatalf("second claim: %v", err)
	}
	if len(other) != 0 {
		t.Fatalf("owner-b claimed a row leased by owner-a: %+v", other)
	}

	// The failed attempt records attempts+1, status still failed, the lease it
	// held is gone and the retry waits for the backoff instant.
	failed := job
	failed.Status = "failed"
	failed.Attempts = job.Attempts + 1
	failed.LastError = "oss unavailable"
	failed.NextAttemptAt = t0.Add(time.Minute)
	failed.LeaseOwner = ""
	failed.LeaseExpiresAt = time.Time{}
	if err := s.FailDeletionJob(ctx, failed); err != nil {
		t.Fatalf("fail job: %v", err)
	}
	if raw := rawText(t, s, `SELECT status FROM resource_deletion_jobs WHERE id = ?`, "job-1"); raw != "failed" {
		t.Fatalf("status after failure = %q, want failed", raw)
	}
	if raw := rawInt(t, s, `SELECT attempts FROM resource_deletion_jobs WHERE id = ?`, "job-1"); raw != 1 {
		t.Fatalf("attempts after failure = %d, want 1", raw)
	}
	if raw := rawText(t, s, `SELECT lease_owner FROM resource_deletion_jobs WHERE id = ?`, "job-1"); raw != "" {
		t.Fatalf("lease owner after failure = %q, want empty", raw)
	}
	if raw := rawText(t, s, `SELECT COALESCE(lease_expires_at, 'NULL') FROM resource_deletion_jobs WHERE id = ?`, "job-1"); raw != "NULL" {
		t.Fatalf("lease expiry after failure = %q, want NULL", raw)
	}
	if raw := rawText(t, s, `SELECT next_attempt_at FROM resource_deletion_jobs WHERE id = ?`, "job-1"); raw != query.Timestamp(t0.Add(time.Minute)) {
		t.Fatalf("next attempt after failure = %q, want %q", raw, query.Timestamp(t0.Add(time.Minute)))
	}

	// Still inside the backoff window: invisible even though the lease is gone.
	early, err := s.ClaimDeletionJobs(ctx, "owner-b", t0.Add(30*time.Second), 10, lease)
	if err != nil {
		t.Fatalf("claim during backoff: %v", err)
	}
	if len(early) != 0 {
		t.Fatalf("claimed a job inside its backoff window: %+v", early)
	}

	// At the backoff instant it is due again, with the recorded attempt count.
	due, err := s.ClaimDeletionJobs(ctx, "owner-b", t0.Add(time.Minute), 10, lease)
	if err != nil {
		t.Fatalf("claim at the backoff instant: %v", err)
	}
	if len(due) != 1 || due[0].ID != "job-1" {
		t.Fatalf("claim at the backoff instant = %+v, want job-1", due)
	}
	if due[0].Attempts != 1 || due[0].LastError != "oss unavailable" || due[0].LeaseOwner != "owner-b" {
		t.Fatalf("re-claimed job = %+v", due[0])
	}

	// Done is terminal: the row is closed and never claimed again.
	if err := s.DoneDeletionJob(ctx, "res-1"); err != nil {
		t.Fatalf("done job: %v", err)
	}
	if raw := rawText(t, s, `SELECT status FROM resource_deletion_jobs WHERE id = ?`, "job-1"); raw != "done" {
		t.Fatalf("status after done = %q, want done", raw)
	}
	afterDone, err := s.ClaimDeletionJobs(ctx, "owner-b", t0.Add(2*time.Minute), 10, lease)
	if err != nil {
		t.Fatalf("claim after done: %v", err)
	}
	if len(afterDone) != 0 {
		t.Fatalf("claimed rows after done: %+v", afterDone)
	}

	// The batch limit and the next-attempt order hold over real rows.
	limited, err := s.ClaimDeletionJobs(ctx, "owner-c", t0.Add(3*time.Hour), 1, lease)
	if err != nil {
		t.Fatalf("limited claim: %v", err)
	}
	if len(limited) != 1 || limited[0].ID != "job-2" {
		t.Fatalf("limited claim = %+v, want only the earliest due row job-2", limited)
	}
	// The row leased by owner-c is not handed to a fourth owner, and the done row
	// never comes back even though everything else is due.
	rest, err := s.ClaimDeletionJobs(ctx, "owner-d", t0.Add(3*time.Hour), 10, lease)
	if err != nil {
		t.Fatalf("claim of the remaining rows: %v", err)
	}
	if len(rest) != 1 || rest[0].ID != "job-3" {
		t.Fatalf("remaining claim = %+v, want only job-3", rest)
	}
}

func TestDeletionOutbox_SQLiteDoesNotClaimASubSecondFutureAttempt(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	t0 := sqliteBaseTime()

	if err := s.FailDeletionJob(ctx, api.DeletionJob{
		ID: "job-edge", ResourceID: "res-edge", UserID: "usr-1",
		ObjectKey: "objects/usr-1/res-edge", Status: "failed", Attempts: 1,
		NextAttemptAt: t0.Add(500 * time.Millisecond), LastError: "boom",
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	// Half a second in the future is not due. The TEXT timestamp of that instant
	// must not sort before the claim instant of the same second.
	jobs, err := s.ClaimDeletionJobs(ctx, "owner-a", t0, 10, time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if len(jobs) != 0 {
		t.Fatalf("claimed a job 500ms early: %+v", jobs)
	}
	// Exactly at the instant it is due (next_attempt_at <= now).
	jobs, err = s.ClaimDeletionJobs(ctx, "owner-a", t0.Add(500*time.Millisecond), 10, time.Minute)
	if err != nil {
		t.Fatalf("claim at the instant: %v", err)
	}
	if len(jobs) != 1 || jobs[0].ID != "job-edge" {
		t.Fatalf("claim at the instant = %+v, want job-edge", jobs)
	}
}

// ------------------------------------------------------------ offload outbox

func TestOffloadOutbox_SQLiteEnqueueClaimFinishAndRetention(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	t0 := sqliteBaseTime()
	lease := 90 * time.Second

	job := api.OffloadJob{
		ID: "off-1", ResourceID: "res-1", UserID: "usr-1",
		LocalPath: "/var/lib/bashart/offload/off-1.bin", Status: "pending",
		Attempts: 0, NextAttemptAt: t0,
	}
	if err := s.EnqueueOffloadJob(ctx, job); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if raw := rawText(t, s, `SELECT COALESCE(lease_owner, 'NULL') FROM resource_offload_jobs WHERE id = ?`, "off-1"); raw != "" {
		t.Fatalf("fresh lease owner = %q, want empty", raw)
	}
	if raw := rawText(t, s, `SELECT COALESCE(lease_expires_at, 'NULL') FROM resource_offload_jobs WHERE id = ?`, "off-1"); raw != "NULL" {
		t.Fatalf("fresh lease expiry = %q, want NULL", raw)
	}

	claimed, err := s.ClaimOffloadJobs(ctx, "owner-a", t0, 10, lease)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if len(claimed) != 1 {
		t.Fatalf("claim = %+v, want one job", claimed)
	}
	got := claimed[0]
	if got.ID != job.ID || got.ResourceID != job.ResourceID || got.UserID != job.UserID || got.LocalPath != job.LocalPath {
		t.Fatalf("claimed job = %+v, want %+v", got, job)
	}
	if got.Status != "pending" || got.Attempts != 0 || got.LeaseOwner != "owner-a" {
		t.Fatalf("claimed job state = %+v", got)
	}
	if !got.NextAttemptAt.Equal(t0) || !got.LeaseExpiresAt.Equal(t0.Add(lease)) {
		t.Fatalf("claimed instants = %v/%v", got.NextAttemptAt, got.LeaseExpiresAt)
	}
	if other, err := s.ClaimOffloadJobs(ctx, "owner-b", t0, 10, lease); err != nil || len(other) != 0 {
		t.Fatalf("owner-b claimed a leased offload job: %+v, %v", other, err)
	}

	// A failed transfer records the backoff and releases the lease.
	if err := s.FinishOffloadJob(ctx, "off-1", "failed", "oss 503", 1, t0.Add(30*time.Second)); err != nil {
		t.Fatalf("finish failed: %v", err)
	}
	if raw := rawText(t, s, `SELECT status FROM resource_offload_jobs WHERE id = ?`, "off-1"); raw != "failed" {
		t.Fatalf("status after failure = %q", raw)
	}
	if raw := rawInt(t, s, `SELECT attempts FROM resource_offload_jobs WHERE id = ?`, "off-1"); raw != 1 {
		t.Fatalf("attempts after failure = %d, want 1", raw)
	}
	if raw := rawText(t, s, `SELECT last_error FROM resource_offload_jobs WHERE id = ?`, "off-1"); raw != "oss 503" {
		t.Fatalf("last error = %q", raw)
	}
	if raw := rawText(t, s, `SELECT lease_owner FROM resource_offload_jobs WHERE id = ?`, "off-1"); raw != "" {
		t.Fatalf("lease owner after failure = %q, want empty", raw)
	}
	if raw := rawText(t, s, `SELECT COALESCE(lease_expires_at, 'NULL') FROM resource_offload_jobs WHERE id = ?`, "off-1"); raw != "NULL" {
		t.Fatalf("lease expiry after failure = %q, want NULL", raw)
	}
	if raw := rawText(t, s, `SELECT next_attempt_at FROM resource_offload_jobs WHERE id = ?`, "off-1"); raw != query.Timestamp(t0.Add(30*time.Second)) {
		t.Fatalf("next attempt = %q", raw)
	}
	if jobs, err := s.ClaimOffloadJobs(ctx, "owner-b", t0.Add(10*time.Second), 10, lease); err != nil || len(jobs) != 0 {
		t.Fatalf("claimed inside the backoff window: %+v, %v", jobs, err)
	}

	// At the backoff instant the retry is visible with the recorded attempt count.
	retry, err := s.ClaimOffloadJobs(ctx, "owner-b", t0.Add(30*time.Second), 10, lease)
	if err != nil {
		t.Fatalf("claim at the backoff instant: %v", err)
	}
	if len(retry) != 1 || retry[0].Attempts != 1 || retry[0].Status != "failed" || retry[0].LastError != "oss 503" {
		t.Fatalf("retry claim = %+v", retry)
	}

	// A successful transfer keeps the local copy for the retention window.
	if err := s.FinishOffloadJob(ctx, "off-1", "done", "", 2, t0.Add(15*time.Minute)); err != nil {
		t.Fatalf("finish done: %v", err)
	}
	if jobs, err := s.ClaimOffloadJobs(ctx, "owner-a", t0.Add(5*time.Minute), 10, lease); err != nil || len(jobs) != 0 {
		t.Fatalf("claimed a done job inside its retention window: %+v, %v", jobs, err)
	}
	cleanup, err := s.ClaimOffloadJobs(ctx, "owner-a", t0.Add(15*time.Minute), 10, lease)
	if err != nil {
		t.Fatalf("claim at the retention deadline: %v", err)
	}
	if len(cleanup) != 1 || cleanup[0].Status != "done" || cleanup[0].Attempts != 2 {
		t.Fatalf("retention claim = %+v", cleanup)
	}

	// A removed job is closed with a zero next attempt (what the offload subpackage
	// passes). The column is NOT NULL, so the store has to keep it non-null.
	if err := s.FinishOffloadJob(ctx, "off-1", "removed", "", 3, time.Time{}); err != nil {
		t.Fatalf("finish removed with a zero next attempt: %v", err)
	}
	if raw := rawText(t, s, `SELECT status FROM resource_offload_jobs WHERE id = ?`, "off-1"); raw != "removed" {
		t.Fatalf("status after removal = %q, want removed", raw)
	}
	if raw := rawText(t, s, `SELECT COALESCE(lease_owner, '') FROM resource_offload_jobs WHERE id = ?`, "off-1"); raw != "" {
		t.Fatalf("lease owner after removal = %q, want empty", raw)
	}
	// A removed job is terminal, so nothing is claimable a day later.
	if jobs, err := s.ClaimOffloadJobs(ctx, "owner-a", t0.Add(24*time.Hour), 10, lease); err != nil || len(jobs) != 0 {
		t.Fatalf("claimed a removed job: %+v, %v", jobs, err)
	}
}

// ---------------------------------------------------------------- asset catalog

func TestAssetCatalog_SQLiteRoundTripVersionIndexAndRepresentations(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	at := sqliteBaseTime()

	asset := api.Asset{
		ID: "asset-1", OwnerUserID: "usr-1", FolderID: "folder-1",
		Name: "cover.png", Kind: "image", Status: "active", CreatedAt: at,
	}
	if err := s.InsertAsset(ctx, asset); err != nil {
		t.Fatalf("insert asset: %v", err)
	}
	got, err := s.Asset(ctx, "asset-1")
	if err != nil {
		t.Fatalf("read asset: %v", err)
	}
	if got.ID != asset.ID || got.OwnerUserID != asset.OwnerUserID || got.FolderID != asset.FolderID ||
		got.Name != asset.Name || got.Kind != asset.Kind || got.Status != asset.Status {
		t.Fatalf("asset round trip = %+v, want %+v", got, asset)
	}
	if !got.CreatedAt.Equal(at) {
		t.Fatalf("asset created_at = %v, want %v", got.CreatedAt, at)
	}
	if _, err := s.Asset(ctx, "asset-404"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing asset = %v, want ErrNotFound", err)
	}
	if err := s.InsertAsset(ctx, asset); err == nil {
		t.Fatal("a duplicate asset id was accepted")
	}

	rawExec(t, s, `INSERT INTO asset_folders (id, owner_user_id, parent_id, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		"folder-1", "usr-1", "", "covers", query.Timestamp(at), query.Timestamp(at))
	folder, err := s.AssetFolder(ctx, "folder-1")
	if err != nil {
		t.Fatalf("read folder: %v", err)
	}
	if folder.ID != "folder-1" || folder.OwnerUserID != "usr-1" || folder.ParentID != "" || folder.Name != "covers" {
		t.Fatalf("folder = %+v", folder)
	}
	if !folder.CreatedAt.Equal(at) {
		t.Fatalf("folder created_at = %v, want %v", folder.CreatedAt, at)
	}
	if _, err := s.AssetFolder(ctx, "folder-404"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing folder = %v, want ErrNotFound", err)
	}

	rawExec(t, s, `INSERT INTO asset_versions (id, asset_id, version, resource_id, created_at) VALUES (?, ?, ?, ?, ?)`,
		"ver-1", "asset-1", int32(1), "res-1", query.Timestamp(at))
	rawExec(t, s, `INSERT INTO asset_versions (id, asset_id, version, resource_id, created_at) VALUES (?, ?, ?, ?, ?)`,
		"ver-2", "asset-1", int32(2), "res-2", query.Timestamp(at))
	version, err := s.AssetVersion(ctx, "asset-1", 2)
	if err != nil {
		t.Fatalf("read version: %v", err)
	}
	if version.ID != "ver-2" || version.AssetID != "asset-1" || version.Version != 2 || version.ResourceID != "res-2" {
		t.Fatalf("version = %+v", version)
	}
	if !version.CreatedAt.Equal(at) {
		t.Fatalf("version created_at = %v, want %v", version.CreatedAt, at)
	}
	if _, err := s.AssetVersion(ctx, "asset-1", 99); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing version = %v, want ErrNotFound", err)
	}
	// (asset_id, version) is unique: the second insert of the same pair fails.
	if _, err := s.db.Exec(ctx, `INSERT INTO asset_versions (id, asset_id, version, resource_id, created_at) VALUES (?, ?, ?, ?, ?)`,
		"ver-dup", "asset-1", int32(1), "res-9", query.Timestamp(at)); err == nil {
		t.Fatal("a second (asset_id, version) row was accepted")
	} else if !strings.Contains(strings.ToLower(err.Error()), "unique") {
		t.Fatalf("want a unique-index violation, got %v", err)
	}
	// The same version number of another asset is its own row.
	second := asset
	second.ID = "asset-2"
	if err := s.InsertAsset(ctx, second); err != nil {
		t.Fatalf("insert second asset: %v", err)
	}
	rawExec(t, s, `INSERT INTO asset_versions (id, asset_id, version, resource_id, created_at) VALUES (?, ?, ?, ?, ?)`,
		"ver-3", "asset-2", int32(1), "res-3", query.Timestamp(at))

	rawExec(t, s, `INSERT INTO asset_representations (id, asset_version_id, kind, resource_id, created_at) VALUES (?, ?, ?, ?, ?)`,
		"rep-2", "ver-1", "thumbnail", "res-2", query.Timestamp(at))
	rawExec(t, s, `INSERT INTO asset_representations (id, asset_version_id, kind, resource_id, created_at) VALUES (?, ?, ?, ?, ?)`,
		"rep-1", "ver-1", "playback", "res-3", query.Timestamp(at))
	rawExec(t, s, `INSERT INTO asset_representations (id, asset_version_id, kind, resource_id, created_at) VALUES (?, ?, ?, ?, ?)`,
		"rep-3", "ver-2", "thumbnail", "res-4", query.Timestamp(at))
	reps, err := s.Representations(ctx, "ver-1")
	if err != nil {
		t.Fatalf("read representations: %v", err)
	}
	if len(reps) != 2 {
		t.Fatalf("representations = %+v, want 2", reps)
	}
	if reps[0].Kind != "playback" || reps[0].ResourceID != "res-3" || reps[1].Kind != "thumbnail" || reps[1].ResourceID != "res-2" {
		t.Fatalf("representations are not ordered by kind: %+v", reps)
	}
	if !reps[0].CreatedAt.Equal(at) {
		t.Fatalf("representation created_at = %v, want %v", reps[0].CreatedAt, at)
	}
	if reps, err = s.Representations(ctx, "ver-3"); err != nil || len(reps) != 0 {
		t.Fatalf("representations of a bare version = %+v, %v", reps, err)
	}
}

// ---------------------------------------------------------------- concurrency

func TestCommitUsage_SQLiteCountsEveryConcurrentCommit(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	now := sqliteBaseTime()

	rawExec(t, s, `INSERT INTO user_storage_grants (user_id, granted_bytes, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		"usr-under", int64(1)<<20, query.Timestamp(now), query.Timestamp(now))
	// usr-over has a finite 1000 byte grant: eight concurrent 1000 byte commits
	// take it over and start the grace clock.
	rawExec(t, s, `INSERT INTO user_storage_grants (user_id, granted_bytes, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		"usr-over", int64(1000), query.Timestamp(now), query.Timestamp(now))

	const (
		writers = 8
		size    = 1000
	)
	start := make(chan struct{})
	errs := make(chan error, 2*writers)
	var wg sync.WaitGroup
	for _, user := range []string{"usr-under", "usr-over"} {
		for i := 0; i < writers; i++ {
			wg.Add(1)
			go func(userID string) {
				defer wg.Done()
				<-start
				if _, err := s.CommitUsage(ctx, userID, size, now); err != nil {
					errs <- err
				}
			}(user)
		}
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent commit: %v", err)
	}

	// The counter is a relative UPDATE, so a concurrent commit is never lost. The
	// three statements of CommitUsage are not one transaction, and this test holds
	// the store to exactly what it guarantees: every byte is counted.
	used, granted, overSince, err := s.State(ctx, "usr-under")
	if err != nil {
		t.Fatalf("state after concurrent commits: %v", err)
	}
	if used != writers*size {
		t.Fatalf("used after %d concurrent commits = %d, want %d", writers, used, writers*size)
	}
	if granted != int64(1)<<20 || !overSince.IsZero() {
		t.Fatalf("granted/over since = %d/%v, want the grant and no breach", granted, overSince)
	}

	// With a 1000 byte grant every writer breaches the limit, and all writers
	// share one instant, so the recorded breach instant is that instant.
	used, granted, overSince, err = s.State(ctx, "usr-over")
	if err != nil {
		t.Fatalf("state after concurrent commits: %v", err)
	}
	if used != writers*size || granted != 1000 {
		t.Fatalf("used/granted after %d concurrent commits = %d/%d, want %d/1000", writers, used, granted, writers*size)
	}
	if !overSince.Equal(now) {
		t.Fatalf("over limit since = %v, want %v", overSince, now)
	}
}
