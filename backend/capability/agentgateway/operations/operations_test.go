package operations

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/foundation/tx"
)

// fakeDB is an in-memory fake of the neutral tx.DB port. It proves the
// journal facade's validation, intent/terminal transitions and conflict rules
// without a database driver, HTTP or filesystem (the real SQL adapter is
// covered by capability/agentgateway/operations/store tests).
type fakeDB struct {
	atomicCalls int
	execCalls   int
	lastExecSQL string
	lastExecArg []any
	execRows    int64
	execErr     error
	atomicErr   error
	queryRows   []*fakeRows
	queryErr    error
}

func (f *fakeDB) Exec(context.Context, string, ...any) (int64, error) {
	return 0, errors.New("operations: fakeDB.Exec is not used by the journal")
}

func (f *fakeDB) Query(_ context.Context, statement string, _ ...any) (tx.Rows, error) {
	f.lastExecSQL = statement
	if f.queryErr != nil {
		return nil, f.queryErr
	}
	if len(f.queryRows) == 0 {
		return &fakeRows{}, nil
	}
	rows := f.queryRows[0]
	f.queryRows = f.queryRows[1:]
	return rows, nil
}

func (f *fakeDB) Atomic(_ context.Context, fn func(tx.Tx) error) error {
	f.atomicCalls++
	if f.atomicErr != nil {
		return f.atomicErr
	}
	return fn(&fakeTx{db: f})
}

type fakeTx struct{ db *fakeDB }

func (t *fakeTx) Exec(_ context.Context, statement string, args ...any) (int64, error) {
	t.db.execCalls++
	t.db.lastExecSQL = statement
	t.db.lastExecArg = append([]any(nil), args...)
	if t.db.execErr != nil {
		return 0, t.db.execErr
	}
	return t.db.execRows, nil
}

func (t *fakeTx) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return t.db.Query(ctx, statement, args...)
}

type fakeRows struct {
	rows    [][]any
	idx     int
	current []any
	err     error
}

func (r *fakeRows) Next() bool {
	if r.idx >= len(r.rows) {
		return false
	}
	r.current = r.rows[r.idx]
	r.idx++
	return true
}

func (r *fakeRows) Scan(dest ...any) error {
	if len(dest) != len(r.current) {
		return errors.New("operations: fake row column count mismatch")
	}
	for i, target := range dest {
		switch ptr := target.(type) {
		case *string:
			value, ok := r.current[i].(string)
			if !ok {
				return errors.New("operations: fake row is not a string")
			}
			*ptr = value
		case *int:
			value, ok := r.current[i].(int)
			if !ok {
				return errors.New("operations: fake row is not an int")
			}
			*ptr = value
		default:
			return errors.New("operations: unsupported fake scan target")
		}
	}
	return nil
}

func (r *fakeRows) Err() error   { return r.err }
func (r *fakeRows) Close() error { return nil }

var fixedNow = time.Date(2026, 12, 17, 10, 0, 0, 123000000, time.UTC)

func newFakeJournal(t *testing.T, db *fakeDB) *T {
	t.Helper()
	journal, err := New(Deps{DB: db, Dialect: SQLite, Now: func() time.Time { return fixedNow }})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return journal
}

func validIntent() Intent {
	return Intent{
		OwnerUserID: "user-a", IdemKey: "op_1", RunID: "run_1", OperationID: "batch:0",
		ToolName: "critique.review.start", ToolVersion: 1, RequestDigest: "digest_a",
		ScopeJSON: `{"type":"asset","id":"asset-1"}`,
	}
}

func rowFor(intent Intent, status, resultJSON, errorJSON string, updated time.Time) []any {
	return []any{
		intent.OwnerUserID, intent.IdemKey, intent.RunID, intent.OperationID,
		intent.ToolName, intent.ToolVersion, intent.RequestDigest, intent.ScopeJSON,
		status, resultJSON, errorJSON,
		timestamp(fixedNow), timestamp(updated),
	}
}

