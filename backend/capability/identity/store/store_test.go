package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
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
		switch target := dest[i].(type) {
		case *string:
			value, ok := row[i].(string)
			if !ok {
				return errors.New("scan: expected string")
			}
			*target = value
		case *int64:
			value, ok := row[i].(int64)
			if !ok {
				return errors.New("scan: expected int64")
			}
			*target = value
		case *any:
			*target = row[i]
		default:
			return errors.New("scan: unsupported target")
		}
	}
	return nil
}
func (f *fakeRows) Err() error   { return f.err }
func (f *fakeRows) Close() error { return nil }

type fakeTx struct {
	db    *fakeDB
	execs []string
	args  [][]any
}

func (t *fakeTx) Exec(_ context.Context, statement string, args ...any) (int64, error) {
	t.execs = append(t.execs, statement)
	t.args = append(t.args, args)
	return t.db.nextAffected(), t.db.execErr
}

func (t *fakeTx) Query(_ context.Context, statement string, args ...any) (Rows, error) {
	t.execs = append(t.execs, statement)
	t.args = append(t.args, args)
	return t.db.nextRows()
}

type fakeDB struct {
	execs       []string
	execArgs    [][]any
	queries     []string
	queryArgs   [][]any
	rowsScript  []func() (Rows, error)
	affected    []int64
	execErr     error
	defaultRows int64
	tx          *fakeTx
	atomicCalls int
}

func (f *fakeDB) nextAffected() int64 {
	if len(f.affected) == 0 {
		return f.defaultRows
	}
	value := f.affected[0]
	f.affected = f.affected[1:]
	return value
}

func (f *fakeDB) nextRows() (Rows, error) {
	if len(f.rowsScript) == 0 {
		return &fakeRows{}, nil
	}
	next := f.rowsScript[0]
	f.rowsScript = f.rowsScript[1:]
	return next()
}

func (f *fakeDB) Exec(_ context.Context, statement string, args ...any) (int64, error) {
	f.execs = append(f.execs, statement)
	f.execArgs = append(f.execArgs, args)
	return f.nextAffected(), f.execErr
}

func (f *fakeDB) Query(_ context.Context, statement string, args ...any) (Rows, error) {
	f.queries = append(f.queries, statement)
	f.queryArgs = append(f.queryArgs, args)
	return f.nextRows()
}

// Atomic lets the fake act as its own transaction and hand the callback a
// fakeTx, matching the shared tx.DB port.
func (f *fakeDB) Atomic(_ context.Context, fn func(tx.Tx) error) error {
	f.atomicCalls++
	f.tx = &fakeTx{db: f}
	return fn(f.tx)
}

func newStore(t *testing.T, db *fakeDB, dialect Dialect) *S {
	t.Helper()
	s, err := New(Deps{DB: db, Dialect: dialect})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return s
}

var now = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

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

func TestUserByLogin_RebindsAndScans(t *testing.T) {
	db := &fakeDB{rowsScript: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{
				"u1", "alice", "alice@example.com", "", "", "", "Alice", "preset", "", int64(2), "",
				"user", "active", int64(0), "default", "$2a$10$hash", "", "2026-12-14T10:00:00.000Z", "2026-12-14T11:00:00.000Z",
			}}}, nil
		},
	}}
	s := newStore(t, db, Postgres)
	user, err := s.UserByLogin(context.Background(), "alice")
	if err != nil {
		t.Fatalf("user by login: %v", err)
	}
	if user.ID != "u1" || user.Email != "alice@example.com" || user.AvatarVersion != 2 {
		t.Fatalf("user = %+v", user)
	}
	if !user.CreatedAt.Equal(time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("created at = %s", user.CreatedAt)
	}
	if !strings.Contains(db.queries[0], "$1") || strings.Contains(db.queries[0], "?") {
		t.Fatalf("statement not rebound: %s", db.queries[0])
	}
	if len(db.queryArgs[0]) != 3 {
		t.Fatalf("login args = %v", db.queryArgs[0])
	}
}

