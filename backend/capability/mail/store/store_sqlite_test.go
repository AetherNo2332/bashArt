package store

// Real-database test: the case below runs the production migrations and the
// production SQL against an in-memory SQLite database. There is no fake port in
// this file on purpose — store_test.go proves the statement shapes, while this
// case proves the statements are valid and produce the documented rows.

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"bashart/backend/capability/mail/api"
	"bashart/backend/foundation/credential"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

var sqliteNow = time.Date(2026, 12, 14, 9, 30, 0, 0, time.UTC)

func openMailStore(t *testing.T) (*S, *sql.DB) {
	return openMailStoreWithKey(t, nil)
}

func openMailStoreWithKey(t *testing.T, key []byte) (*S, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	s, err := New(Deps{DB: handle, Key: key})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return s, db
}

func rawConfigPassword(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), `SELECT password FROM mail_config WHERE id = ?`, configRowID)
	if err != nil {
		t.Fatalf("query mail_config.password: %v", err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("mail_config row missing")
	}
	var password string
	if err := rows.Scan(&password); err != nil {
		t.Fatalf("scan mail_config.password: %v", err)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows mail_config.password: %v", err)
	}
	return password
}

func countRows(t *testing.T, db *sql.DB, statement string, args ...any) int {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), statement, args...)
	if err != nil {
		t.Fatalf("query %q: %v", statement, err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatalf("query %q returned no row", statement)
	}
	var count int
	if err := rows.Scan(&count); err != nil {
		t.Fatalf("scan %q: %v", statement, err)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows %q: %v", statement, err)
	}
	return count
}

func TestSQLite_MigrationsCreateEmailLogs(t *testing.T) {
	_, db := openMailStore(t)
	if got := countRows(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'email_logs'"); got != 1 {
		t.Fatalf("email_logs table missing after migrations.Apply (count=%d)", got)
	}
	if got := countRows(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_email_logs_created_at'"); got != 1 {
		t.Fatalf("idx_email_logs_created_at missing after migrations.Apply (count=%d)", got)
	}
}

func TestSQLite_EmailLogsAreWrittenAndPurgedByTheRetentionCutoff(t *testing.T) {
	s, db := openMailStore(t)
	ctx := context.Background()
	entries := []api.EmailLog{
		{ID: "log-old", UserID: "u1", ToAddress: "alice@example.com", Template: api.PurposeLogin,
			Subject: "your code", Status: api.StatusSent, CreatedAt: sqliteNow.Add(-100 * 24 * time.Hour)},
		{ID: "log-edge", UserID: "u1", ToAddress: "alice@example.com", Template: api.PurposeLogin,
			Subject: "your code", Status: api.StatusFailed, Error: "smtp: 451", CreatedAt: sqliteNow.Add(-90 * 24 * time.Hour)},
		{ID: "log-new", ToAddress: "bob@example.com", Template: api.PurposeResetPassword,
			Subject: "reset", Status: api.StatusSent, CreatedAt: sqliteNow.Add(-24 * time.Hour)},
	}
	for _, entry := range entries {
		if err := s.LogDelivery(ctx, entry); err != nil {
			t.Fatalf("log delivery %s: %v", entry.ID, err)
		}
	}
	if count := countRows(t, db, "SELECT COUNT(*) FROM email_logs"); count != 3 {
		t.Fatalf("delivery log rows = %d, want 3", count)
	}
	if count := countRows(t, db,
		"SELECT COUNT(*) FROM email_logs WHERE id = ? AND status = ? AND error = ? AND created_at = ?",
		"log-edge", api.StatusFailed, "smtp: 451", "2026-09-15T09:30:00.000Z"); count != 1 {
		t.Fatalf("delivery log fields did not round-trip (%d rows)", count)
	}

	cutoff := sqliteNow.Add(-90 * 24 * time.Hour)
	deleted, err := s.PurgeLogs(ctx, cutoff)
	if err != nil || deleted != 1 {
		t.Fatalf("purge = %d, %v (only the row older than the cutoff is deleted)", deleted, err)
	}
	// The row exactly on the cutoff is kept: the comparison is strict.
	if count := countRows(t, db, "SELECT COUNT(*) FROM email_logs"); count != 2 {
		t.Fatalf("rows after purge = %d, want 2", count)
	}
	if again, err := s.PurgeLogs(ctx, cutoff); err != nil || again != 0 {
		t.Fatalf("second purge = %d, %v", again, err)
	}
}