func TestNew_ValidatesDeps(t *testing.T) {
	if _, err := New(Deps{}); !errors.Is(err, ErrMissingDB) {
		t.Fatalf("New without DB error = %v, want ErrMissingDB", err)
	}
	db := &fakeDB{}
	if _, err := New(Deps{DB: db, Dialect: "mysql"}); !errors.Is(err, ErrUnsupportedDialect) {
		t.Fatalf("New with unknown dialect error = %v, want ErrUnsupportedDialect", err)
	}
	journal, err := New(Deps{DB: db})
	if err != nil || journal == nil {
		t.Fatalf("New with defaults: journal=%v err=%v", journal, err)
	}
	if journal.dialect != Postgres {
		t.Fatalf("default dialect = %q, want postgres", journal.dialect)
	}
	if journal.now == nil {
		t.Fatal("default Now is nil")
	}
	if got := journal.sql(selectOperationSQL); !strings.Contains(got, "$1") || strings.Contains(got, "?") {
		t.Fatalf("postgres select SQL was not rebound: %s", got)
	}
	sqlite := newFakeJournal(t, db)
	if got := sqlite.sql(selectOperationSQL); !strings.Contains(got, "?") {
		t.Fatalf("sqlite select SQL was rebound: %s", got)
	}
}

func TestBegin_ValidatesIntentBeforeTouchingDB(t *testing.T) {
	db := &fakeDB{}
	journal := newFakeJournal(t, db)
	cases := []struct {
		name   string
		mutate func(*Intent)
	}{
		{"owner", func(i *Intent) { i.OwnerUserID = "" }},
		{"idem_key", func(i *Intent) { i.IdemKey = " " }},
		{"run_id", func(i *Intent) { i.RunID = "" }},
		{"operation_id", func(i *Intent) { i.OperationID = "" }},
		{"tool_name", func(i *Intent) { i.ToolName = "" }},
		{"tool_version", func(i *Intent) { i.ToolVersion = 0 }},
		{"request_digest", func(i *Intent) { i.RequestDigest = "" }},
		{"scope_json_empty", func(i *Intent) { i.ScopeJSON = "" }},
		{"scope_json_invalid", func(i *Intent) { i.ScopeJSON = "{" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			intent := validIntent()
			tc.mutate(&intent)
			if _, _, err := journal.Begin(context.Background(), intent); !errors.Is(err, ErrInvalid) {
				t.Fatalf("Begin error = %v, want ErrInvalid", err)
			}
		})
	}
	if db.atomicCalls != 0 {
		t.Fatalf("invalid intents touched the database %d times", db.atomicCalls)
	}
}

func TestBegin_CreatesIntentRow(t *testing.T) {
	db := &fakeDB{execRows: 1}
	journal := newFakeJournal(t, db)
	entry, created, err := journal.Begin(context.Background(), validIntent())
	if err != nil || !created {
		t.Fatalf("Begin created=%v err=%v", created, err)
	}
	if entry.Status != StatusIntent || entry.OwnerUserID != "user-a" || entry.IdemKey != "op_1" ||
		entry.RequestDigest != "digest_a" || entry.ResultJSON != "" || entry.ErrorJSON != "" {
		t.Fatalf("created entry = %+v", entry)
	}
	if !entry.CreatedAt.Equal(fixedNow) || !entry.UpdatedAt.Equal(fixedNow) {
		t.Fatalf("created timestamps = %v / %v", entry.CreatedAt, entry.UpdatedAt)
	}
	if db.atomicCalls != 1 || db.execCalls != 1 {
		t.Fatalf("atomic calls=%d exec calls=%d, want 1/1", db.atomicCalls, db.execCalls)
	}
	if !strings.Contains(db.lastExecSQL, "ON CONFLICT (owner_user_id, idem_key) DO NOTHING") {
		t.Fatalf("insert SQL does not use atomic conflict handling: %s", db.lastExecSQL)
	}
	if len(db.lastExecArg) != 13 {
		t.Fatalf("insert arg count = %d, want 13", len(db.lastExecArg))
	}
	if got := db.lastExecArg[8]; got != StatusIntent {
		t.Fatalf("insert status arg = %v, want intent", got)
	}
	if got := db.lastExecArg[9]; got != "" {
		t.Fatalf("insert result arg = %v, want empty", got)
	}
}