func TestUserByID_MissingIsUnauthenticated(t *testing.T) {
	s := newStore(t, &fakeDB{}, SQLite)
	_, err := s.UserByID(context.Background(), "nobody")
	if !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("missing account = %v", err)
	}
}

func TestCreateFirstAdmin_IsOneConditionalInsertUnderPostgresLock(t *testing.T) {
	// The advisory lock statement reports 0 rows; the conditional insert reports 1.
	db := &fakeDB{affected: []int64{0, 1}}
	s := newStore(t, db, Postgres)
	created, err := s.CreateFirstAdmin(context.Background(), api.User{
		ID: "u1", Username: "root", Role: "admin", Status: "active",
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create first admin: %v", err)
	}
	if !created {
		t.Fatal("created = false with one affected row")
	}
	if db.atomicCalls != 1 {
		t.Fatalf("tx calls = %d", db.atomicCalls)
	}
	if len(db.tx.execs) != 2 {
		t.Fatalf("tx statements = %d", len(db.tx.execs))
	}
	if !strings.Contains(db.tx.execs[0], "pg_advisory_xact_lock") {
		t.Fatalf("first statement is not the advisory lock: %s", db.tx.execs[0])
	}
	if !strings.Contains(db.tx.execs[1], "NOT EXISTS (SELECT 1 FROM users WHERE role = 'admin')") {
		t.Fatalf("conditional insert missing: %s", db.tx.execs[1])
	}
	if !strings.Contains(db.tx.execs[1], "$19") {
		t.Fatalf("insert is not rebound: %s", db.tx.execs[1])
	}
}

func TestCreateFirstAdmin_LostRaceReportsFalse(t *testing.T) {
	db := &fakeDB{affected: []int64{0}}
	s := newStore(t, db, SQLite)
	created, err := s.CreateFirstAdmin(context.Background(), api.User{ID: "u2", Role: "admin", CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatalf("create first admin: %v", err)
	}
	if created {
		t.Fatal("lost race reported created")
	}
}

// TestCreateFirstAdmin_AdvisoryLockIsPostgresOnly pins the dialect gate: the
// transaction-scoped advisory lock is a Postgres statement and must never be
// generated for SQLite. This asserts the generated SQL only; no Postgres server
// is involved.
func TestCreateFirstAdmin_AdvisoryLockIsPostgresOnly(t *testing.T) {
	postgres := &fakeDB{affected: []int64{0, 1}}
	if _, err := newStore(t, postgres, Postgres).CreateFirstAdmin(context.Background(), api.User{
		ID: "u1", Username: "root", Role: "admin", Status: "active", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("postgres create first admin: %v", err)
	}
	if len(postgres.tx.execs) != 2 {
		t.Fatalf("postgres statements = %d, want the lock plus the conditional insert", len(postgres.tx.execs))
	}
	if !strings.Contains(postgres.tx.execs[0], "pg_advisory_xact_lock") {
		t.Fatalf("postgres branch lost the advisory lock: %s", postgres.tx.execs[0])
	}
	if !strings.Contains(postgres.tx.execs[0], "$1") || strings.Contains(postgres.tx.execs[0], "?") {
		t.Fatalf("postgres advisory lock is not rebound: %s", postgres.tx.execs[0])
	}
	if !strings.Contains(postgres.tx.execs[1], "NOT EXISTS (SELECT 1 FROM users WHERE role = 'admin')") {
		t.Fatalf("postgres branch lost the conditional insert: %s", postgres.tx.execs[1])
	}
	if !strings.Contains(postgres.tx.execs[1], "$19") || strings.Contains(postgres.tx.execs[1], "?") {
		t.Fatalf("postgres insert is not rebound: %s", postgres.tx.execs[1])
	}

	sqlite := &fakeDB{affected: []int64{1}}
	if _, err := newStore(t, sqlite, SQLite).CreateFirstAdmin(context.Background(), api.User{
		ID: "u2", Username: "root", Role: "admin", Status: "active", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("sqlite create first admin: %v", err)
	}
	if len(sqlite.tx.execs) != 1 {
		t.Fatalf("sqlite statements = %d, want only the conditional insert", len(sqlite.tx.execs))
	}
	if strings.Contains(sqlite.tx.execs[0], "pg_advisory_xact_lock") {
		t.Fatalf("sqlite branch issued the postgres advisory lock: %s", sqlite.tx.execs[0])
	}
	if !strings.Contains(sqlite.tx.execs[0], "NOT EXISTS (SELECT 1 FROM users WHERE role = 'admin')") {
		t.Fatalf("sqlite branch lost the conditional insert: %s", sqlite.tx.execs[0])
	}
	if !strings.Contains(sqlite.tx.execs[0], "?") || strings.Contains(sqlite.tx.execs[0], "$1") {
		t.Fatalf("sqlite insert is not using portable placeholders: %s", sqlite.tx.execs[0])
	}
}

func TestUpdate_RevokesSessionsInTheSameTransaction(t *testing.T) {
	db := &fakeDB{affected: []int64{1, 3}}
	s := newStore(t, db, Postgres)
	user := api.User{ID: "u1", Username: "alice", Role: "user", Status: "active", CreatedAt: now, UpdatedAt: now}
	revoked, err := s.Update(context.Background(), user, user, true)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if revoked != 3 {
		t.Fatalf("revoked = %d", revoked)
	}
	if db.atomicCalls != 1 || len(db.tx.execs) != 2 {
		t.Fatalf("tx calls = %d statements = %d", db.atomicCalls, len(db.tx.execs))
	}
	if !strings.HasPrefix(db.tx.execs[1], "DELETE FROM auth_sessions WHERE user_id = ") {
		t.Fatalf("second statement is not the session purge: %s", db.tx.execs[1])
	}
}

func TestUpdate_WithoutRevokeLeavesSessionsAlone(t *testing.T) {
	db := &fakeDB{affected: []int64{1}}
	s := newStore(t, db, SQLite)
	user := api.User{ID: "u1", UpdatedAt: now}
	revoked, err := s.Update(context.Background(), user, user, false)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if revoked != 0 || len(db.tx.execs) != 1 {
		t.Fatalf("revoked = %d statements = %d", revoked, len(db.tx.execs))
	}
}

func TestUpdate_MissingAccountIsUnauthenticated(t *testing.T) {
	db := &fakeDB{affected: []int64{0}}
	s := newStore(t, db, SQLite)
	ghost := api.User{ID: "ghost", UpdatedAt: now}
	if _, err := s.Update(context.Background(), ghost, ghost, true); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("missing account update = %v", err)
	}
}

// TestUpdate_StaleSnapshotIsConflict pins the CAS classification: when the row
// still exists but its credential snapshot moved, the write is refused with
// api.ErrConflict (not "missing account"), and nothing is deleted.
func TestUpdate_StaleSnapshotIsConflict(t *testing.T) {
	db := &fakeDB{
		affected: []int64{0},
		rowsScript: []func() (Rows, error){
			func() (Rows, error) { return &fakeRows{data: [][]any{{int64(1)}}}, nil },
		},
	}
	s := newStore(t, db, Postgres)
	snapshot := api.User{ID: "u1", Status: "active", Email: "alice@example.com", PasswordHash: "old"}
	stale := snapshot
	stale.PasswordHash = "new"
	if _, err := s.Update(context.Background(), stale, snapshot, true); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("stale update = %v, want ErrConflict", err)
	}
	if len(db.tx.execs) != 2 {
		t.Fatalf("statements = %d, want the guarded UPDATE plus the existence read", len(db.tx.execs))
	}
	if !strings.Contains(db.tx.execs[0], "WHERE id = $18 AND status = $19 AND email = $20 AND password_hash = $21") {
		t.Fatalf("update is not guarded by the credential snapshot: %s", db.tx.execs[0])
	}
}

func TestIssue_LocksTheAccountRowBeforeInserting(t *testing.T) {
	db := &fakeDB{affected: []int64{1, 1}}
	s := newStore(t, db, Postgres)
	err := s.Issue(context.Background(), api.Session{
		ID: "s1", UserID: "u1", TokenHash: "hash", ExpiresAt: now.Add(time.Hour),
		CreatedAt: now, UpdatedAt: now,
		User: api.User{Status: "active", Email: "alice@example.com", PasswordHash: "hash"},
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if len(db.tx.execs) != 2 {
		t.Fatalf("statements = %d", len(db.tx.execs))
	}
	if !strings.HasPrefix(db.tx.execs[0], "UPDATE users SET updated_at = ") {
		t.Fatalf("first statement is not the row lock: %s", db.tx.execs[0])
	}
	if !strings.HasPrefix(db.tx.execs[1], "INSERT INTO auth_sessions") {
		t.Fatalf("second statement is not the insert: %s", db.tx.execs[1])
	}
}

func TestIssue_RefusesToMintASessionForAGhost(t *testing.T) {
	db := &fakeDB{affected: []int64{0}}
	s := newStore(t, db, SQLite)
	err := s.Issue(context.Background(), api.Session{ID: "s1", UserID: "ghost", TokenHash: "h", CreatedAt: now, UpdatedAt: now,
		User: api.User{Status: "active"}})
	if !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("ghost session = %v", err)
	}
	if len(db.tx.execs) != 1 {
		t.Fatalf("insert ran after the lock failed: %d statements", len(db.tx.execs))
	}
}

func TestByTokenHash_ScansNullableReauthentication(t *testing.T) {
	db := &fakeDB{rowsScript: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{
				"s1", "u1", "hash", "2026-12-14T11:00:00.000Z",
				"2026-12-15T12:00:00.000Z", "2026-12-14T10:00:00.000Z", "2026-12-14T11:00:00.000Z",
			}}}, nil
		},
	}}
	s := newStore(t, db, SQLite)
	session, err := s.ByTokenHash(context.Background(), "hash")
	if err != nil {
		t.Fatalf("by token hash: %v", err)
	}
	if session.UserID != "u1" || session.ReauthenticatedAt.IsZero() || session.ExpiresAt.IsZero() {
		t.Fatalf("session = %+v", session)
	}
}

