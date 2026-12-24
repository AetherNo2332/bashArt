package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/audit/api"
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
	execErr   error
}

func (f *fakeDB) Exec(_ context.Context, statement string, args ...any) (int64, error) {
	f.execs = append(f.execs, statement)
	f.execArgs = append(f.execArgs, args)
	return 1, f.execErr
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

func TestNew_ValidatesPort(t *testing.T) {
	if _, err := New(Deps{}); !errors.Is(err, ErrMissingDB) {
		t.Fatalf("nil DB accepted: %v", err)
	}
	s, err := New(Deps{DB: &fakeDB{}})
	if err != nil || s == nil {
		t.Fatalf("store = %v, %v", s, err)
	}
}

func TestInsert_UsesPortableSQLAndAllColumns(t *testing.T) {
	db := &fakeDB{}
	s, err := New(Deps{DB: db})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	err = s.Insert(context.Background(), api.Entry{
		ID: "id-1", ActorUserID: "admin", Action: "user.suspend",
		TargetType: "user", TargetID: "u9", Summary: "s",
		Reason: "operator note", RequestID: "req-1", TraceID: "trace-1",
		SnapshotUsername: "alice", SnapshotDisplayName: "Alice A", SnapshotAccount: "alice@example.com",
		Metadata: map[string]string{"request_id": "r1"}, CreatedAt: at,
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if len(db.execs) != 1 {
		t.Fatalf("execs = %d", len(db.execs))
	}
	statement := db.execs[0]
	if strings.Contains(statement, "$") || !strings.Contains(statement, "?") {
		t.Fatalf("statement should keep portable '?': %s", statement)
	}
	if got := strings.Count(statement, "?"); got != 14 {
		t.Fatalf("placeholder count = %d, want 14: %s", got, statement)
	}
	args := db.execArgs[0]
	if len(args) != 14 {
		t.Fatalf("args = %d", len(args))
	}
	if args[0] != "id-1" || args[1] != "admin" || args[3] != "user" || args[7] != "2026-12-14T10:00:00.000000000Z" {
		t.Fatalf("args = %#v", args)
	}
	if args[6] != `{"request_id":"r1"}` {
		t.Fatalf("metadata = %v", args[6])
	}
	if args[8] != "operator note" || args[9] != "req-1" || args[10] != "trace-1" {
		t.Fatalf("correlation args = %#v", args[8:11])
	}
	if args[11] != "alice" || args[12] != "Alice A" || args[13] != "alice@example.com" {
		t.Fatalf("snapshot args = %#v", args[11:14])
	}
}

func TestInsert_NilMetadataIsEmptyObject(t *testing.T) {
	db := &fakeDB{}
	s, _ := New(Deps{DB: db})
	if err := s.Insert(context.Background(), api.Entry{ID: "i", ActorUserID: "a", Action: "x", TargetType: "user"}); err != nil {
		t.Fatal(err)
	}
	if db.execArgs[0][6] != "{}" {
		t.Fatalf("metadata = %v", db.execArgs[0][6])
	}
}

func TestPage_ReturnsEntriesAndTotal(t *testing.T) {
	at := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{data: [][]any{{int64(2)}}}, nil },
		func() (Rows, error) {
			return &fakeRows{data: [][]any{
				{"id-1", "admin", "user.suspend", "user", "u9", "s", `{"request_id":"r1"}`, at.Format(time.RFC3339Nano), "why", "req-1", "trace-1", "alice", "Alice A", "alice@example.com"},
			}}, nil
		},
	}}
	s, _ := New(Deps{DB: db})
	entries, total, err := s.Page(context.Background(), api.Filter{ActorUserID: "admin", Limit: 10})
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	if total != 2 || len(entries) != 1 {
		t.Fatalf("total=%d entries=%d", total, len(entries))
	}
	if entries[0].Metadata["request_id"] != "r1" || !entries[0].CreatedAt.Equal(at) {
		t.Fatalf("row = %+v", entries[0])
	}
	if entries[0].Reason != "why" || entries[0].RequestID != "req-1" || entries[0].TraceID != "trace-1" {
		t.Fatalf("correlation columns not scanned: %+v", entries[0])
	}
	if entries[0].SnapshotUsername != "alice" || entries[0].SnapshotDisplayName != "Alice A" ||
		entries[0].SnapshotAccount != "alice@example.com" {
		t.Fatalf("snapshot columns not scanned: %+v", entries[0])
	}
	if strings.Contains(db.queries[1], "$") {
		t.Fatalf("sqlite statement rebound: %s", db.queries[1])
	}
	if !strings.HasSuffix(db.queries[1], "LIMIT ? OFFSET ?") {
		t.Fatalf("pagination missing: %s", db.queries[1])
	}
	if len(db.queryArgs[1]) != 3 {
		t.Fatalf("page args = %v", db.queryArgs[1])
	}
}

func TestPage_PropagatesScanAndQueryErrors(t *testing.T) {
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{data: [][]any{{int64(1)}}}, nil },
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{"id", "a", "x", "user", "", "", "{bad", time.Now().UTC().Format(time.RFC3339Nano), "", "", "", "", "", ""}}}, nil
		},
	}}
	s, _ := New(Deps{DB: db})
	if _, _, err := s.Page(context.Background(), api.Filter{Limit: 5}); err == nil {
		t.Fatal("invalid metadata accepted")
	}

	dbErr := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{err: errors.New("boom")}, nil },
	}}
	s2, _ := New(Deps{DB: dbErr})
	if _, _, err := s2.Page(context.Background(), api.Filter{Limit: 5}); err == nil {
		t.Fatal("row error swallowed")
	}
}

func TestPage_EmptyResultIsNotAnError(t *testing.T) {
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{}, nil },
		func() (Rows, error) { return &fakeRows{}, nil },
	}}
	s, _ := New(Deps{DB: db})
	entries, total, err := s.Page(context.Background(), api.Filter{})
	if err != nil || total != 0 || len(entries) != 0 {
		t.Fatalf("empty page = %v %d %v", entries, total, err)
	}
}
