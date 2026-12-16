package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/foundation/tx"
)

// valuesShape restates the persistence port that api/deps.go declares and
// module.go names. It is redeclared here on purpose (the subpackage-port rule of
// the reference discipline, §4A.5): guard G3 forbids a store test from naming an
// api/deps.go port, and this compile-time assertion still fails the build if the
// adapter ever drifts from the shape assembly is going to inject.
type valuesShape interface {
	Get(ctx context.Context, key string) (api.Setting, bool, error)
	Set(ctx context.Context, setting api.Setting, expectedRevision int64, then func(tx.Tx) error) (api.Setting, error)
	Seed(ctx context.Context, setting api.Setting) (bool, error)
	Snapshot(ctx context.Context, keys []string) (map[string]api.Setting, error)
}

var _ valuesShape = (*S)(nil)

type fakeRows struct {
	data [][]any
	i    int
	err  error
}

func (f *fakeRows) Next() bool { f.i++; return f.i <= len(f.data) }

func (f *fakeRows) Scan(dest ...any) error {
	row := f.data[f.i-1]
	if len(row) != len(dest) {
		return errors.New("column count mismatch")
	}
	for i := range dest {
		switch target := dest[i].(type) {
		case *string:
			value, ok := row[i].(string)
			if !ok {
				return errors.New("unexpected column type")
			}
			*target = value
		case *int64:
			value, ok := row[i].(int64)
			if !ok {
				return errors.New("unexpected column type")
			}
			*target = value
		default:
			return errors.New("unexpected scan target")
		}
	}
	return nil
}

func (f *fakeRows) Err() error   { return f.err }
func (f *fakeRows) Close() error { return nil }

type fakeDB struct {
	execs         []string
	execArgs      [][]any
	execAffected  int64
	queries       []string
	queryArgs     [][]any
	script        []func() (Rows, error)
	execErr       error
	queryErr      error
	atomicCalls   int
	atomicFnError error
}

func (f *fakeDB) Exec(_ context.Context, statement string, args ...any) (int64, error) {
	f.execs = append(f.execs, statement)
	f.execArgs = append(f.execArgs, args)
	if f.execErr != nil {
		return 0, f.execErr
	}
	if f.execAffected == 0 {
		return 1, nil
	}
	if f.execAffected < 0 {
		return 0, nil
	}
	return f.execAffected, nil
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

// Atomic lets the fake act as its own transaction: the statement log is the
// same, and the callback sees the same Exec/Query methods.
func (f *fakeDB) Atomic(_ context.Context, fn func(tx.Tx) error) error {
	f.atomicCalls++
	if f.atomicFnError != nil {
		return f.atomicFnError
	}
	return fn(f)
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
	if WrapSQL(nil, SQLite) == nil {
		t.Fatal("WrapSQL returned nil")
	}
}

func TestSet_CreateUsesInsertOnlyAndRebinds(t *testing.T) {
	created := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	value := created.Format(time.RFC3339Nano)
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{api.KeyAutoRefundEnabled, `true`, "admin-1", value, value, int64(1)}}}, nil
		},
	}}
	s, err := New(Deps{DB: db, Dialect: Postgres})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Set(context.Background(), api.Setting{
		Key:       api.KeyAutoRefundEnabled,
		Value:     []byte(`true`),
		UpdatedBy: "admin-1",
		CreatedAt: created,
		UpdatedAt: created,
	}, 0, nil)
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	if got.Revision != 1 || got.Key != api.KeyAutoRefundEnabled {
		t.Fatalf("returned setting = %+v", got)
	}
	if len(db.execs) != 1 {
		t.Fatalf("execs = %d", len(db.execs))
	}
	statement := db.execs[0]
	if strings.Contains(statement, "?") || !strings.Contains(statement, "$5") {
		t.Fatalf("statement not rebound: %s", statement)
	}
	if !strings.Contains(statement, "ON CONFLICT (key) DO NOTHING") {
		t.Fatalf("create-only clause missing: %s", statement)
	}
	if strings.Contains(statement, "DO UPDATE") {
		t.Fatalf("create path would overwrite an existing row: %s", statement)
	}
	args := db.execArgs[0]
	if len(args) != 5 {
		t.Fatalf("args = %d", len(args))
	}
	if args[0] != api.KeyAutoRefundEnabled || args[1] != `true` || args[2] != "admin-1" {
		t.Fatalf("args = %#v", args)
	}
	if args[3] != created.Format(time.RFC3339Nano) || args[4] != created.Format(time.RFC3339Nano) {
		t.Fatalf("timestamps = %v %v", args[3], args[4])
	}
}

