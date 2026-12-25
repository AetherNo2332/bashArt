package store_test

// Shared SQLite fixture for the assets store acceptance tests. The real Module
// and real store run over a real SQLite database built by the real migration
// executor; only the non-database ports (object store, KV, clock, ids, refs,
// storage settings) are the in-memory contracttest fake. Quota ledger, grant and
// reservation accounting belong to the storagequota capability, not to this
// fixture.

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	assets "bashart/backend/capability/assets"
	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/api/contracttest"
	assetstore "bashart/backend/capability/assets/store"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

// policyPort is the injected assets-policy persistence slice a test may supply.
// The declaration is local so this package never names the api port (G3).
type policyPort interface {
	Load(ctx context.Context) (api.AssetsPolicy, int64, error)
	Save(ctx context.Context, actorID string, policy api.AssetsPolicy, expectedRevision int64) (int64, error)
	Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}

// sqliteFixture wires the real Module to the real store; the fake supplies the
// non-DB ports (objects, KV, clock, ids, refs, storage settings).
type sqliteFixture struct {
	t      *testing.T
	db     *sql.DB
	store  *assetstore.S
	fake   *contracttest.Fake
	module *assets.Module
}

func newSQLiteFixture(t *testing.T) *sqliteFixture {
	t.Helper()
	return buildFixture(t, nil, nil)
}

// newSQLiteFixtureWithPolicy is newSQLiteFixture with one injected assets-policy
// document, so a policy-driven sweep reads its caliber from the store.
func newSQLiteFixtureWithPolicy(t *testing.T, policy policyPort) *sqliteFixture {
	t.Helper()
	return buildFixture(t, nil, policy)
}

// newSQLiteFixtureWithLocal is newSQLiteFixture with the real-filesystem Local
// port for the offload state-machine tests. (It takes the concrete *diskLocal
// so this external test never names the api.Local port: G3 keeps api ports out
// of non-assembly/non-module code.)
func newSQLiteFixtureWithLocal(t *testing.T, local *diskLocal) *sqliteFixture {
	t.Helper()
	return buildFixture(t, local, nil)
}

func buildFixture(t *testing.T, local *diskLocal, policy policyPort) *sqliteFixture {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1) // :memory: is per-connection
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	fake, deps := contracttest.NewFake()
	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	st, err := assetstore.New(assetstore.Deps{DB: handle, Now: fake.Now})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	deps.Store = st
	if local != nil {
		deps.Local = local
	}
	if policy != nil {
		deps.Policy = policy
	}
	module, err := assets.New(deps)
	if err != nil {
		t.Fatalf("new assets module: %v", err)
	}
	return &sqliteFixture{t: t, db: db, store: st, fake: fake, module: module}
}

func (fx *sqliteFixture) ctx() context.Context { return context.Background() }

func (fx *sqliteFixture) advance(d time.Duration) {
	fx.t.Helper()
	fx.fake.NowTime = fx.fake.NowTime.Add(d)
}

func (fx *sqliteFixture) count(query string, args ...any) int {
	fx.t.Helper()
	var n int
	if err := fx.db.QueryRow(query, args...).Scan(&n); err != nil {
		fx.t.Fatalf("count %q: %v", query, err)
	}
	return n
}
