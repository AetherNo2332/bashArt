package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/mail/api"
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
			*d = row[i].(string)
		case *int64:
			*d = row[i].(int64)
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
	affected  int64
	execErr   error
}

func (f *fakeDB) Exec(_ context.Context, statement string, args ...any) (int64, error) {
	f.execs = append(f.execs, statement)
	f.execArgs = append(f.execArgs, args)
	return f.affected, f.execErr
}

func (f *fakeDB) Query(_ context.Context, statement string, args ...any) (Rows, error) {
	f.queries = append(f.queries, statement)
	f.queryArgs = append(f.queryArgs, args)
	if len(f.script) == 0 {
		return &fakeRows{}, nil
	}
	next := f.script[0]
	f.script = f.script[1:]
	return next()
}

// Atomic lets the fake act as its own transaction for the shared tx.DB port;
// this store's own writes remain single statements.
func (f *fakeDB) Atomic(_ context.Context, fn func(tx.Tx) error) error { return fn(f) }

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

func TestLogDelivery_WritesAllColumnsWithReboundPlaceholders(t *testing.T) {
	db := &fakeDB{}
	s, err := New(Deps{DB: db, Dialect: Postgres})
	if err != nil {
		t.Fatal(err)
	}
	entry := api.EmailLog{
		ID: "log-1", UserID: "u1", ToAddress: "alice@example.com",
		Template: "verify_email", Subject: "your code", Status: "failed",
		Error: "smtp: 451", CreatedAt: now,
	}
	if err := s.LogDelivery(context.Background(), entry); err != nil {
		t.Fatalf("log delivery: %v", err)
	}
	if len(db.execs) != 1 {
		t.Fatalf("execs = %d, want 1", len(db.execs))
	}
	if !strings.Contains(db.execs[0], "INSERT INTO email_logs") ||
		!strings.Contains(db.execs[0], "VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)") {
		t.Fatalf("statement = %s", db.execs[0])
	}
	if strings.Contains(db.execs[0], "?") {
		t.Fatalf("postgres statement kept ? placeholders: %s", db.execs[0])
	}
	args := db.execArgs[0]
	if len(args) != 13 {
		t.Fatalf("args = %d, want 13", len(args))
	}
	if args[0] != "log-1" || args[2] != "alice@example.com" || args[5] != "failed" ||
		args[6] != "smtp: 451" || args[12] != "2026-12-14T12:00:00.000Z" {
		t.Fatalf("args = %#v", args)
	}
}

func TestLogDelivery_SQLiteKeepsQuestionMarks(t *testing.T) {
	db := &fakeDB{}
	s, err := New(Deps{DB: db, Dialect: SQLite})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.LogDelivery(context.Background(), api.EmailLog{ID: "log-1", Status: "sent", CreatedAt: now}); err != nil {
		t.Fatalf("log delivery: %v", err)
	}
	if !strings.Contains(db.execs[0], "VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)") {
		t.Fatalf("sqlite statement = %s", db.execs[0])
	}
}

func TestPurgeLogs_UsesTheFixedWidthCutoffAndReturnsTheCount(t *testing.T) {
	db := &fakeDB{affected: 7}
	s, err := New(Deps{DB: db, Dialect: Postgres})
	if err != nil {
		t.Fatal(err)
	}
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

func TestPurgeLogs_SQLiteKeepsQuestionMark(t *testing.T) {
	db := &fakeDB{}
	s, err := New(Deps{DB: db, Dialect: SQLite})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PurgeLogs(context.Background(), now.In(time.FixedZone("UTC+8", 8*3600))); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if db.execs[0] != "DELETE FROM email_logs WHERE created_at < ?" {
		t.Fatalf("sqlite purge statement = %s", db.execs[0])
	}
	if db.execArgs[0][0] != "2026-12-14T12:00:00.000Z" {
		t.Fatalf("cutoff arg = %v (must be normalised to UTC)", db.execArgs[0][0])
	}
}

func TestPurgeLogs_PropagatesStoreFailure(t *testing.T) {
	db := &fakeDB{execErr: errors.New("db down")}
	s, err := New(Deps{DB: db, Dialect: Postgres})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PurgeLogs(context.Background(), now); err == nil {
		t.Fatal("purge ignored the store failure")
	}
}