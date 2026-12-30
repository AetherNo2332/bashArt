package store

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/mail/api"
	"bashart/backend/foundation/credential"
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
		case *int:
			*d = row[i].(int)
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

func TestNew_ValidatesPort(t *testing.T) {
	if _, err := New(Deps{}); !errors.Is(err, ErrMissingDB) {
		t.Fatalf("nil DB accepted: %v", err)
	}
	if _, err := New(Deps{DB: &fakeDB{}}); err != nil {
		t.Fatalf("valid DB rejected: %v", err)
	}
	if _, err := New(Deps{DB: &fakeDB{}, Key: []byte("short")}); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("short key error = %v, want ErrInvalidKey", err)
	}
}

func testKey(fill byte) []byte {
	return bytes.Repeat([]byte{fill}, credential.KeySize)
}

func configRowData(enabled int64, host string, port int, username, password, encryption, fromEmail, fromName, updatedBy string, revision int64) []any {
	return []any{
		enabled, host, port, username, password, encryption,
		fromEmail, fromName, updatedBy, revision,
		"2026-12-14T12:00:00.000Z", "2026-12-14T12:00:00.000Z",
	}
}

func TestSaveConfig_SealsThePasswordBeforeItReachesTheDatabase(t *testing.T) {
	db := &fakeDB{}
	key := testKey(0x42)
	s, err := New(Deps{DB: db, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	row := api.ConfigRow{
		Enabled: true, Host: "smtp.example.com", Port: 587, Username: "relay",
		Password: "smtp-secret", Encryption: "starttls", FromEmail: "ops@example.com",
		Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.SaveConfig(context.Background(), row); err != nil {
		t.Fatalf("save config: %v", err)
	}
	if len(db.execArgs) != 1 || len(db.execArgs[0]) != 13 {
		t.Fatalf("exec args = %#v", db.execArgs)
	}
	stored, ok := db.execArgs[0][5].(string)
	if !ok {
		t.Fatalf("password arg type = %T, want string", db.execArgs[0][5])
	}
	if stored == "smtp-secret" || strings.Contains(stored, "smtp-secret") {
		t.Fatalf("password reached the database in plaintext: %q", stored)
	}
	if !credential.IsSealed(stored) {
		t.Fatalf("stored password %q lacks the sealed token prefix", stored)
	}
	plain, err := credential.Open(key, passwordAssociation, stored)
	if err != nil || plain != "smtp-secret" {
		t.Fatalf("stored token opens to (%q, %v), want the plaintext", plain, err)
	}
}

func TestSaveConfig_WithoutKeyFailsClosedInsteadOfWritingPlaintext(t *testing.T) {
	db := &fakeDB{}
	s, err := New(Deps{DB: db})
	if err != nil {
		t.Fatal(err)
	}
	row := api.ConfigRow{Enabled: true, Host: "smtp.example.com", Port: 587,
		Username: "relay", Password: "smtp-secret", FromEmail: "ops@example.com",
		CreatedAt: now, UpdatedAt: now}
	if err := s.SaveConfig(context.Background(), row); !errors.Is(err, ErrCredentialKey) {
		t.Fatalf("save without key error = %v, want ErrCredentialKey", err)
	}
	if len(db.execs) != 0 {
		t.Fatalf("store wrote %d statements without a credential key", len(db.execs))
	}
}

func TestGetConfig_DecryptsTheStoredPasswordForTheTrustedCaller(t *testing.T) {
	key := testKey(0x43)
	sealed, err := credential.Seal(key, passwordAssociation, "smtp-secret")
	if err != nil {
		t.Fatal(err)
	}
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{
				configRowData(1, "smtp.example.com", 587, "relay", sealed, "starttls", "ops@example.com", "Ops", "admin", 2),
			}}, nil
		},
	}}
	s, err := New(Deps{DB: db, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	row, ok, err := s.GetConfig(context.Background())
	if err != nil || !ok {
		t.Fatalf("get config = ok=%v err=%v", ok, err)
	}
	if row.Password != "smtp-secret" {
		t.Fatalf("password = %q, want the decrypted plaintext", row.Password)
	}
	if row.Host != "smtp.example.com" || row.Port != 587 || row.Revision != 2 || !row.Enabled {
		t.Fatalf("row = %+v", row)
	}
	if len(db.execs) != 0 {
		t.Fatalf("sealed row was rewritten: %v", db.execs)
	}
}

func TestGetConfig_LegacyPlaintextIsReEncryptedOnFirstRead(t *testing.T) {
	key := testKey(0x44)
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{
				configRowData(1, "smtp.example.com", 587, "relay", "legacy-secret", "none", "ops@example.com", "", "admin", 1),
			}}, nil
		},
	}}
	s, err := New(Deps{DB: db, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	row, ok, err := s.GetConfig(context.Background())
	if err != nil || !ok {
		t.Fatalf("get config = ok=%v err=%v", ok, err)
	}
	if row.Password != "legacy-secret" {
		t.Fatalf("password = %q, want the legacy value for this read", row.Password)
	}
	if len(db.execs) != 1 || !strings.Contains(db.execs[0], "UPDATE mail_config SET password = ? WHERE id = ? AND password = ?") {
		t.Fatalf("re-encryption statements = %v", db.execs)
	}
	args := db.execArgs[0]
	sealed, _ := args[0].(string)
	if sealed == "legacy-secret" || !credential.IsSealed(sealed) {
		t.Fatalf("re-encrypted value = %q, want a sealed token", sealed)
	}
	if args[1] != configRowID || args[2] != "legacy-secret" {
		t.Fatalf("re-encryption args = %#v", args)
	}
	if plain, err := credential.Open(key, passwordAssociation, sealed); err != nil || plain != "legacy-secret" {
		t.Fatalf("re-encrypted token opens to (%q, %v)", plain, err)
	}

	// The row is sealed now: a second read decrypts without rewriting again.
	db.script = append(db.script, func() (Rows, error) {
		return &fakeRows{data: [][]any{
			configRowData(1, "smtp.example.com", 587, "relay", sealed, "none", "ops@example.com", "", "admin", 1),
		}}, nil
	})
	row, ok, err = s.GetConfig(context.Background())
	if err != nil || !ok || row.Password != "legacy-secret" {
		t.Fatalf("second get config = (%+v, %v, %v)", row.Password, ok, err)
	}
	if len(db.execs) != 1 {
		t.Fatalf("second read rewrote the row: %v", db.execs)
	}
}

func TestGetConfig_RejectsTamperedCiphertextAndMissingKey(t *testing.T) {
	key := testKey(0x45)
	db := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{
				configRowData(1, "smtp.example.com", 587, "relay", credential.Prefix+"AAAA", "starttls", "ops@example.com", "", "admin", 1),
			}}, nil
		},
	}}
	s, err := New(Deps{DB: db, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.GetConfig(context.Background()); err == nil || ok {
		t.Fatalf("tampered ciphertext accepted: ok=%v err=%v", ok, err)
	}

	keylessDB := &fakeDB{script: []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{
				configRowData(1, "smtp.example.com", 587, "relay", "legacy-secret", "none", "ops@example.com", "", "admin", 1),
			}}, nil
		},
	}}
	keyless, err := New(Deps{DB: keylessDB})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := keyless.GetConfig(context.Background()); !errors.Is(err, ErrCredentialKey) || ok {
		t.Fatalf("keyless get config = ok=%v err=%v, want ErrCredentialKey", ok, err)
	}
	if len(keylessDB.execs) != 0 {
		t.Fatalf("keyless read wrote %d statements", len(keylessDB.execs))
	}
}