func TestBegin_ReusesExistingIntentAndRejectsDifferentRequest(t *testing.T) {
	intent := validIntent()
	db := &fakeDB{execRows: 0, queryRows: []*fakeRows{{rows: [][]any{
		rowFor(intent, StatusIntent, "", "", fixedNow),
	}}}}
	journal := newFakeJournal(t, db)
	entry, created, err := journal.Begin(context.Background(), intent)
	if err != nil || created {
		t.Fatalf("Begin existing created=%v err=%v", created, err)
	}
	if entry.Status != StatusIntent || entry.RequestDigest != intent.RequestDigest {
		t.Fatalf("existing entry = %+v", entry)
	}

	// Same idem_key with a different request digest/binding is a conflict.
	changed := intent
	changed.RequestDigest = "digest_b"
	db = &fakeDB{execRows: 0, queryRows: []*fakeRows{{rows: [][]any{
		rowFor(intent, StatusIntent, "", "", fixedNow),
	}}}}
	journal = newFakeJournal(t, db)
	if _, created, err := journal.Begin(context.Background(), changed); !errors.Is(err, ErrIdempotencyConflict) || created {
		t.Fatalf("Begin different digest created=%v err=%v, want ErrIdempotencyConflict", created, err)
	}
	for _, mutate := range []func(*Intent){
		func(i *Intent) { i.RunID = "run_2" },
		func(i *Intent) { i.OperationID = "batch:1" },
		func(i *Intent) { i.ToolName = "critique.review.cancel" },
		func(i *Intent) { i.ToolVersion = 2 },
		func(i *Intent) { i.ScopeJSON = `{"type":"asset","id":"asset-2"}` },
	} {
		other := intent
		mutate(&other)
		db = &fakeDB{execRows: 0, queryRows: []*fakeRows{{rows: [][]any{
			rowFor(intent, StatusIntent, "", "", fixedNow),
		}}}}
		journal = newFakeJournal(t, db)
		if _, _, err := journal.Begin(context.Background(), other); !errors.Is(err, ErrIdempotencyConflict) {
			t.Fatalf("Begin changed binding error = %v, want ErrIdempotencyConflict", err)
		}
	}
}

func TestCompleteAndFail_AreIdempotentAndNeverOverwriteTerminal(t *testing.T) {
	intent := validIntent()
	db := &fakeDB{execRows: 1, queryRows: []*fakeRows{{rows: [][]any{
		rowFor(intent, StatusSucceeded, `{"status":"ok","content":[]}`, "", fixedNow.Add(time.Second)),
	}}}}
	journal := newFakeJournal(t, db)
	entry, err := journal.Complete(context.Background(), intent.OwnerUserID, intent.IdemKey, intent.RequestDigest, `{"status":"ok","content":[]}`)
	if err != nil || entry.Status != StatusSucceeded || entry.ResultJSON != `{"status":"ok","content":[]}` {
		t.Fatalf("Complete entry=%+v err=%v", entry, err)
	}
	if len(db.lastExecArg) != 8 || db.lastExecArg[0] != StatusSucceeded || db.lastExecArg[7] != StatusIntent {
		t.Fatalf("update args = %#v", db.lastExecArg)
	}

	// Completing again after a concurrent terminal write returns the stored
	// terminal row unchanged (UPDATE matched only status='intent').
	db = &fakeDB{execRows: 0, queryRows: []*fakeRows{{rows: [][]any{
		rowFor(intent, StatusSucceeded, `{"status":"ok","content":[]}`, "", fixedNow.Add(time.Second)),
	}}}}
	journal = newFakeJournal(t, db)
	entry, err = journal.Complete(context.Background(), intent.OwnerUserID, intent.IdemKey, intent.RequestDigest, `{"status":"ok","content":[{"kind":"text","text":"late"}]}`)
	if err != nil || entry.ResultJSON != `{"status":"ok","content":[]}` {
		t.Fatalf("Complete replay entry=%+v err=%v", entry, err)
	}

	// A failed result also lands terminally with its error document, and a
	// later Complete cannot overwrite it.
	failDB := &fakeDB{execRows: 1, queryRows: []*fakeRows{{rows: [][]any{
		rowFor(intent, StatusFailed, `{"status":"error","content":[],"error":{"class":"unavailable","message":"down","retryable":false}}`,
			`{"class":"unavailable","message":"down","retryable":false}`, fixedNow.Add(2*time.Second)),
	}}}}
	journal = newFakeJournal(t, failDB)
	entry, err = journal.Fail(context.Background(), intent.OwnerUserID, intent.IdemKey, intent.RequestDigest,
		`{"status":"error","content":[],"error":{"class":"unavailable","message":"down","retryable":false}}`,
		`{"class":"unavailable","message":"down","retryable":false}`)
	if err != nil || entry.Status != StatusFailed || entry.ErrorJSON == "" {
		t.Fatalf("Fail entry=%+v err=%v", entry, err)
	}
	if got := failDB.lastExecArg[0]; got != StatusFailed {
		t.Fatalf("Fail update status = %v", got)
	}

	// Digest mismatch is a conflict, not a silent overwrite or a replay.
	conflictDB := &fakeDB{execRows: 0, queryRows: []*fakeRows{{rows: [][]any{
		rowFor(intent, StatusSucceeded, `{"status":"ok","content":[]}`, "", fixedNow),
	}}}}
	journal = newFakeJournal(t, conflictDB)
	if _, err := journal.Complete(context.Background(), intent.OwnerUserID, intent.IdemKey, "other-digest", `{"status":"ok","content":[]}`); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("Complete with wrong digest error = %v, want ErrIdempotencyConflict", err)
	}
	conflictDB = &fakeDB{execRows: 0, queryRows: []*fakeRows{{rows: [][]any{
		rowFor(intent, StatusSucceeded, `{"status":"ok","content":[]}`, "", fixedNow),
	}}}}
	journal = newFakeJournal(t, conflictDB)
	if _, err := journal.Fail(context.Background(), intent.OwnerUserID, intent.IdemKey, "other-digest", `{"status":"error","content":[]}`, ""); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("Fail with wrong digest error = %v, want ErrIdempotencyConflict", err)
	}
}

