package main

// Startup wiring tests for the maintenance runtime: the process shell builds
// the real Slice 1 graph over SQLite, starts the runtime through startMaintenance
// (the helper run() calls) and observes an immediate first run doing real work.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/assembly"
	"bashart/backend/cmd/server/infra"
	"bashart/backend/foundation/outbound"
	"bashart/backend/migrations"
)

// maintenanceKVStub is a zero-IO assembly.KV: leases are atomic in memory and
// the release closure removes the key, like the Redis adapter's compare-delete.
type maintenanceKVStub struct {
	mu     sync.Mutex
	held   map[string]bool
	values map[string]string
	counts map[string]int64
}

func newMaintenanceKVStub() *maintenanceKVStub {
	return &maintenanceKVStub{
		held:   map[string]bool{},
		values: map[string]string{},
		counts: map[string]int64{},
	}
}

func (k *maintenanceKVStub) Incr(_ context.Context, key string, delta int64, _ time.Duration) (int64, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.counts[key] += delta
	return k.counts[key], nil
}

func (k *maintenanceKVStub) Remember(_ context.Context, key string, _ time.Duration) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.values[key]; ok {
		return false, nil
	}
	k.values[key] = "1"
	return true, nil
}

func (k *maintenanceKVStub) Lease(_ context.Context, key string, _ time.Duration) (func() error, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.held[key] {
		return nil, false, nil
	}
	k.held[key] = true
	return func() error {
		k.mu.Lock()
		defer k.mu.Unlock()
		delete(k.held, key)
		return nil
	}, true, nil
}

func (k *maintenanceKVStub) Get(_ context.Context, key string) (string, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	value, ok := k.values[key]
	return value, ok, nil
}

func (k *maintenanceKVStub) Put(_ context.Context, key, value string, _ time.Duration) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.values[key] = value
	return nil
}

func (k *maintenanceKVStub) Delete(_ context.Context, keys ...string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, key := range keys {
		delete(k.values, key)
	}
	return nil
}

func (k *maintenanceKVStub) Publish(context.Context, string, string) error { return nil }

// maintenanceObjectsStub satisfies the assets Objects and Local interfaces
// structurally (all their methods use stdlib types), so cmd/server tests need
// not import a capability package.
type maintenanceObjectsStub struct {
	mu    sync.Mutex
	blobs map[string][]byte
}

func newMaintenanceObjectsStub() *maintenanceObjectsStub {
	return &maintenanceObjectsStub{blobs: map[string][]byte{}}
}

func (o *maintenanceObjectsStub) Put(_ context.Context, key string, data []byte) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.blobs[key] = append([]byte(nil), data...)
	return nil
}

func (o *maintenanceObjectsStub) Delete(_ context.Context, key string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.blobs, key)
	return nil
}

func (o *maintenanceObjectsStub) Join(_ context.Context, destKey string, partKeys []string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	var joined []byte
	for _, key := range partKeys {
		joined = append(joined, o.blobs[key]...)
	}
	o.blobs[destKey] = joined
	return nil
}

func (o *maintenanceObjectsStub) FreeBytes(context.Context, string) (int64, error) {
	return 1 << 40, nil
}

func (o *maintenanceObjectsStub) Read(_ context.Context, path string) ([]byte, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	body, ok := o.blobs[path]
	if !ok {
		return nil, errors.New("missing object")
	}
	return body, nil
}

func (o *maintenanceObjectsStub) ReadHead(_ context.Context, path string, limit int64) ([]byte, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	body, ok := o.blobs[path]
	if !ok {
		return nil, errors.New("missing object")
	}
	if limit > 0 && int64(len(body)) > limit {
		body = body[:limit]
	}
	return body, nil
}

func (o *maintenanceObjectsStub) Remove(_ context.Context, path string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.blobs, path)
	return nil
}

// Verify runs the write → read-back → delete round-trip probe over the stub
// blobs and reports the verdict.
func (o *maintenanceObjectsStub) Verify(_ context.Context, key string, sample []byte) (bool, string, int64, error) {
	digest := sha256.Sum256(sample)
	hexDigest := hex.EncodeToString(digest[:])
	size := int64(len(sample))
	o.mu.Lock()
	defer o.mu.Unlock()
	o.blobs[key] = append([]byte(nil), sample...)
	readBack, ok := o.blobs[key]
	ok = ok && bytes.Equal(readBack, sample)
	delete(o.blobs, key)
	return ok, hexDigest, size, nil
}

// buildMaintenanceWiringGraph builds the real composition root over a migrated
// SQLite file with stdlib-only process adapters.
func buildMaintenanceWiringGraph(t *testing.T) (*assembly.Slice1, *sql.DB, *maintenanceKVStub) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "maintenance-wiring.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(context.Background(), db, "sqlite"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	kv := newMaintenanceKVStub()
	objects := newMaintenanceObjectsStub()
	providers, warning, err := assembly.OAuthProviders("")
	if err != nil {
		t.Fatalf("oauth providers: %v", err)
	}
	if warning != "" {
		t.Logf("oauth providers warning: %s", warning)
	}
	outboundClient, err := outbound.New(outbound.Deps{})
	if err != nil {
		t.Fatalf("outbound client: %v", err)
	}
	graph, err := assembly.BuildSlice1(assembly.Slice1Deps{
		DB:         db,
		SQLDialect: "sqlite",
		KV:         kv,
		Assets: assembly.AssetsDeps{
			Objects: objects,
			Local:   objects,
			SealKey: bytes.Repeat([]byte("s"), 32),
		},
		Identity: assembly.IdentityDeps{
			Providers: providers,
			Scopes:    []string{"user", "asset", "audit", "settings", "canvas"},
			GrantKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
			Outbound:  outboundClient,
		},
		Billing: assembly.BillingDeps{Provider: "disabled"},
	})
	if err != nil {
		t.Fatalf("build slice1: %v", err)
	}
	return graph, db, kv
}