func TestSQLite_ConfigIsUpsertedAndRoundTrips(t *testing.T) {
	key := bytes.Repeat([]byte{0x5a}, credential.KeySize)
	s, db := openMailStoreWithKey(t, key)
	ctx := context.Background()

	if _, ok, err := s.GetConfig(ctx); err != nil || ok {
		t.Fatalf("initial GetConfig = ok=%v, err=%v, want absent", ok, err)
	}

	row := api.ConfigRow{
		Enabled:    true,
		Host:       "smtp.example.com",
		Port:       587,
		Username:   "relay",
		Password:   "stored-secret",
		Encryption: "starttls",
		FromEmail:  "ops@example.com",
		FromName:   "Ops",
		UpdatedBy:  "admin-1",
		Revision:   1,
		CreatedAt:  sqliteNow,
		UpdatedAt:  sqliteNow,
	}
	if err := s.SaveConfig(ctx, row); err != nil {
		t.Fatalf("save config: %v", err)
	}
	stored := rawConfigPassword(t, db)
	if stored == "stored-secret" || !credential.IsSealed(stored) {
		t.Fatalf("mail_config.password stored %q, want a sealed token", stored)
	}
	if plain, err := credential.Open(key, passwordAssociation, stored); err != nil || plain != "stored-secret" {
		t.Fatalf("stored password opens to (%q, %v), want the plaintext", plain, err)
	}
	loaded, ok, err := s.GetConfig(ctx)
	if err != nil || !ok {
		t.Fatalf("get config = ok=%v, err=%v", ok, err)
	}
	if loaded.Password != "stored-secret" {
		t.Fatalf("password did not round-trip in the store row: %q", loaded.Password)
	}
	if loaded.Host != row.Host || loaded.Port != row.Port || loaded.Encryption != row.Encryption {
		t.Fatalf("config fields = %+v", loaded)
	}
	if loaded.Revision != 1 {
		t.Fatalf("first save revision = %d, want 1", loaded.Revision)
	}

	row.Username = "relay-2"
	row.Revision = 2
	row.UpdatedAt = sqliteNow.Add(time.Hour)
	if err := s.SaveConfig(ctx, row); err != nil {
		t.Fatalf("upsert config: %v", err)
	}
	resaved := rawConfigPassword(t, db)
	if resaved == stored {
		t.Fatal("the second save reused the previous ciphertext; each write must draw a fresh nonce")
	}
	if resaved == "stored-secret" || !credential.IsSealed(resaved) {
		t.Fatalf("mail_config.password after update = %q, want a sealed token", resaved)
	}
	loaded, ok, err = s.GetConfig(ctx)
	if err != nil || !ok {
		t.Fatalf("get config after upsert = ok=%v, err=%v", ok, err)
	}
	if loaded.Username != "relay-2" || !loaded.UpdatedAt.Equal(row.UpdatedAt) {
		t.Fatalf("upsert did not update the row: %+v", loaded)
	}
	if loaded.Revision != 2 {
		t.Fatalf("second save revision = %d, want 2", loaded.Revision)
	}
}

// A row written before encryption existed holds a plaintext password. The
// first read through a keyed store must hand the plaintext to the trusted
// caller while sealing the stored column in place, and later reads must not
// rewrite it again. Without a key the same row fails closed.
func TestSQLite_LegacyPlaintextPasswordIsReEncryptedOnRead(t *testing.T) {
	key := bytes.Repeat([]byte{0x6b}, credential.KeySize)
	s, db := openMailStoreWithKey(t, key)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `INSERT INTO mail_config
		(id, enabled, host, port, username, password, encryption, from_email, from_name, updated_by, revision, created_at, updated_at)
		VALUES (?, 1, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)`,
		configRowID, "smtp.example.com", 587, "relay", "legacy-plaintext", "starttls",
		"ops@example.com", "Ops", "admin", "2026-12-14T09:30:00.000Z", "2026-12-14T09:30:00.000Z"); err != nil {
		t.Fatalf("seed legacy row: %v", err)
	}
	if got := rawConfigPassword(t, db); got != "legacy-plaintext" {
		t.Fatalf("seeded password = %q, want plaintext", got)
	}

	loaded, ok, err := s.GetConfig(ctx)
	if err != nil || !ok {
		t.Fatalf("legacy get config = ok=%v err=%v", ok, err)
	}
	if loaded.Password != "legacy-plaintext" {
		t.Fatalf("loaded password = %q, want the legacy plaintext for this read", loaded.Password)
	}
	sealed := rawConfigPassword(t, db)
	if sealed == "legacy-plaintext" || !credential.IsSealed(sealed) {
		t.Fatalf("password column after first read = %q, want a sealed token", sealed)
	}
	if plain, err := credential.Open(key, passwordAssociation, sealed); err != nil || plain != "legacy-plaintext" {
		t.Fatalf("sealed legacy password opens to (%q, %v)", plain, err)
	}
	if loaded.Revision != 1 {
		t.Fatalf("legacy revision = %d, want 1", loaded.Revision)
	}

	again, ok, err := s.GetConfig(ctx)
	if err != nil || !ok || again.Password != "legacy-plaintext" {
		t.Fatalf("second legacy get config = (%q, %v, %v)", again.Password, ok, err)
	}
	if got := rawConfigPassword(t, db); got != sealed {
		t.Fatalf("second read rewrote the ciphertext: %q -> %q", sealed, got)
	}
	if again.Revision != loaded.Revision || !again.CreatedAt.Equal(loaded.CreatedAt) || !again.UpdatedAt.Equal(loaded.UpdatedAt) {
		t.Fatalf("re-encryption disturbed the metadata: before=%+v after=%+v", loaded, again)
	}

	// Without the key the same legacy row must not be decrypted or returned.
	// Seed another plaintext row (a legacy database read before any keyed
	// store re-encrypted it) and confirm the keyless handle refuses it.
	if _, err := db.ExecContext(ctx, `UPDATE mail_config SET password = 'legacy-plaintext' WHERE id = ?`, configRowID); err != nil {
		t.Fatalf("restore legacy plaintext row: %v", err)
	}
	keylessHandle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("open keyless handle: %v", err)
	}
	keyless, err := New(Deps{DB: keylessHandle})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := keyless.GetConfig(ctx); !errors.Is(err, ErrCredentialKey) || ok {
		t.Fatalf("keyless legacy get config = ok=%v err=%v, want ErrCredentialKey", ok, err)
	}
}

