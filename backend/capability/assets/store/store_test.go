package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/foundation/tx"
)

type fakeRows struct {
	data [][]any
	i    int
	err  error
}

func (f *fakeRows) Next() bool { f.i++; return f.i <= len(f.data) }

func (f *fakeRows) Scan(dest ...any) error {
	row := f.data[f.i-1]
	for i := range dest {
		switch d := dest[i].(type) {
		case *string:
			value, ok := row[i].(string)
			if !ok {
				return errors.New("unexpected string source")
			}
			*d = value
		case *int64:
			value, ok := row[i].(int64)
			if !ok {
				return errors.New("unexpected int64 source")
			}
			*d = value
		case *int32:
			switch v := row[i].(type) {
			case int32:
				*d = v
			case int64:
				*d = int32(v)
			default:
				return errors.New("unexpected int32 source")
			}
		case *int:
			switch v := row[i].(type) {
			case int:
				*d = v
			case int64:
				*d = int(v)
			default:
				return errors.New("unexpected int source")
			}
		default:
			return errors.New("unexpected scan target")
		}
	}
	return nil
}

func (f *fakeRows) Err() error   { return f.err }
func (f *fakeRows) Close() error { return nil }

type fakeDB struct {
	execs     []string
	execArgs  [][]any
	queries   []string
	queryArgs [][]any
	script    []func() (Rows, error)
	execErr   error
	queryErr  error
}

func (f *fakeDB) Exec(_ context.Context, statement string, args ...any) (int64, error) {
	f.execs = append(f.execs, statement)
	f.execArgs = append(f.execArgs, args)
	return 1, f.execErr
}

func (f *fakeDB) Query(_ context.Context, statement string, args ...any) (Rows, error) {
	f.queries = append(f.queries, statement)
	f.queryArgs = append(f.queryArgs, args)
	if f.queryErr != nil {
		return nil, f.queryErr
	}
	if len(f.script) == 0 {
		return &fakeRows{}, nil
	}
	next := f.script[0]
	f.script = f.script[1:]
	return next()
}

// Atomic is not supported by the statement-shape fake: the transaction paths
// (CommitResource, DeleteResourceRowThen, Release, Grant) are covered against
// real SQLite in store_sqlite_test.go and the accounting test file.
func (f *fakeDB) Atomic(context.Context, func(tx.Tx) error) error {
	return errors.New("fakeDB: transactions are covered by the SQLite tests")
}

func newStore(t *testing.T, db tx.DB, dialect Dialect) *S {
	t.Helper()
	s, err := New(Deps{DB: db, Dialect: dialect, Now: func() time.Time {
		return time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	}})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return s
}

func TestNew_ValidatesPortAndDialect(t *testing.T) {
	if _, err := New(Deps{}); !errors.Is(err, ErrMissingDB) {
		t.Fatalf("nil DB accepted: %v", err)
	}
	if _, err := New(Deps{DB: &fakeDB{}, Dialect: "oracle"}); err == nil {
		t.Fatal("unknown dialect accepted")
	}
	s, err := New(Deps{DB: &fakeDB{}})
	if err != nil || s.dialect != Postgres {
		t.Fatalf("default dialect = %v, %v", s.dialect, err)
	}
	if WrapSQL(nil) == nil {
		t.Fatal("WrapSQL returned nil")
	}
}

func TestInsertResource_RebindsEveryPlaceholder(t *testing.T) {
	db := &fakeDB{}
	s := newStore(t, db, Postgres)
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	err := s.InsertResource(context.Background(), api.Resource{
		ID: "r1", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/k", StoredBytes: 42,
		IngestMode: "direct", PlaybackStatus: "none", PlaybackObjectKey: "", UploadKey: "k", CreatedAt: at,
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if len(db.execs) != 1 {
		t.Fatalf("execs = %d", len(db.execs))
	}
	if !strings.Contains(db.execs[0], "$13") || strings.Contains(db.execs[0], "?") {
		t.Fatalf("statement not rebound: %s", db.execs[0])
	}
	args := db.execArgs[0]
	if len(args) != 13 {
		t.Fatalf("args = %d", len(args))
	}
	if args[0] != "r1" || args[1] != "u1" || args[4] != int64(42) || args[10] != "2026-12-14T10:00:00.000000000Z" {
		t.Fatalf("args = %#v", args)
	}
	if args[12] != "local" {
		t.Fatalf("storage_location default = %#v, want local", args[12])
	}
}

func TestResource_ReturnsNotFoundForAnEmptyResult(t *testing.T) {
	s := newStore(t, &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{}, nil },
	}}, SQLite)
	_, err := s.Resource(context.Background(), "u1", "missing")
	if !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestResource_ScansEveryColumn(t *testing.T) {
	at := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)
	s := newStore(t, &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{
				"r1", "u1", "video", "objects/u1/k", int64(42), "direct", "ready", "objects/u1/p", "none", "k", at.Format(time.RFC3339Nano),
				"local", "mp4:isom", "avc1", "mp4a", int64(640), int64(480), int64(5000), int64(1), int64(0), at.Format(time.RFC3339Nano), "",
			}}}, nil
		},
	}}, SQLite)
	got, err := s.Resource(context.Background(), "u1", "r1")
	if err != nil {
		t.Fatalf("resource: %v", err)
	}
	if got.ID != "r1" || got.PlaybackObjectKey != "objects/u1/p" || got.StoredBytes != 42 || !got.CreatedAt.Equal(at) {
		t.Fatalf("resource = %+v", got)
	}
	if got.StorageLocation != "local" || got.VideoCodec != "avc1" || got.Width != 640 || got.Height != 480 ||
		!got.FastStart || got.NeedsTranscode || got.ProbedAt.IsZero() {
		t.Fatalf("probe/location columns not scanned: %+v", got)
	}
}

