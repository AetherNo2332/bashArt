package database

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestImmediateTransactionDSNPolicy(t *testing.T) {
	cases := []struct {
		name string
		dsn  string
		want string
	}{
		{name: "plain path", dsn: "/tmp/app.db", want: "/tmp/app.db?_txlock=immediate"},
		{name: "memory shorthand", dsn: ":memory:", want: ":memory:?_txlock=immediate"},
		{name: "file with query", dsn: "file:demo?mode=memory&cache=shared", want: "file:demo?mode=memory&cache=shared&_txlock=immediate"},
		{name: "explicit deferred wins", dsn: "file:demo?_txlock=deferred", want: "file:demo?_txlock=deferred"},
		{name: "explicit immediate wins", dsn: "file:demo?_busy_timeout=5000&_txlock=immediate", want: "file:demo?_busy_timeout=5000&_txlock=immediate"},
		{name: "read only wins", dsn: "file:demo?mode=ro", want: "file:demo?mode=ro"},
		{name: "read only with other options", dsn: "file:demo?cache=shared&mode=ro", want: "file:demo?cache=shared&mode=ro"},
		{name: "uppercase read only", dsn: "file:demo?mode=RO", want: "file:demo?mode=RO"},
		{name: "query key case insensitive", dsn: "file:demo?_TxLock=exclusive", want: "file:demo?_TxLock=exclusive"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := immediateTransactionDSN(tc.dsn); got != tc.want {
				t.Fatalf("immediateTransactionDSN(%q) = %q, want %q", tc.dsn, got, tc.want)
			}
		})
	}
}

func TestSQLiteOpenWritableTransactionIsImmediate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "writable.db")
	db, err := Open(Config{Driver: "sqlite", DSN: path + "?_busy_timeout=5000&_journal_mode=WAL"})
	if err != nil {
		t.Fatal(err)
	}
	defer closeDatabase(t, db)
	if err := db.Exec("CREATE TABLE probe (id INTEGER PRIMARY KEY, value TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("INSERT INTO probe (id, value) VALUES (1, 'first')").Error; err != nil {
			return err
		}
		var value string
		return tx.Raw("SELECT value FROM probe WHERE id = 1").Scan(&value).Error
	}); err != nil {
		t.Fatalf("writable transaction failed: %v", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	tx, err := sqlDB.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("read-only BeginTx on writable database failed: %v", err)
	}
	var count int
	if err := tx.QueryRow("SELECT COUNT(*) FROM probe").Scan(&count); err != nil {
		t.Fatalf("read-only query failed: %v", err)
	}
	if count != 1 {
		t.Fatalf("read-only query returned %d rows, want 1", count)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("read-only rollback failed: %v", err)
	}
}

func TestSQLiteOpenReadOnlyModeAllowsReadTransactions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "readonly.db")
	writer, err := Open(Config{Driver: "sqlite", DSN: path})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Exec("CREATE TABLE probe (id INTEGER PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	closeDatabase(t, writer)

	reader, err := Open(Config{Driver: "sqlite", DSN: "file:" + path + "?mode=ro"})
	if err != nil {
		t.Fatalf("opening read-only sqlite failed: %v", err)
	}
	defer closeDatabase(t, reader)
	if err := reader.Transaction(func(tx *gorm.DB) error {
		var count int
		return tx.Raw("SELECT COUNT(*) FROM probe").Scan(&count).Error
	}); err != nil {
		t.Fatalf("read-only transaction failed: %v", err)
	}
	if err := reader.Exec("INSERT INTO probe (id) VALUES (1)").Error; err == nil {
		t.Fatal("read-only database accepted a write")
	} else if !strings.Contains(strings.ToLower(err.Error()), "readonly") {
		t.Fatalf("unexpected read-only write error: %v", err)
	}
}

func TestSQLiteConcurrentSelectThenUpdateSerializes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "concurrent.db")
	setup, err := Open(Config{Driver: "sqlite", DSN: path + "?_busy_timeout=5000&_journal_mode=WAL"})
	if err != nil {
		t.Fatal(err)
	}
	if err := setup.Exec("CREATE TABLE counter (id INTEGER PRIMARY KEY, value INTEGER NOT NULL)").Error; err != nil {
		t.Fatal(err)
	}
	if err := setup.Exec("INSERT INTO counter (id, value) VALUES (1, 0)").Error; err != nil {
		t.Fatal(err)
	}
	closeDatabase(t, setup)

	first, err := Open(Config{Driver: "sqlite", DSN: path + "?_busy_timeout=5000&_journal_mode=WAL"})
	if err != nil {
		t.Fatal(err)
	}
	defer closeDatabase(t, first)
	second, err := Open(Config{Driver: "sqlite", DSN: path + "?_busy_timeout=5000&_journal_mode=WAL"})
	if err != nil {
		t.Fatal(err)
	}
	defer closeDatabase(t, second)

	run := func(db *gorm.DB, delay time.Duration) error {
		return db.Transaction(func(tx *gorm.DB) error {
			var value int
			if err := tx.Raw("SELECT value FROM counter WHERE id = 1").Scan(&value).Error; err != nil {
				return err
			}
			time.Sleep(delay)
			return tx.Exec("UPDATE counter SET value = ? WHERE id = 1", value+1).Error
		})
	}

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		locked  int
		failure error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		if err := run(first, 150*time.Millisecond); err != nil {
			mu.Lock()
			failure = err
			if strings.Contains(strings.ToLower(err.Error()), "database is locked") {
				locked++
			}
			mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		if err := run(second, 0); err != nil {
			mu.Lock()
			failure = err
			if strings.Contains(strings.ToLower(err.Error()), "database is locked") {
				locked++
			}
			mu.Unlock()
		}
	}()
	wg.Wait()
	if failure != nil {
		t.Fatalf("concurrent select-then-update failed: %v", failure)
	}
	if locked != 0 {
		t.Fatalf("database is locked occurred %d times", locked)
	}
	var value int
	if err := first.Raw("SELECT value FROM counter WHERE id = 1").Scan(&value).Error; err != nil {
		t.Fatal(err)
	}
	if value != 2 {
		t.Fatalf("counter = %d, want 2", value)
	}
}

func closeDatabase(t *testing.T, db *gorm.DB) {
	t.Helper()
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
}
