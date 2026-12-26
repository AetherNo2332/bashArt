package infra

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ErrMissingDriver is returned when the configured SQL driver is not registered
// in the binary: the deployment must link a driver (pgx/pq/mattn/modernc) with a
// blank import, which keeps every business package free of driver knowledge.
var ErrMissingDriver = errors.New("infra: sql driver is not registered in this binary")

// OpenDatabase builds a bounded connection pool and verifies it with a ping.
// There is no retry loop here: a process that cannot reach its database at boot
// should fail fast and let the supervisor restart it.
func OpenDatabase(cfg DatabaseConfig) (*sql.DB, error) {
	if cfg.Driver == "" {
		return nil, fmt.Errorf("%w: driver is empty", ErrMissingDriver)
	}
	driver := normaliseDriver(cfg.Driver)
	if !driverRegistered(driver) {
		return nil, fmt.Errorf("%w: %q (registered: %s)", ErrMissingDriver, cfg.Driver, strings.Join(sql.Drivers(), ","))
	}
	dsn := cfg.DSN
	if driver == "sqlite" && dsn != ":memory:" && !strings.Contains(dsn, "busy_timeout") {
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		dsn = dsn + sep + "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, fmt.Errorf("infra: open %s: %w", driver, err)
	}
	maxOpen := cfg.MaxOpenConns
	maxIdle := cfg.MaxIdleConns
	if driver == "sqlite" {
		// SQLite allows a single writer at a time; mirroring the test fixtures
		// avoids intra-process SQLITE_BUSY storms between HTTP and maintenance.
		maxOpen = 1
		if maxIdle > 1 {
			maxIdle = 1
		}
	}
	db.SetMaxOpenConns(maxOpen)
	if maxIdle > 0 {
		db.SetMaxIdleConns(maxIdle)
	}
	if cfg.ConnMaxLifetime > 0 {
		db.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	}
	timeout := cfg.PingTimeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("infra: ping %s: %w", cfg.Driver, err)
	}
	return db, nil
}

// RegisteredDrivers lists the SQL drivers linked into this binary (stable order,
// useful in startup errors and /healthz).
func RegisteredDrivers() []string {
	drivers := append([]string(nil), sql.Drivers()...)
	sort.Strings(drivers)
	return drivers
}

// CloseDatabase drains the pool.
func CloseDatabase(db *sql.DB) error {
	if db == nil {
		return nil
	}
	return db.Close()
}

// normaliseDriver maps the configuration vocabulary onto the names the linked
// drivers actually register (pgx registers "pgx", modernc registers "sqlite").
func normaliseDriver(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "postgres", "postgresql", "pgx":
		if name == "" {
			return ""
		}
		return "pgx"
	case "sqlite", "sqlite3":
		return "sqlite"
	}
	return name
}

func driverRegistered(name string) bool {
	for _, d := range sql.Drivers() {
		if d == name {
			return true
		}
	}
	return false
}