func TestSet_UpdateConditionallyMatchesRevision(t *testing.T) {
	created := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	updated := created.Add(time.Hour)
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{api.KeyAllowUserS3, `false`, "admin-2", created.Format(time.RFC3339Nano), updated.Format(time.RFC3339Nano), int64(2)}}}, nil
		},
	}}
	s, _ := New(Deps{DB: db, Dialect: SQLite})
	got, err := s.Set(context.Background(), api.Setting{
		Key: api.KeyAllowUserS3, Value: []byte(`false`), UpdatedBy: "admin-2",
		CreatedAt: created, UpdatedAt: updated,
	}, 1, nil)
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	if got.Revision != 2 {
		t.Fatalf("revision = %d, want 2", got.Revision)
	}
	statement := db.execs[0]
	if !strings.Contains(statement, "WHERE key = ? AND revision = ?") {
		t.Fatalf("update is not revision-guarded: %s", statement)
	}
	if !strings.Contains(statement, "revision = revision + 1") {
		t.Fatalf("update does not advance revision: %s", statement)
	}
	if strings.Contains(statement, "$") {
		t.Fatalf("sqlite statement rebound: %s", statement)
	}
	args := db.execArgs[0]
	if len(args) != 5 || args[3] != api.KeyAllowUserS3 || args[4] != int64(1) {
		t.Fatalf("args = %#v", args)
	}
}

func TestSet_ZeroAffectedRowsIsRevisionConflict(t *testing.T) {
	for _, expected := range []int64{0, 3} {
		db := &fakeDB{execAffected: -1}
		// A negative override means "zero rows affected".
		s, _ := New(Deps{DB: db, Dialect: SQLite})
		_, err := s.Set(context.Background(), api.Setting{Key: api.KeyAllowUserS3, Value: []byte(`true`)}, expected, nil)
		if !errors.Is(err, api.ErrRevisionConflict) {
			t.Fatalf("expected=%d: err = %v, want ErrRevisionConflict", expected, err)
		}
		if len(db.queries) != 0 {
			t.Fatalf("expected=%d: conflict still ran the read-back", expected)
		}
	}
}

func TestSet_RunsAuditCallbackInTheSameTransaction(t *testing.T) {
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	value := at.Format(time.RFC3339Nano)
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{api.KeyAllowUserS3, `true`, "admin-1", value, value, int64(1)}}}, nil
		},
	}}
	s, _ := New(Deps{DB: db, Dialect: SQLite})
	called := false
	if _, err := s.Set(context.Background(), api.Setting{Key: api.KeyAllowUserS3, Value: []byte(`true`)}, 0, func(got tx.Tx) error {
		called = true
		if got == nil {
			t.Fatal("callback received a nil transaction")
		}
		return nil
	}); err != nil {
		t.Fatalf("set: %v", err)
	}
	if !called || db.atomicCalls != 1 {
		t.Fatalf("callback called=%v atomic=%d", called, db.atomicCalls)
	}
}

func TestSet_CallbackFailureIsReturned(t *testing.T) {
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	value := at.Format(time.RFC3339Nano)
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{api.KeyAllowUserS3, `true`, "admin-1", value, value, int64(1)}}}, nil
		},
	}}
	s, _ := New(Deps{DB: db, Dialect: SQLite})
	boom := errors.New("audit insert failed")
	if _, err := s.Set(context.Background(), api.Setting{Key: api.KeyAllowUserS3, Value: []byte(`true`)}, 0, func(tx.Tx) error {
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("callback error swallowed: %v", err)
	}
}

func TestSet_RejectsNegativeRevisionBeforeTouchingTheDatabase(t *testing.T) {
	db := &fakeDB{}
	s, _ := New(Deps{DB: db})
	if _, err := s.Set(context.Background(), api.Setting{Key: "k", Value: []byte(`1`)}, -1, nil); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("err = %v, want ErrInvalidValue", err)
	}
	if db.atomicCalls != 0 || len(db.execs) != 0 {
		t.Fatalf("negative revision reached the database")
	}
}

func TestSeed_InsertsOnlyWhenAbsent(t *testing.T) {
	db := &fakeDB{}
	s, _ := New(Deps{DB: db, Dialect: SQLite})
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	inserted, err := s.Seed(context.Background(), api.Setting{
		Key: api.KeyAutoRefundEnabled, Value: []byte(`false`), UpdatedBy: "system:seed", CreatedAt: at, UpdatedAt: at,
	})
	if err != nil || !inserted {
		t.Fatalf("seed inserted=%v err=%v", inserted, err)
	}
	statement := db.execs[0]
	if !strings.Contains(statement, "ON CONFLICT (key) DO NOTHING") || strings.Contains(statement, "DO UPDATE") {
		t.Fatalf("seed would overwrite an existing row: %s", statement)
	}
	if len(db.execArgs[0]) != 5 {
		t.Fatalf("seed args = %v", db.execArgs[0])
	}

	// Zero affected rows means the key already existed: reported as "not inserted".
	db2 := &fakeDB{execAffected: -1}
	s2, _ := New(Deps{DB: db2, Dialect: SQLite})
	inserted, err = s2.Seed(context.Background(), api.Setting{Key: api.KeyAutoRefundEnabled, Value: []byte(`false`)})
	if err != nil || inserted {
		t.Fatalf("existing key reported inserted=%v err=%v", inserted, err)
	}
}