func TestCompleteAndFail_RejectInvalidInput(t *testing.T) {
	journal := newFakeJournal(t, &fakeDB{})
	if _, err := journal.Complete(context.Background(), "", "k", "d", `{}`); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Complete empty owner error = %v", err)
	}
	if _, err := journal.Complete(context.Background(), "u", "k", "d", "not-json"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Complete invalid result error = %v", err)
	}
	if _, err := journal.Fail(context.Background(), "u", "k", "d", `{"status":"error","content":[]}`, "not-json"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Fail invalid error json error = %v", err)
	}
	if _, err := journal.Fail(context.Background(), "u", "k", "d", "", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Fail empty result error = %v", err)
	}
}

func TestGet_ReturnsNotFoundAndParsesStoredRow(t *testing.T) {
	intent := validIntent()
	db := &fakeDB{}
	journal := newFakeJournal(t, db)
	if entry, found, err := journal.Get(context.Background(), "user-a", "missing"); err != nil || found || entry.IdemKey != "" {
		t.Fatalf("Get missing entry=%+v found=%v err=%v", entry, found, err)
	}
	if _, _, err := journal.Get(context.Background(), "", "k"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Get empty owner error = %v", err)
	}
	db = &fakeDB{queryRows: []*fakeRows{{rows: [][]any{
		rowFor(intent, StatusFailed, `{"status":"error","content":[]}`, `{"class":"internal"}`, fixedNow.Add(time.Minute)),
	}}}}
	journal = newFakeJournal(t, db)
	entry, found, err := journal.Get(context.Background(), intent.OwnerUserID, intent.IdemKey)
	if err != nil || !found {
		t.Fatalf("Get found=%v err=%v", found, err)
	}
	if entry.Status != StatusFailed || entry.ToolVersion != 1 || entry.ResultJSON == "" || entry.ErrorJSON == "" ||
		!entry.CreatedAt.Equal(fixedNow) || !entry.UpdatedAt.Equal(fixedNow.Add(time.Minute)) {
		t.Fatalf("Get entry = %+v", entry)
	}
	// A missing row with a query error is returned as an error, never as found.
	db = &fakeDB{queryErr: errors.New("db down")}
	journal = newFakeJournal(t, db)
	if _, found, err := journal.Get(context.Background(), intent.OwnerUserID, intent.IdemKey); err == nil || found {
		t.Fatalf("Get query error found=%v err=%v", found, err)
	}
}