func TestCommitUsage_StartsTheGraceClockOnlyOnFirstBreach(t *testing.T) {
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{data: [][]any{{at.Format(time.RFC3339Nano)}}}, nil },
	}}
	s := newStore(t, db, Postgres)
	overSince, err := s.CommitUsage(context.Background(), "u1", 100, at)
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if !overSince.Equal(at) {
		t.Fatalf("over since = %v", overSince)
	}
	if len(db.execs) != 2 {
		t.Fatalf("execs = %d", len(db.execs))
	}
	if !strings.Contains(db.execs[0], "user_storage_states") || !strings.Contains(db.execs[1], "over_limit_since") {
		t.Fatalf("unexpected statements: %#v", db.execs)
	}
}

func TestSession_RoundTripsThePartsDocument(t *testing.T) {
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	s := newStore(t, &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{
				"s1", "u1", "k1", int64(16 << 20), int64(8 << 20), "open", `{"parts":[0,1],"received":16777216}`, at.Format(time.RFC3339Nano),
			}}}, nil
		},
	}}, SQLite)
	got, err := s.Session(context.Background(), "u1", "k1")
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	if len(got.Parts) != 2 || got.ReceivedBytes != 16<<20 || !got.ExpiresAt.Equal(at) {
		t.Fatalf("session = %+v", got)
	}
}

func TestUpdateSessionParts_WritesTheDocument(t *testing.T) {
	db := &fakeDB{}
	s := newStore(t, db, Postgres)
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	if err := s.UpdateSessionParts(context.Background(), "s1", []int32{0, 1}, map[int32]int64{0: 40, 1: 60}, 100, "open", at); err != nil {
		t.Fatalf("update: %v", err)
	}
	doc, ok := db.execArgs[0][0].(string)
	if !ok || !strings.Contains(doc, `"parts":[0,1]`) || !strings.Contains(doc, `"received":100`) || !strings.Contains(doc, `"sizes"`) || !strings.Contains(doc, `"0":40`) || !strings.Contains(doc, `"1":60`) {
		t.Fatalf("parts doc = %v", db.execArgs[0][0])
	}
}

func TestClaimDeletionJobs_LeasesAndReturnsTheJobs(t *testing.T) {
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{
				"j1", "r1", "u1", "objects/u1/r1", "failed", int64(2), "owner-a", "", at.Format(time.RFC3339Nano), "oss down",
			}}}, nil
		},
	}}
	s := newStore(t, db, Postgres)
	jobs, err := s.ClaimDeletionJobs(context.Background(), "owner-a", at, 32, 2*time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if len(jobs) != 1 || jobs[0].ID != "j1" || jobs[0].Attempts != 2 || jobs[0].LeaseOwner != "owner-a" {
		t.Fatalf("jobs = %+v", jobs)
	}
	if len(db.execs) != 1 || !strings.Contains(db.execs[0], "lease_owner = $1") {
		t.Fatalf("lease statement missing: %#v", db.execs)
	}
	args := db.execArgs[0]
	if len(args) != 6 || args[0] != "owner-a" || args[5] != 32 {
		t.Fatalf("claim args = %#v", args)
	}
	if !strings.HasSuffix(db.queries[0], "LIMIT $2") {
		t.Fatalf("claim select not rebound: %s", db.queries[0])
	}
}

func TestUsageAndState_ScanBothAggregates(t *testing.T) {
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{data: [][]any{{int64(30), int64(10)}}}, nil },
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{int64(100), int64(500), "2026-12-01T00:00:00Z"}}}, nil
		},
	}}
	s := newStore(t, db, SQLite)
	capacity, daily, err := s.Usage(context.Background(), "u1", "2026-12-14", time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	if err != nil || capacity != 30 || daily != 10 {
		t.Fatalf("usage = %d/%d %v", capacity, daily, err)
	}
	used, granted, overSince, err := s.State(context.Background(), "u1")
	if err != nil || used != 100 || granted != 500 {
		t.Fatalf("state = %d/%d %v", used, granted, err)
	}
	if overSince.IsZero() {
		t.Fatal("over limit start not parsed")
	}
}

func TestAssetVersion_ScansThePinnedRow(t *testing.T) {
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{"v1", "a1", int32(3), "r1", at.Format(time.RFC3339Nano)}}}, nil
		},
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{"rep1", "v1", "thumbnail", "r2", at.Format(time.RFC3339Nano)}}}, nil
		},
	}}
	s := newStore(t, db, Postgres)
	version, err := s.AssetVersion(context.Background(), "a1", 3)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if version.Version != 3 || version.ResourceID != "r1" {
		t.Fatalf("version = %+v", version)
	}
	reps, err := s.Representations(context.Background(), "v1")
	if err != nil || len(reps) != 1 || reps[0].Kind != "thumbnail" {
		t.Fatalf("representations = %+v %v", reps, err)
	}
}

func TestErrorsArePropagated(t *testing.T) {
	db := &fakeDB{execErr: errors.New("boom"), queryErr: errors.New("boom")}
	s := newStore(t, db, Postgres)
	if err := s.InsertResource(context.Background(), api.Resource{ID: "r"}); err == nil {
		t.Fatal("exec error swallowed")
	}
	if _, err := s.Resource(context.Background(), "u", "r"); err == nil {
		t.Fatal("query error swallowed")
	}
}