func TestGet_FoundAndAbsent(t *testing.T) {
	at := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)
	value := at.Format(time.RFC3339Nano)
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{api.KeyAutoRefundEnabled, `true`, "admin-1", value, value, int64(3)}}}, nil
		},
		func() (Rows, error) { return &fakeRows{}, nil },
	}}
	s, _ := New(Deps{DB: db, Dialect: SQLite})

	setting, ok, err := s.Get(context.Background(), api.KeyAutoRefundEnabled)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if string(setting.Value) != `true` || setting.UpdatedBy != "admin-1" || !setting.UpdatedAt.Equal(at) || setting.Revision != 3 {
		t.Fatalf("row = %+v", setting)
	}
	if len(db.queryArgs[0]) != 1 || db.queryArgs[0][0] != api.KeyAutoRefundEnabled {
		t.Fatalf("args = %v", db.queryArgs[0])
	}
	if strings.Contains(db.queries[0], "$") {
		t.Fatalf("sqlite statement rebound: %s", db.queries[0])
	}

	missing, ok, err := s.Get(context.Background(), api.KeyAllowUserS3)
	if err != nil || ok {
		t.Fatalf("absent row ok=%v err=%v", ok, err)
	}
	if missing.Key != "" {
		t.Fatalf("absent row returned %+v", missing)
	}
}

func TestGet_PropagatesQueryAndRowErrors(t *testing.T) {
	db := &fakeDB{queryErr: errors.New("connection reset")}
	s, _ := New(Deps{DB: db})
	if _, _, err := s.Get(context.Background(), "k"); err == nil {
		t.Fatal("query error swallowed")
	}

	broken := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{"k", `true`, "a", "not-a-time", "not-a-time", int64(1)}}}, nil
		},
	}}
	s2, _ := New(Deps{DB: broken})
	if _, _, err := s2.Get(context.Background(), "k"); err == nil {
		t.Fatal("malformed timestamp accepted")
	}

	rowErr := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{err: errors.New("stream broke")}, nil },
	}}
	s3, _ := New(Deps{DB: rowErr})
	if _, _, err := s3.Get(context.Background(), "k"); err == nil {
		t.Fatal("row error swallowed")
	}
}

func TestSnapshot_BuildsInClause(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	value := at.Format(time.RFC3339Nano)
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{
				{api.KeyAutoRefundEnabled, `true`, "admin-1", value, value, int64(1)},
				{api.KeyAllowUserS3, `false`, "admin-2", value, value, int64(2)},
			}}, nil
		},
	}}
	s, _ := New(Deps{DB: db, Dialect: Postgres})
	keys := []string{api.KeyAutoRefundEnabled, api.KeyAllowUserS3, api.KeySMSEmailRegistration}
	rows, err := s.Snapshot(context.Background(), keys)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %v", rows)
	}
	if string(rows[api.KeyAutoRefundEnabled].Value) != `true` || rows[api.KeyAllowUserS3].Revision != 2 {
		t.Fatalf("row = %+v / %+v", rows[api.KeyAutoRefundEnabled], rows[api.KeyAllowUserS3])
	}
	statement := db.queries[0]
	if !strings.Contains(statement, "key IN ($1, $2, $3)") {
		t.Fatalf("in clause = %s", statement)
	}
	if len(db.queryArgs[0]) != 3 || db.queryArgs[0][2] != api.KeySMSEmailRegistration {
		t.Fatalf("args = %v", db.queryArgs[0])
	}
}

func TestSnapshot_EmptyKeysNeverQueries(t *testing.T) {
	db := &fakeDB{}
	s, _ := New(Deps{DB: db})
	rows, err := s.Snapshot(context.Background(), nil)
	if err != nil || len(rows) != 0 {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
	if len(db.queries) != 0 {
		t.Fatalf("queries = %d, want 0", len(db.queries))
	}
}

func TestSnapshot_PropagatesErrors(t *testing.T) {
	db := &fakeDB{queryErr: errors.New("boom")}
	s, _ := New(Deps{DB: db})
	if _, err := s.Snapshot(context.Background(), []string{"k"}); err == nil {
		t.Fatal("query error swallowed")
	}

	rowErr := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			now := time.Now().UTC().Format(time.RFC3339Nano)
			return &fakeRows{data: [][]any{{"k", `1`, "a", now, now, int64(1)}}, err: errors.New("stream broke")}, nil
		},
	}}
	s2, _ := New(Deps{DB: rowErr})
	if _, err := s2.Snapshot(context.Background(), []string{"k"}); err == nil {
		t.Fatal("row error swallowed")
	}
}