func TestUpsert_ExistingBindingIsAConflictNotARelink(t *testing.T) {
	db := &fakeDB{affected: []int64{0}}
	s := newStore(t, db, Postgres)
	err := s.Upsert(context.Background(), api.Identity{ID: "i1", UserID: "u1", Provider: "oidc", Subject: "s1", CreatedAt: now, UpdatedAt: now})
	if !errors.Is(err, api.ErrConflict) {
		t.Fatalf("existing binding = %v", err)
	}
	if !strings.Contains(db.execs[0], "ON CONFLICT (provider, subject) WHERE subject <> '' DO NOTHING") {
		t.Fatalf("upsert does not protect the partial unique binding: %s", db.execs[0])
	}
}

func TestConsumeState_IsSingleUse(t *testing.T) {
	db := &fakeDB{
		affected: []int64{1, 0},
		rowsScript: []func() (Rows, error){
			func() (Rows, error) {
				return &fakeRows{data: [][]any{{
					"st1", "oidc", "hash", "verifier", "nonce-1", "u1", "", "/next", int64(1),
					"2026-12-14T12:10:00.000Z", "2026-12-14T12:00:01.000Z", "2026-12-14T12:00:00.000Z",
				}}}, nil
			},
		},
	}
	s := newStore(t, db, Postgres)
	state, found, err := s.ConsumeState(context.Background(), "hash", now)
	if err != nil || !found {
		t.Fatalf("first consume = %+v %v %v", state, found, err)
	}
	if !state.AcceptedTerms || state.CodeVerifier != "verifier" {
		t.Fatalf("state = %+v", state)
	}
	if state.Nonce != "nonce-1" {
		t.Fatalf("state nonce = %q, want nonce-1", state.Nonce)
	}
	if !strings.Contains(db.execs[0], "used_at IS NULL") {
		t.Fatalf("consume is not guarded: %s", db.execs[0])
	}
	if _, found, err := s.ConsumeState(context.Background(), "hash", now); err != nil || found {
		t.Fatalf("second consume = %v %v", found, err)
	}
}