func TestLogDelivery_WritesAllColumns(t *testing.T) {
	db := &fakeDB{}
	s, err := New(Deps{DB: db})
	if err != nil {
		t.Fatal(err)
	}
	entry := api.EmailLog{
		ID: "log-1", UserID: "u1", ToAddress: "alice@example.com",
		Template: api.PurposeVerifyEmail, Subject: "your code", Status: api.StatusFailed,
		Error: "smtp: 451", CreatedAt: now,
	}
	if err := s.LogDelivery(context.Background(), entry); err != nil {
		t.Fatalf("log delivery: %v", err)
	}
	if len(db.execs) != 1 {
		t.Fatalf("execs = %d, want 1", len(db.execs))
	}
	if !strings.Contains(db.execs[0], "INSERT INTO email_logs") ||
		!strings.Contains(db.execs[0], "VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)") {
		t.Fatalf("statement = %s", db.execs[0])
	}
	args := db.execArgs[0]
	if len(args) != 13 {
		t.Fatalf("args = %d, want 13", len(args))
	}
	if args[0] != "log-1" || args[2] != "alice@example.com" || args[5] != api.StatusFailed ||
		args[6] != "smtp: 451" || args[12] != "2026-12-14T12:00:00.000Z" {
		t.Fatalf("args = %#v", args)
	}
}

func TestPurgeLogs_UsesTheFixedWidthCutoffAndReturnsTheCount(t *testing.T) {
	db := &fakeDB{affected: 7}
	s, err := New(Deps{DB: db})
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
	if !strings.Contains(db.execs[0], "DELETE FROM email_logs WHERE created_at < ?") {
		t.Fatalf("purge statement = %s", db.execs[0])
	}
}

func TestPurgeLogs_NormalisesCutoffToUTC(t *testing.T) {
	db := &fakeDB{}
	s, err := New(Deps{DB: db})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PurgeLogs(context.Background(), now.In(time.FixedZone("UTC+8", 8*3600))); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if db.execArgs[0][0] != "2026-12-14T12:00:00.000Z" {
		t.Fatalf("cutoff arg = %v (must be normalised to UTC)", db.execArgs[0][0])
	}
}

func TestPurgeLogs_PropagatesStoreFailure(t *testing.T) {
	db := &fakeDB{execErr: errors.New("db down")}
	s, err := New(Deps{DB: db})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PurgeLogs(context.Background(), now); err == nil {
		t.Fatal("purge ignored the store failure")
	}
}
