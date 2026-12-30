//go:build pg_live

package store_test

// PostgreSQL live proof for the storage-grant ledger DurationDays column: the
// grant request writes an int64 day count and reads it back unchanged. Run
// against a dedicated test database (the test resets the public schema):
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:5432/bashart_slice1_test?sslmode=disable \
//	  go test -tags pg_live ./capability/storagequota/store -run '^TestPG_Live_GrantDurationDaysRoundTrip$' -count=1 -v

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/capability/storagequota"
	"bashart/backend/capability/storagequota/api"
	"bashart/backend/capability/storagequota/api/contracttest"
	quotastore "bashart/backend/capability/storagequota/store"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

func TestPG_Live_GrantDurationDaysRoundTrip(t *testing.T) {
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
		t.Fatalf("sqldb open: %v", err)
	}
	now := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	adapter, err := quotastore.New(quotastore.Deps{DB: handle, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	mod, err := storagequota.New(contracttest.Deps{Store: adapter, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("module: %v", err)
	}

	cases := []struct {
		name string
		days int64
	}{
		{"thirty days", 30},
		{"boundary max grant days", api.MaxGrantDays},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			grant, err := mod.IssueGrant(ctx, api.IssueGrantRequest{
				UserID:       "u1",
				Source:       api.GrantSourceAdmin,
				Bytes:        10 << 30,
				DurationDays: tc.days,
				CreatedBy:    "test",
			})
			if err != nil {
				t.Fatalf("issue grant: %v", err)
			}
			grants, err := mod.ListMyGrants(ctx, "u1")
			if err != nil {
				t.Fatalf("list grants: %v", err)
			}
			var got *api.StorageGrant
			for i := range grants {
				if grants[i].ID == grant.ID {
					got = &grants[i]
					break
				}
			}
			if got == nil {
				t.Fatalf("grant %s not found in ledger", grant.ID)
			}
			if got.DurationDays != tc.days {
				t.Fatalf("DurationDays = %d, want %d", got.DurationDays, tc.days)
			}
		})
	}

	// Record the persisted column width as evidence for the int64 round-trip:
	// the grant ledger writes an int64 day count into the existing column and
	// reads it back unchanged on PostgreSQL.
	var dataType string
	if err := db.QueryRowContext(ctx,
		`SELECT data_type FROM information_schema.columns
		 WHERE table_name = 'user_storage_grants' AND column_name = 'duration_days'`,
	).Scan(&dataType); err != nil {
		t.Fatalf("read duration_days column type: %v", err)
	}
	t.Logf("duration_days column PostgreSQL data_type = %s", dataType)
}