func TestConsume_CountsTheAttemptAndGuardsTheBudget(t *testing.T) {
	db := &fakeDB{affected: []int64{1, 0}}
	s := newStore(t, db, Postgres)
	admitted, err := s.Consume(context.Background(), "c1", true, now)
	if err != nil || !admitted {
		t.Fatalf("matched consume = %v %v", admitted, err)
	}
	if !strings.Contains(db.execs[0], "used_at = $1") || !strings.Contains(db.execs[0], "attempts < $3") {
		t.Fatalf("matched consume statement = %s", db.execs[0])
	}
	admitted, err = s.Consume(context.Background(), "c1", false, now)
	if err != nil || admitted {
		t.Fatalf("exhausted consume = %v %v", admitted, err)
	}
	if strings.Contains(db.execs[1], "used_at = ") {
		t.Fatalf("mismatch attempt marked the code used: %s", db.execs[1])
	}
}

func TestLatest_ReturnsTheNewestCode(t *testing.T) {
	db := &fakeDB{rowsScript: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{
				"c1", "", "", "alice@example.com", "email", "login", "codehash", "",
				int64(2), "2026-12-14T12:10:00.000Z", "", "2026-12-14T12:00:00.000Z",
			}}}, nil
		},
	}}
	s := newStore(t, db, SQLite)
	code, found, err := s.Latest(context.Background(), "alice@example.com", "login")
	if err != nil || !found {
		t.Fatalf("latest = %+v %v %v", code, found, err)
	}
	if code.Attempts != 2 || code.Target != "alice@example.com" {
		t.Fatalf("code = %+v", code)
	}
}

