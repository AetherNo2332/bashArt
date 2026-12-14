// Package migrations embeds the schema DDL of Slice 1 and applies it
// idempotently.
//
// The same files are the single source of truth for production and for tests:
// every store test opens a real SQLite database and calls Apply, so a syntax or
// index mistake in 00001..00005 fails `go test` instead of production.
package migrations

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed *.sql
var embedded embed.FS

// Migration is one numbered SQL file.
type Migration struct {
	Version string // "00001"
	Name    string // "audit"
	File    string // "00001_audit.sql"
	SQL     string
}

// All returns the migrations in ascending version order.
func All() ([]Migration, error) {
	entries, err := embedded.ReadDir(".")
	if err != nil {
		return nil, fmt.Errorf("migrations: read embedded dir: %w", err)
	}
	var out []Migration
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		version, name, ok := split(entry.Name())
		if !ok {
			return nil, fmt.Errorf("migrations: %q must be named NNNNN_<capability>.sql", entry.Name())
		}
		body, err := embedded.ReadFile(entry.Name())
		if err != nil {
			return nil, fmt.Errorf("migrations: read %s: %w", entry.Name(), err)
		}
		out = append(out, Migration{Version: version, Name: name, File: entry.Name(), SQL: string(body)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	if len(out) == 0 {
		return nil, fmt.Errorf("migrations: no .sql files embedded")
	}
	for i := 1; i < len(out); i++ {
		if out[i-1].Version == out[i].Version {
			return nil, fmt.Errorf("migrations: duplicate version %s", out[i].Version)
		}
	}
	return out, nil
}

func split(name string) (version, capability string, ok bool) {
	base := strings.TrimSuffix(name, ".sql")
	idx := strings.IndexByte(base, '_')
	if idx <= 0 || idx == len(base)-1 {
		return "", "", false
	}
	version, capability = base[:idx], base[idx+1:]
	if len(version) != 5 {
		return "", "", false
	}
	if _, err := strconv.Atoi(version); err != nil {
		return "", "", false
	}
	return version, capability, true
}

// Apply executes every pending migration inside the ledger table
// schema_migrations. Re-running is a no-op for already-applied versions, and the
// DDL itself is also written with IF NOT EXISTS so a partial failure is safe to
// retry.
func Apply(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return fmt.Errorf("migrations: nil database")
	}
	dialect := dialectOf(db)
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
  version    TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  applied_at TEXT NOT NULL
)`); err != nil {
		return fmt.Errorf("migrations: create ledger: %w", err)
	}
	applied, err := appliedVersions(ctx, db)
	if err != nil {
		return err
	}
	all, err := All()
	if err != nil {
		return err
	}
	for _, migration := range all {
		if applied[migration.Version] {
			continue
		}
		if err := applyOne(ctx, db, migration, dialect); err != nil {
			return err
		}
	}
	return nil
}

func appliedVersions(ctx context.Context, db *sql.DB) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, Rebind(`SELECT version FROM schema_migrations`, dialectOf(db)))
	if err != nil {
		return nil, fmt.Errorf("migrations: read ledger: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return nil, fmt.Errorf("migrations: scan ledger: %w", err)
		}
		out[version] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("migrations: ledger rows: %w", err)
	}
	return out, nil
}

func applyOne(ctx context.Context, db *sql.DB, migration Migration, dialect string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("migrations: begin %s: %w", migration.File, err)
	}
	for _, statement := range SplitStatements(migration.SQL) {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migrations: %s: %w", migration.File, err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		Rebind(`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`, dialect),
		migration.Version, migration.Name, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("migrations: ledger insert %s: %w", migration.File, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("migrations: commit %s: %w", migration.File, err)
	}
	return nil
}

// dialectOf classifies the linked database driver without importing a driver
// package. pgx registers its stdlib adapter as *stdlib.Driver; modernc sqlite
// registers *sqlite.Driver. Anything unknown keeps the portable '?' form used
// by SQLite, so a new driver never silently receives postgres placeholders.
func dialectOf(db *sql.DB) string {
	if db == nil {
		return "sqlite"
	}
	typ := reflect.TypeOf(db.Driver())
	if typ != nil && typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	name := ""
	if typ != nil {
		// reflect.Type.String() only carries the package name (for pgx's stdlib
		// adapter that is just "stdlib"). PkgPath() carries the full module path,
		// which is what distinguishes github.com/jackc/pgx/v5/stdlib from modernc
		// sqlite or another unknown driver.
		name = typ.PkgPath() + " " + typ.String()
	}
	name = strings.ToLower(name)
	if strings.Contains(name, "pgx") || strings.Contains(name, "postgres") || strings.Contains(name, "lib/pq") {
		return "postgres"
	}
	return "sqlite"
}

// Rebind adapts qmark placeholders to the numbered placeholders PostgreSQL
// expects. The replacement walks the statement instead of calling Replace, so
// question marks inside string literals and quoted identifiers stay literal.
// A statement that already carries $n placeholders is returned unchanged.
func Rebind(statement, dialect string) string {
	if !strings.EqualFold(strings.TrimSpace(dialect), "postgres") {
		return statement
	}
	if strings.Contains(statement, "$1") {
		return statement
	}
	var out strings.Builder
	out.Grow(len(statement) + 16)
	var (
		index    int
		inSingle bool
		inDouble bool
	)
	for i := 0; i < len(statement); i++ {
		ch := statement[i]
		switch {
		case inSingle:
			out.WriteByte(ch)
			if ch == '\'' {
				if i+1 < len(statement) && statement[i+1] == '\'' {
					out.WriteByte(statement[i+1])
					i++
					continue
				}
				inSingle = false
			}
		case inDouble:
			out.WriteByte(ch)
			if ch == '"' {
				if i+1 < len(statement) && statement[i+1] == '"' {
					out.WriteByte(statement[i+1])
					i++
					continue
				}
				inDouble = false
			}
		case ch == '\'':
			inSingle = true
			out.WriteByte(ch)
		case ch == '"':
			inDouble = true
			out.WriteByte(ch)
		case ch == '?':
			index++
			out.WriteByte('$')
			out.WriteString(strconv.Itoa(index))
		default:
			out.WriteByte(ch)
		}
	}
	return out.String()
}

// SplitStatements splits a SQL script on semicolons that are outside string
// literals and line comments. It is deliberately conservative: the embedded
// scripts are plain DDL, and refusing to guess keeps a stray quote loud.
func SplitStatements(script string) []string {
	var (
		out      []string
		current  strings.Builder
		inSingle bool
		inLine   bool
	)
	flush := func() {
		statement := strings.TrimSpace(current.String())
		current.Reset()
		if statement != "" {
			out = append(out, statement)
		}
	}
	for i := 0; i < len(script); i++ {
		ch := script[i]
		switch {
		case inLine:
			if ch == '\n' {
				inLine = false
				current.WriteByte(ch)
			}
			continue
		case inSingle:
			current.WriteByte(ch)
			if ch == '\'' {
				if i+1 < len(script) && script[i+1] == '\'' {
					current.WriteByte(script[i+1])
					i++
					continue
				}
				inSingle = false
			}
			continue
		}
		switch ch {
		case '-':
			if i+1 < len(script) && script[i+1] == '-' {
				inLine = true
				i++
				continue
			}
			current.WriteByte(ch)
		case '\'':
			inSingle = true
			current.WriteByte(ch)
		case ';':
			flush()
		default:
			current.WriteByte(ch)
		}
	}
	flush()
	return out
}
