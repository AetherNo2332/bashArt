package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/policysettings/api"
)

// valuesShape restates the persistence port that api/deps.go declares and
// module.go names. It is redeclared here on purpose (the subpackage-port rule of
// the reference discipline, §4A.5): guard G3 forbids a store test from naming an
// api/deps.go port, and this compile-time assertion still fails the build if the
// adapter ever drifts from the shape assembly is going to inject.
type valuesShape interface {
	Get(ctx context.Context, key string) (api.Setting, bool, error)
	Set(ctx context.Context, setting api.Setting) error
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
		target, ok := dest[i].(*string)
		if !ok {
			return errors.New("unexpected scan target")
		}
		value, ok := row[i].(string)
		if !ok {
			return errors.New("unexpected column type")
		}
		*target = value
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

func TestSet_UpsertsAndRebinds(t *testing.T) {
	db := &fakeDB{}
	s, err := New(Deps{DB: db, Dialect: Postgres})
	if err != nil {
		t.Fatal(err)
	}
	created := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	updated := created.Add(time.Hour)
	err = s.Set(context.Background(), api.Setting{
		Key:       api.KeyAutoRefundEnabled,
		Value:     []byte(`true`),
		UpdatedBy: "admin-1",
		CreatedAt: created,
		UpdatedAt: updated,
	})
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	if len(db.execs) != 1 {
		t.Fatalf("execs = %d", len(db.execs))
	}
	statement := db.execs[0]
	if strings.Contains(statement, "?") || !strings.Contains(statement, "$5") {
		t.Fatalf("statement not rebound: %s", statement)
	}
	if !strings.Contains(statement, "ON CONFLICT (key) DO UPDATE") {
		t.Fatalf("upsert clause missing: %s", statement)
	}
	if strings.Contains(statement, "created_at = excluded.created_at") {
		t.Fatalf("created_at would be rewritten on update: %s", statement)
	}
	args := db.execArgs[0]
	if len(args) != 5 {
		t.Fatalf("args = %d", len(args))
	}
	if args[0] != api.KeyAutoRefundEnabled || args[1] != `true` || args[2] != "admin-1" {
		t.Fatalf("args = %#v", args)
	}
	if args[3] != created.Format(time.RFC3339Nano) || args[4] != updated.Format(time.RFC3339Nano) {
		t.Fatalf("timestamps = %v %v", args[3], args[4])
	}
}

func TestSet_UsesQuestionMarksForSQLite(t *testing.T) {
	db := &fakeDB{}
	s, _ := New(Deps{DB: db, Dialect: SQLite})
	if err := s.Set(context.Background(), api.Setting{Key: "k", Value: []byte(`1`)}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(db.execs[0], "$") || !strings.Contains(db.execs[0], "?") {
		t.Fatalf("sqlite statement rebound: %s", db.execs[0])
	}
}

func TestGet_FoundAndAbsent(t *testing.T) {
	at := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)
	value := at.Format(time.RFC3339Nano)
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{api.KeyAutoRefundEnabled, `true`, "admin-1", value, value}}}, nil
		},
		func() (Rows, error) { return &fakeRows{}, nil },
	}}
	s, _ := New(Deps{DB: db, Dialect: SQLite})

	setting, ok, err := s.Get(context.Background(), api.KeyAutoRefundEnabled)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if string(setting.Value) != `true` || setting.UpdatedBy != "admin-1" || !setting.UpdatedAt.Equal(at) {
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
			return &fakeRows{data: [][]any{{"k", `true`, "a", "not-a-time", "not-a-time"}}}, nil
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
				{api.KeyAutoRefundEnabled, `true`, "admin-1", value, value},
				{api.KeyAllowUserS3, `false`, "admin-2", value, value},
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
	if string(rows[api.KeyAutoRefundEnabled].Value) != `true` {
		t.Fatalf("row = %+v", rows[api.KeyAutoRefundEnabled])
	}
	statement := db.queries[0]
	if !strings.Contains(statement, "key IN ($1,$2,$3)") {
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
			return &fakeRows{data: [][]any{{"k", `1`, "a", time.Now().UTC().Format(time.RFC3339Nano), time.Now().UTC().Format(time.RFC3339Nano)}}, err: errors.New("stream broke")}, nil
		},
	}}
	s2, _ := New(Deps{DB: rowErr})
	if _, err := s2.Snapshot(context.Background(), []string{"k"}); err == nil {
		t.Fatal("row error swallowed")
	}
}
