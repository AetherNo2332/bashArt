package sqldb

import (
	"context"
	"fmt"

	"bashart/backend/foundation/sqltext"
)

// The dialect difference of DatabaseBytes is exactly these statements; the
// read itself still goes through Query, so placeholder rebinding and the
// `?` -> `$n` rule stay in one place. Neither statement carries a placeholder,
// so Rebind leaves both untouched.
const (
	postgresDatabaseBytes = `SELECT pg_database_size(current_database())`
	sqlitePageCount       = `PRAGMA page_count`
	sqlitePageSize        = `PRAGMA page_size`
)

// DatabaseBytes reports the whole database's on-disk footprint in bytes:
// PostgreSQL reads pg_database_size(current_database()) (tables, indexes and
// TOAST; WAL excluded), SQLite multiplies PRAGMA page_count by page_size (main
// database only; -wal pages not yet checkpointed are excluded).
//
// The fork lives here because sqldb is the single foundation package allowed to
// hold a dialect; a store must not branch on dialect itself. An unknown dialect
// and a failed read both return an error instead of 0, because on the wire 0
// reads as "empty database" — a zero would be taken for a real measurement.
func (db *DB) DatabaseBytes(ctx context.Context) (int64, error) {
	switch db.dialect {
	case sqltext.Postgres:
		size, err := db.scalarInt64(ctx, postgresDatabaseBytes)
		if err != nil {
			return 0, fmt.Errorf("sqldb: postgres database size: %w", err)
		}
		return size, nil
	case sqltext.SQLite:
		pages, err := db.scalarInt64(ctx, sqlitePageCount)
		if err != nil {
			return 0, fmt.Errorf("sqldb: sqlite page count: %w", err)
		}
		pageSize, err := db.scalarInt64(ctx, sqlitePageSize)
		if err != nil {
			return 0, fmt.Errorf("sqldb: sqlite page size: %w", err)
		}
		if pages < 0 || pageSize <= 0 {
			return 0, fmt.Errorf("sqldb: sqlite page geometry invalid: pages=%d page_size=%d", pages, pageSize)
		}
		size := pages * pageSize
		if size/pageSize != pages {
			return 0, fmt.Errorf("sqldb: sqlite database size overflows int64: pages=%d page_size=%d", pages, pageSize)
		}
		return size, nil
	default:
		return 0, fmt.Errorf("%w: %q", ErrUnknownDialect, string(db.dialect))
	}
}

// scalarInt64 runs a single-row single-column statement through the shared
// Query face. A missing row is an error, never 0: callers treat 0 as a real
// measurement, so "no answer" must not look like an empty database.
func (db *DB) scalarInt64(ctx context.Context, statement string) (int64, error) {
	rows, err := db.Query(ctx, statement)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, err
		}
		return 0, fmt.Errorf("%s returned no row", statement)
	}
	var value int64
	if err := rows.Scan(&value); err != nil {
		return 0, err
	}
	return value, nil
}
