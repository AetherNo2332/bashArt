//go:build pg_live

package store

// PostgreSQL live proof for the structured unique-conflict classification on
// identity's write paths. Run against a dedicated test database (the test resets
// the public schema):
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:5432/bashart_slice1_test?sslmode=disable \
//	  go test -tags pg_live ./capability/identity/store -run '^TestPG_Live_IdentityUniqueConflictClassification$' -count=1 -v

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/capability/identity/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

func identityPGUser(id, username, email string, now time.Time) api.User {
	return api.User{
		ID: id, Username: username, Email: email, DisplayName: username,
		AvatarMode: "preset", Role: "user", Status: "active", UserGroup: "default",
		PasswordHash: "$2a$10$pg-fixture-" + id,
		CreatedAt:    now, UpdatedAt: now,
	}
}

func TestPG_Live_IdentityUniqueConflictClassification(t *testing.T) {
	ctx := context.Background()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations on postgres: %v", err)
	}
	handle, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatalf("open sqldb: %v", err)
	}
	store, err := New(Deps{DB: handle})
	if err != nil {
		t.Fatalf("identity store: %v", err)
	}
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	first := identityPGUser("00000000-0000-7000-8000-000000000001", "alice", "alice@example.com", now)
	if err := store.Create(ctx, first); err != nil {
		t.Fatalf("create first account on postgres: %v", err)
	}

	// Duplicate email must be the structured SQLSTATE 23505 -> ErrConflict.
	duplicateEmail := identityPGUser("00000000-0000-7000-8000-000000000002", "bob", "alice@example.com", now)
	err = store.Create(ctx, duplicateEmail)
	if !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate email on PG = %v, want ErrConflict", err)
	}
	if errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("unique violation on PG was reported as unavailable: %v", err)
	}

	// Updating onto an existing address is the same structured conflict.
	second := identityPGUser("00000000-0000-7000-8000-000000000003", "carol", "carol@example.com", now)
	if err := store.Create(ctx, second); err != nil {
		t.Fatalf("create second account on postgres: %v", err)
	}
	clash := second
	clash.Email = "alice@example.com"
	if _, err := store.Update(ctx, clash, second, false); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate email update on PG = %v, want ErrConflict", err)
	} else if errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("duplicate email update on PG reported as unavailable: %v", err)
	}
}