// TestStartMaintenance_TriggersJobAfterGraphBuild: after BuildSlice1 the process
// shell's startMaintenance helper launches the registered maintenance jobs;
// the mail sweep runs immediately and deletes an old email-log row from the
// real SQLite file. stop then cancels every job goroutine and waits for Run to
// return.
func TestStartMaintenance_TriggersJobAfterGraphBuild(t *testing.T) {
	graph, db, kv := buildMaintenanceWiringGraph(t)
	ctx := context.Background()

	// The inspection runtime exposes the registered sweeps, including the
	// durable notification retry sweep, the storage migration drain sweep, the
	// recycle-bin reclaim sweep and the unreferenced-asset reclaim sweep. This
	// pins the job list as a data fact; per-job schedule fields are covered by
	// the assembly TestMaintenanceRuntime_JobSchedule.
	inspect, err := assembly.NewMaintenance(graph, assembly.MaintenanceDeps{
		KV: kv, Now: time.Now, Location: time.UTC,
		NewID: func() (string, error) { return "wiring-inspect", nil },
	})
	if err != nil {
		t.Fatalf("new maintenance for inspection: %v", err)
	}
	registered := inspect.Jobs()
	if len(registered) == 0 {
		t.Fatal("inspection runtime registered no maintenance jobs")
	}
	seen := make(map[string]bool, len(registered))
	foundNotifyRetry := false
	foundReclaimTrash := false
	foundReclaimUnreferenced := false
	for _, name := range registered {
		if seen[name] {
			t.Fatalf("duplicate maintenance job name %q", name)
		}
		seen[name] = true
		switch name {
		case "billing_notify_retry":
			foundNotifyRetry = true
		case "assets_reclaim_trash":
			foundReclaimTrash = true
		case "assets_reclaim_unreferenced":
			foundReclaimUnreferenced = true
		}
	}
	if !foundNotifyRetry {
		t.Fatal("billing_notify_retry is not registered")
	}
	if !foundReclaimTrash {
		t.Fatal("assets_reclaim_trash is not registered")
	}
	if !foundReclaimUnreferenced {
		t.Fatal("assets_reclaim_unreferenced is not registered")
	}

	old := time.Now().UTC().Add(-100 * 24 * time.Hour).Format("2006-01-02T15:04:05.000Z")
	if _, err := db.ExecContext(ctx,
		`INSERT INTO email_logs (id, user_id, to_address, template, subject, status, error, created_at)
		 VALUES ('wiring-old-log', '', 'old@example.com', 'verify_email', 'code', 'sent', '', ?)`, old,
	); err != nil {
		t.Fatalf("seed old email log: %v", err)
	}

	stop, err := startMaintenance(ctx, graph, assembly.MaintenanceDeps{
		KV:       kv,
		Now:      time.Now,
		Location: time.UTC,
		NewID:    func() (string, error) { return "wiring-runtime-1", nil },
	})
	if err != nil {
		t.Fatalf("start maintenance: %v", err)
	}
	stopWithin := func() {
		t.Helper()
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := stop(waitCtx); err != nil {
			t.Fatalf("stop maintenance: %v", err)
		}
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		var count int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_logs WHERE id = 'wiring-old-log'`).Scan(&count); err != nil {
			stopWithin()
			t.Fatalf("count old email log: %v", err)
		}
		if count == 0 {
			break
		}
		if time.Now().After(deadline) {
			stopWithin()
			t.Fatal("startMaintenance did not trigger the mail sweep after graph build")
		}
		time.Sleep(10 * time.Millisecond)
	}
	stopWithin()
}

// TestRun_InvalidBillingThresholdFailsBeforeWiring: the two BASHART_BILLING_*
// clocks are startup configuration; a non-positive value stops run() at config
// time, before any database is opened or listener exists.
func TestRun_InvalidBillingThresholdFailsBeforeWiring(t *testing.T) {
	for _, name := range []string{"BASHART_BILLING_REVIEW_STALE_AFTER", "BASHART_BILLING_AUTO_REFUND_CUTOFF"} {
		for _, raw := range []string{"not-a-duration", "0s", "-5m"} {
			t.Run(name+"/"+raw, func(t *testing.T) {
				dir := t.TempDir()
				dsn := filepath.Join(dir, "bad-threshold.db")
				env := baseServerEnv(dir, dsn)
				env[name] = raw
				applyServerEnv(t, env)

				err := run()
				if err == nil {
					t.Fatalf("run() accepted %s=%q", name, raw)
				}
				if !errors.Is(err, infra.ErrInvalidConfig) {
					t.Fatalf("run() error = %v, want ErrInvalidConfig", err)
				}
				if !strings.Contains(err.Error(), name) {
					t.Fatalf("run() error = %v, want it to name %s", err, name)
				}
				if strings.Contains(err.Error(), "listen:") {
					t.Fatalf("run() reached the listener with %s=%q: %v", name, raw, err)
				}
			})
		}
	}
}