// Without a credential key the store refuses to persist a password instead of
// silently writing plaintext.
func TestSQLite_SaveConfigWithoutKeyFailsClosed(t *testing.T) {
	s, db := openMailStore(t)
	row := api.ConfigRow{
		Enabled: true, Host: "smtp.example.com", Port: 587, Username: "relay",
		Password: "must-not-persist", Encryption: "starttls", FromEmail: "ops@example.com",
		Revision: 1, CreatedAt: sqliteNow, UpdatedAt: sqliteNow,
	}
	if err := s.SaveConfig(context.Background(), row); !errors.Is(err, ErrCredentialKey) {
		t.Fatalf("save without key error = %v, want ErrCredentialKey", err)
	}
	if count := countRows(t, db, "SELECT COUNT(*) FROM mail_config"); count != 0 {
		t.Fatalf("mail_config rows = %d, want 0 after a refused write", count)
	}
}

func TestSQLite_LogsListFiltersPaginatesAndStatsCounts(t *testing.T) {
	s, _ := openMailStore(t)
	ctx := context.Background()
	entries := []api.EmailLog{
		{ID: "log-1", ToAddress: "alice@example.com", Template: api.PurposeLogin, Purpose: api.PurposeLogin,
			Subject: "code one", Status: api.StatusSent, CreatedAt: sqliteNow.Add(-1 * time.Hour)},
		{ID: "log-2", ToAddress: "bob@example.com", Template: api.PurposeResetPassword, Purpose: api.PurposeResetPassword,
			Subject: "reset two", Status: api.StatusFailed, Error: "smtp: 451", Reason: "smtp: 451",
			CreatedAt: sqliteNow.Add(-2 * time.Hour)},
		{ID: "log-3", ToAddress: "carol@example.com", Template: api.PurposeLogin, Purpose: api.PurposeLogin,
			Subject: "code three", Status: api.StatusSent, CreatedAt: sqliteNow.Add(-3 * time.Hour)},
	}
	for _, entry := range entries {
		if err := s.LogDelivery(ctx, entry); err != nil {
			t.Fatalf("log delivery %s: %v", entry.ID, err)
		}
	}

	page, total, err := s.ListLogs(ctx, api.EmailLogQuery{Page: 1, PageSize: 2})
	if err != nil {
		t.Fatalf("list logs: %v", err)
	}
	if total != 3 || len(page) != 2 {
		t.Fatalf("page = %d rows, total=%d, want 2 rows, 3 total", len(page), total)
	}
	if page[0].ID != "log-1" {
		t.Fatalf("first row = %s, want newest first", page[0].ID)
	}

	filtered, total, err := s.ListLogs(ctx, api.EmailLogQuery{Purpose: api.PurposeLogin, Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("filter logs: %v", err)
	}
	if total != 2 || len(filtered) != 2 {
		t.Fatalf("purpose filter = %d rows, total=%d", len(filtered), total)
	}

	stats, err := s.LogStats(ctx, sqliteNow.Add(-48*time.Hour))
	if err != nil {
		t.Fatalf("log stats: %v", err)
	}
	if stats[api.StatusSent] != 2 || stats[api.StatusFailed] != 1 {
		t.Fatalf("stats = %v", stats)
	}

	// The trailing `%` in the keyword is escaped and matches literally; an
	// unescaped wildcard would match every "code" subject.
	if err := s.LogDelivery(ctx, api.EmailLog{ID: "log-4", ToAddress: "dave@example.com",
		Subject: "code% special", Status: api.StatusSent, CreatedAt: sqliteNow.Add(-4 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	escaped, total, err := s.ListLogs(ctx, api.EmailLogQuery{Keyword: "code%", Page: 1, PageSize: 10})
	if err != nil || total != 1 || escaped[0].ID != "log-4" {
		t.Fatalf("escaped wildcard keyword = %+v total=%d err=%v", escaped, total, err)
	}
}