func TestListByUser_EmptyIsNotAnError(t *testing.T) {
	s := newStore(t, &fakeDB{}, SQLite)
	bindings, err := s.ListByUser(context.Background(), "u1")
	if err != nil || len(bindings) != 0 {
		t.Fatalf("bindings = %v %v", bindings, err)
	}
}

func TestPurgeLogs_UsesTheFixedWidthCutoff(t *testing.T) {
	db := &fakeDB{affected: []int64{7}}
	s := newStore(t, db, Postgres)
	deleted, err := s.PurgeLogs(context.Background(), now)
	if err != nil || deleted != 7 {
		t.Fatalf("purge = %d %v", deleted, err)
	}
	if db.execArgs[0][0] != "2026-12-14T12:00:00.000Z" {
		t.Fatalf("cutoff arg = %v", db.execArgs[0][0])
	}
	if !strings.Contains(db.execs[0], "DELETE FROM email_logs WHERE created_at < $1") {
		t.Fatalf("purge statement = %s", db.execs[0])
	}
}

func TestCreate_UsesPlainColumnNamesNotTheProjection(t *testing.T) {
	db := &fakeDB{affected: []int64{1}}
	s := newStore(t, db, SQLite)
	err := s.Create(context.Background(), api.User{
		ID: "u1", Username: "alice", Email: "alice@example.com", Role: "user", Status: "active",
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if strings.Contains(db.execs[0], "COALESCE") || strings.Contains(db.execs[0], "CASE WHEN") {
		t.Fatalf("insert column list is the read projection: %s", db.execs[0])
	}
	if !strings.Contains(db.execs[0], "INSERT INTO users (id, username, email") {
		t.Fatalf("insert statement = %s", db.execs[0])
	}
}
