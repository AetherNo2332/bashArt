package assembly_test

// Real-graph maintenance tests: the scheduled sweeps are driven through
// NewMaintenance / RunOnce over a real Slice1 graph, a migrated SQLite file and
// the production stores. Only the payment gateway and the task evidence source
// are scripted where a top-up checkout or a failed-task incident is needed.

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log"
	"math/big"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"bashart/backend/assembly"
	"bashart/backend/capability/assets"
	assetsstore "bashart/backend/capability/assets/store"
	"bashart/backend/capability/billing"
	billingapi "bashart/backend/capability/billing/api"
	billingstore "bashart/backend/capability/billing/store"
	storagequotaapi "bashart/backend/capability/storagequota/api"
	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	"bashart/backend/migrations"
)

// mapBackoff is an in-memory billingapi.Backoff for the scripted module.
type mapBackoff struct {
	mu   sync.Mutex
	rows map[string]struct {
		until   time.Time
		attempt int
	}
}

func newMapBackoff() *mapBackoff {
	return &mapBackoff{rows: map[string]struct {
		until   time.Time
		attempt int
	}{}}
}

func (b *mapBackoff) Load(_ context.Context, key string) (time.Time, int, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	row, ok := b.rows[key]
	return row.until, row.attempt, ok, nil
}

func (b *mapBackoff) Store(_ context.Context, key string, until time.Time, attempt int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rows[key] = struct {
		until   time.Time
		attempt int
	}{until: until, attempt: attempt}
	return nil
}

func (b *mapBackoff) Clear(_ context.Context, key string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.rows, key)
	return nil
}

// noopBillingAuditSink drops the governance audit rows in these focused tests.
type noopBillingAuditSink struct{}

func (noopBillingAuditSink) AppendTx(context.Context, tx.Tx, audit.Entry) error { return nil }

// maintenanceObjects is the assets object/local seam with a switch for the
// physical delete failure that creates a real deletion outbox job.
type maintenanceObjects struct {
	*memObjects
	mu        sync.Mutex
	deleteErr error
}

func (o *maintenanceObjects) Delete(ctx context.Context, key string) error {
	o.mu.Lock()
	err := o.deleteErr
	o.mu.Unlock()
	if err != nil {
		return err
	}
	return o.memObjects.Delete(ctx, key)
}

func (o *maintenanceObjects) setDeleteErr(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.deleteErr = err
}

// maintenanceGraph is one real Slice 1 graph over a migrated SQLite file with
// its shared KV, object bytes, an asset store for seeding and a mutable clock.
type maintenanceGraph struct {
	t       *testing.T
	graph   *assembly.Slice1
	db      *sql.DB
	kv      *memKV
	objects *maintenanceObjects
	store   *assetsstore.S

	clockMu sync.Mutex
	now     time.Time

	idMu sync.Mutex
	seq  int
}

func newMaintenanceGraph(t *testing.T) *maintenanceGraph {
	t.Helper()
	g := &maintenanceGraph{
		t:   t,
		now: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC),
	}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "maintenance.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(context.Background(), db, "sqlite"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	g.db = db
	g.kv = newMemKV()
	g.objects = &maintenanceObjects{memObjects: newMemObjects()}

	deps := testDeps(t)
	deps.DB = db
	deps.SQLDialect = "sqlite"
	deps.KV = g.kv
	deps.Now = g.nowFn
	deps.NewID = g.newID
	deps.Assets.Objects = g.objects
	deps.Assets.Local = g.objects
	graph, err := assembly.BuildSlice1(deps)
	if err != nil {
		t.Fatalf("build slice1: %v", err)
	}
	g.graph = graph

	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb handle: %v", err)
	}
	store, err := assetsstore.New(assetsstore.Deps{
		DB:  handle,
		Now: g.nowFn,
	})
	if err != nil {
		t.Fatalf("assets store for seeding: %v", err)
	}
	g.store = store
	return g
}

func (g *maintenanceGraph) nowFn() time.Time {
	g.clockMu.Lock()
	defer g.clockMu.Unlock()
	return g.now
}

func (g *maintenanceGraph) currentNow() time.Time { return g.nowFn() }

func (g *maintenanceGraph) setNow(now time.Time) {
	g.clockMu.Lock()
	defer g.clockMu.Unlock()
	g.now = now
}

func (g *maintenanceGraph) advance(d time.Duration) {
	g.clockMu.Lock()
	defer g.clockMu.Unlock()
	g.now = g.now.Add(d)
}

func (g *maintenanceGraph) newID() (string, error) {
	g.idMu.Lock()
	defer g.idMu.Unlock()
	g.seq++
	return fmt.Sprintf("00000000-0000-7000-8000-%012d", g.seq), nil
}

func (g *maintenanceGraph) maintenanceDeps(location *time.Location) assembly.MaintenanceDeps {
	return assembly.MaintenanceDeps{KV: g.kv, Now: g.nowFn, Location: location, NewID: g.newID}
}

func (g *maintenanceGraph) newRuntime(t *testing.T, location *time.Location) *assembly.MaintenanceRuntime {
	t.Helper()
	if location == nil {
		location = time.UTC
	}
	runtime, err := assembly.NewMaintenance(g.graph, g.maintenanceDeps(location))
	if err != nil {
		t.Fatalf("new maintenance: %v", err)
	}
	return runtime
}

func (g *maintenanceGraph) count(query string, args ...any) int64 {
	g.t.Helper()
	var total int64
	if err := g.db.QueryRowContext(context.Background(), query, args...).Scan(&total); err != nil {
		g.t.Fatalf("count %q: %v", query, err)
	}
	return total
}

// maintenanceBillingOptions are the seams the production graph cannot vary
// through Slice1Deps yet: task failure evidence (Facts) and the auto-refund
// switch (Thresholds). Everything else is the real billing module/store.
type maintenanceBillingOptions struct {
	facts      func(context.Context, []string) ([]billingapi.Incident, error)
	thresholds func(string) billingapi.Thresholds
}

// useBillingModule swaps the graph's billing module for a real one over the
// same SQLite file with scripted facts and thresholds.
func (g *maintenanceGraph) useBillingModule(t *testing.T, opts maintenanceBillingOptions) *billing.Module {
	t.Helper()
	handle, err := sqldb.Open(g.db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb handle: %v", err)
	}
	store, err := billingstore.New(billingstore.Deps{
		DB:  handle,
		Now: g.nowFn,
	})
	if err != nil {
		t.Fatalf("billing store for maintenance: %v", err)
	}
	facts := opts.facts
	if facts == nil {
		facts = func(context.Context, []string) ([]billingapi.Incident, error) { return nil, nil }
	}
	thresholds := opts.thresholds
	if thresholds == nil {
		thresholds = func(string) billingapi.Thresholds { return billingapi.Thresholds{} }
	}
	module, err := billing.New(billingapi.Deps{
		Ledger:     store,
		Orders:     store,
		Patrol:     store,
		Backoff:    newMapBackoff(),
		Shop:       store,
		Audit:      noopBillingAuditSink{},
		Now:        g.nowFn,
		NewID:      g.newID,
		Thresholds: thresholds,
		Facts:      facts,
	})
	if err != nil {
		t.Fatalf("billing module for maintenance: %v", err)
	}
	g.graph.Billing = module
	return module
}

func failedTaskFacts(_ context.Context, ids []string) ([]billingapi.Incident, error) {
	out := make([]billingapi.Incident, 0, len(ids))
	for _, id := range ids {
		out = append(out, billingapi.Incident{OrderID: id, TaskStatus: "failed"})
	}
	return out, nil
}

func maintenancePNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

// TestMaintenance_JobTableMatchesRegisteredSweepNames locks the registered
// sweep name set and the per-job wiring invariants the runtime exposes through
// Jobs(): every job has a non-empty unique name, the names are sorted, and the
// registered list matches the production schedule table on both sides. This
// pins a data fact (the job list), not sweep behavior: what each sweep does,
// and its per-job interval / timeout / lease key / TTL / backoff base, are
// covered by the internal TestMaintenanceRuntime_JobSchedule.
func TestMaintenance_JobTableMatchesRegisteredSweepNames(t *testing.T) {
	g := newMaintenanceGraph(t)
	runtime := g.newRuntime(t, time.UTC)
	// Registered sweep names are a data fact of the production schedule table;
	// the set below is updated when the schedule table gains or loses a sweep.
	want := map[string]bool{
		"assets_backfill_probe":       true,
		"assets_drain_migrations":     true,
		"assets_drain_offloads":       true,
		"assets_reclaim_trash":        true,
		"assets_reclaim_unreferenced": true,
		"assets_retry_deletions":      true,
		"billing_auto_refund":         true,
		"billing_close_expired":       true,
		"billing_notify_retry":        true,
		"billing_patrol":              true,
		"billing_reconcile":           true,
		"mail_sweep":                  true,
	}
	got := runtime.Jobs()
	if len(got) == 0 {
		t.Fatal("runtime registered no maintenance jobs")
	}
	seen := make(map[string]bool, len(got))
	for i, name := range got {
		if strings.TrimSpace(name) == "" {
			t.Fatalf("job %d has an empty name", i)
		}
		if seen[name] {
			t.Fatalf("duplicate maintenance job name %q", name)
		}
		seen[name] = true
		if !want[name] {
			t.Fatalf("unregistered sweep %q in the runtime job table", name)
		}
	}
	for name := range want {
		if !seen[name] {
			t.Fatalf("registered sweep %q missing from the runtime job table", name)
		}
	}
	if !slices.IsSorted(got) {
		t.Fatalf("Jobs() = %v, want names sorted ascending", got)
	}
}

// TestMaintenanceRuntime_ValidatesWiringAgainstRealGraph: with a complete graph,
// every missing runtime dependency fails at construction.
func TestMaintenanceRuntime_ValidatesWiringAgainstRealGraph(t *testing.T) {
	g := newMaintenanceGraph(t)
	base := g.maintenanceDeps(time.UTC)
	if _, err := assembly.NewMaintenance(nil, base); err == nil {
		t.Fatal("NewMaintenance accepted a nil graph")
	}
	cases := []struct {
		name   string
		mutate func(*assembly.MaintenanceDeps)
		want   string
	}{
		{"no kv", func(d *assembly.MaintenanceDeps) { d.KV = nil }, "KV"},
		{"no clock", func(d *assembly.MaintenanceDeps) { d.Now = nil }, "Now"},
		{"no location", func(d *assembly.MaintenanceDeps) { d.Location = nil }, "Location"},
		{"no id source", func(d *assembly.MaintenanceDeps) { d.NewID = nil }, "NewID"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deps := base
			tc.mutate(&deps)
			_, err := assembly.NewMaintenance(g.graph, deps)
			if err == nil {
				t.Fatalf("NewMaintenance accepted %s", tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not name %s", err, tc.want)
			}
		})
	}
}

// TestMaintenance_MailSweepDeletesOldEmailLogs: the mail sweep deletes
// rows older than 90 days, and a held shared retention lease skips the delete
// without being treated as a failure (the next round after release runs at once).
func TestMaintenance_MailSweepDeletesOldEmailLogs(t *testing.T) {
	g := newMaintenanceGraph(t)
	ctx := context.Background()
	now := g.currentNow()
	insert := func(id string, at time.Time) {
		t.Helper()
		_, err := g.db.ExecContext(ctx,
			`INSERT INTO email_logs (id, user_id, to_address, template, subject, status, error, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, "u1", "user@example.com", "verify_email", "your code", "sent", "", at.UTC().Format("2006-01-02T15:04:05.000Z"))
		if err != nil {
			t.Fatalf("seed email log %s: %v", id, err)
		}
	}
	insert("old-log", now.Add(-91*24*time.Hour))
	insert("fresh-log", now.Add(-time.Hour))

	runtime := g.newRuntime(t, time.UTC)
	release, ok, err := g.kv.Lease(ctx, "bashart:mail:retention:sweep", time.Minute)
	if err != nil || !ok {
		t.Fatalf("hold retention lease = ok %t, err %v", ok, err)
	}
	runtime.RunOnce(ctx)
	if got := g.count(`SELECT COUNT(*) FROM email_logs`); got != 2 {
		t.Fatalf("email logs after a held retention lease = %d, want 2 (skip must delete nothing)", got)
	}
	if err := release(); err != nil {
		t.Fatalf("release retention lease: %v", err)
	}
	// No clock advance and no backoff: the skipped round was not a failure, so
	// the very next round runs and deletes the old row.
	runtime.RunOnce(ctx)
	if got := g.count(`SELECT COUNT(*) FROM email_logs WHERE id = 'old-log'`); got != 0 {
		t.Fatalf("old email log rows after the sweep = %d, want 0", got)
	}
	if got := g.count(`SELECT COUNT(*) FROM email_logs WHERE id = 'fresh-log'`); got != 1 {
		t.Fatalf("fresh email log rows after the sweep = %d, want 1", got)
	}
}

// TestMaintenance_RetryDeletionsRuns: a failed physical delete becomes a real
// outbox job; once the object store recovers the maintenance sweep retries it,
// removes the row and reclaims the stored bytes.
func TestMaintenance_RetryDeletionsRuns(t *testing.T) {
	g := newMaintenanceGraph(t)
	ctx := context.Background()
	if _, err := g.graph.StorageQuota.IssueGrant(ctx, storagequotaapi.IssueGrantRequest{UserID: "u1", Bytes: 1 << 20, DurationDays: 0, CreatedBy: "test"}); err != nil {
		t.Fatalf("grant storage: %v", err)
	}
	resource, err := g.graph.Assets.RegisterDirect(ctx, assets.UploadRequest{
		UserID: "u1", UploadKey: "k-retry", TotalSize: 500, Mode: assets.IngestDirect,
	})
	if err != nil {
		t.Fatalf("register resource: %v", err)
	}
	g.objects.setDeleteErr(errors.New("object store down"))
	result, err := g.graph.Assets.DeleteResources(ctx, "u1", []string{resource.ID})
	if err != nil || len(result.Failed) != 1 || len(result.Deleted) != 0 {
		t.Fatalf("failed delete = %+v, %v; want one failed and no deleted", result, err)
	}
	if got := g.count(`SELECT COUNT(*) FROM resource_deletion_jobs WHERE resource_id = ? AND status = 'failed'`, resource.ID); got != 1 {
		t.Fatalf("failed deletion jobs = %d, want 1", got)
	}

	g.objects.setDeleteErr(nil)
	g.advance(16 * time.Second) // the first retry is due after the 15s backoff unit
	runtime := g.newRuntime(t, time.UTC)
	runtime.RunOnce(ctx)

	if got := g.count(`SELECT COUNT(*) FROM resources WHERE id = ?`, resource.ID); got != 0 {
		t.Fatalf("resource rows after the retry sweep = %d, want 0", got)
	}
	if got := g.count(`SELECT COUNT(*) FROM resource_deletion_jobs WHERE resource_id = ? AND status = 'done'`, resource.ID); got != 1 {
		t.Fatalf("done deletion jobs = %d, want 1", got)
	}
	status, err := g.graph.StorageQuota.Status(ctx, "u1")
	if err != nil {
		t.Fatalf("quota status: %v", err)
	}
	if status.UsedBytes != 0 {
		t.Fatalf("used_bytes after the retry sweep = %d, want 0", status.UsedBytes)
	}
}

// TestMaintenance_DrainOffloadsRuns: the drain sweep retries a due failed
// offload job, transfers the local bytes to object storage and switches the row.
func TestMaintenance_DrainOffloadsRuns(t *testing.T) {
	g := newMaintenanceGraph(t)
	ctx := context.Background()
	if err := g.store.InsertResource(ctx, assets.Resource{
		ID: "r-drain", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/r-drain",
		StoredBytes: 500, IngestMode: "store", PlaybackStatus: "ready", PlaybackObjectKey: "playback/r-drain",
		UploadKey: "k-drain", StorageLocation: assets.StorageLocationLocal, CreatedAt: g.currentNow(),
	}); err != nil {
		t.Fatalf("seed drain resource: %v", err)
	}
	if err := g.objects.Put(ctx, "/local/r-drain", []byte("local-bytes")); err != nil {
		t.Fatalf("seed local bytes: %v", err)
	}
	if err := g.store.EnqueueOffloadJob(ctx, assets.OffloadJob{
		ID: "off-drain", ResourceID: "r-drain", UserID: "u1", LocalPath: "/local/r-drain",
		Size: 500, Status: "failed", Attempts: 1, NextAttemptAt: g.currentNow().Add(-time.Second),
	}); err != nil {
		t.Fatalf("seed failed offload job: %v", err)
	}

	runtime := g.newRuntime(t, time.UTC)
	runtime.RunOnce(ctx)

	got, err := g.store.Resource(ctx, "u1", "r-drain")
	if err != nil {
		t.Fatalf("read drained resource: %v", err)
	}
	if got.StorageLocation != assets.StorageLocationObjectStorage {
		t.Fatalf("storage location after drain = %q, want object_storage", got.StorageLocation)
	}
	if got.PlaybackStatus != "none" || got.PlaybackObjectKey != "" {
		t.Fatalf("local playback copy still recorded after drain: %+v", got)
	}
	data, err := g.objects.Read(ctx, "objects/u1/r-drain")
	if err != nil || string(data) != "local-bytes" {
		t.Fatalf("object bytes after drain = %q, %v; want the local bytes transferred", data, err)
	}
	if got := g.count(`SELECT COUNT(*) FROM resource_offload_jobs WHERE resource_id = 'r-drain' AND status = 'done'`); got != 1 {
		t.Fatalf("done offload jobs = %d, want 1", got)
	}
}

// TestMaintenance_BackfillProbeRuns: the probe backfill finds an unprobed image
// row, reads its bytes, probes it and stamps width/height/probed_at.
func TestMaintenance_BackfillProbeRuns(t *testing.T) {
	g := newMaintenanceGraph(t)
	ctx := context.Background()
	imageBytes := maintenancePNG(t, 16, 12)
	if err := g.store.InsertResource(ctx, assets.Resource{
		ID: "r-probe", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/r-probe",
		StoredBytes: int64(len(imageBytes)), IngestMode: "direct", UploadKey: "k-probe", CreatedAt: g.currentNow(),
	}); err != nil {
		t.Fatalf("seed probe resource: %v", err)
	}
	if err := g.objects.Put(ctx, "objects/u1/r-probe", imageBytes); err != nil {
		t.Fatalf("seed image bytes: %v", err)
	}
	if got := g.count(`SELECT COUNT(*) FROM resources WHERE id = 'r-probe' AND probed_at = ''`); got != 1 {
		t.Fatalf("unprobed seed rows = %d, want 1", got)
	}

	runtime := g.newRuntime(t, time.UTC)
	runtime.RunOnce(ctx)

	got, err := g.store.Resource(ctx, "u1", "r-probe")
	if err != nil {
		t.Fatalf("read probed resource: %v", err)
	}
	if got.Width != 16 || got.Height != 12 {
		t.Fatalf("probed dimensions = %dx%d, want 16x12", got.Width, got.Height)
	}
	if got.ProbedAt.IsZero() {
		t.Fatalf("probed_at is still zero after the backfill: %+v", got)
	}
	if got.Container != "image:png" {
		t.Fatalf("probed container = %q, want image:png", got.Container)
	}
}

// TestMaintenance_BillingAutoRefundScansAndApplies: with failed-task evidence a
// reserved order is refunded by the sweep under the system actor and the stable
// auto:<orderID> key; with the switch disabled nothing is refunded.
func TestMaintenance_BillingAutoRefundScansAndApplies(t *testing.T) {
	seed := func(t *testing.T, opts maintenanceBillingOptions) (*maintenanceGraph, *billing.Module, billingapi.Order) {
		t.Helper()
		g := newMaintenanceGraph(t)
		module := g.useBillingModule(t, opts)
		ctx := context.Background()
		if _, err := module.AdminGrant(ctx, "seed-admin", "u1", *big.NewInt(1_000_000), "seed"); err != nil {
			t.Fatalf("seed credits: %v", err)
		}
		order, err := module.Reserve(ctx, billingapi.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: "auto-refund-1", Microcredits: *big.NewInt(300),
		})
		if err != nil {
			t.Fatalf("reserve order: %v", err)
		}
		if order.Status != "reserved" {
			t.Fatalf("new order status = %q, want reserved", order.Status)
		}
		return g, module, order
	}

	t.Run("enabled", func(t *testing.T) {
		g, module, order := seed(t, maintenanceBillingOptions{facts: failedTaskFacts})
		ctx := context.Background()
		runtime := g.newRuntime(t, time.UTC)
		runtime.RunOnce(ctx)

		got, err := module.Order(ctx, order.ID)
		if err != nil {
			t.Fatalf("read refunded order: %v", err)
		}
		if got.Status != "refunded" {
			t.Fatalf("order status = %q, want refunded", got.Status)
		}
		if got.RefundedMicrocredits.Int64() != 300 {
			t.Fatalf("refunded microcredits = %s, want 300", got.RefundedMicrocredits.String())
		}
		account, err := module.Account(ctx, "u1")
		if err != nil {
			t.Fatalf("account after refund: %v", err)
		}
		if account.AvailableMicrocredits.Int64() != 1_000_000 || account.ReservedMicrocredits.Int64() != 0 {
			t.Fatalf("account after refund = available %s reserved %s, want 1000000 / 0",
				account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
		}
		var key string
		if err := g.db.QueryRowContext(ctx, `SELECT refund_idempotency_key FROM billing_orders WHERE id = ?`, order.ID).Scan(&key); err != nil {
			t.Fatalf("read refund key: %v", err)
		}
		if want := "auto:" + order.ID; key != want {
			t.Fatalf("refund idempotency key = %q, want %q", key, want)
		}
		var actor, memo string
		if err := g.db.QueryRowContext(ctx,
			`SELECT actor_user_id, memo FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'order_refund'`, order.ID,
		).Scan(&actor, &memo); err != nil {
			t.Fatalf("read refund ledger entry: %v", err)
		}
		if actor != "system:auto-refund" || memo != "auto refund: failed task" {
			t.Fatalf("refund ledger actor/memo = %q / %q, want the system auto-refund actor and reason", actor, memo)
		}
	})

	t.Run("switch disabled", func(t *testing.T) {
		g, module, order := seed(t, maintenanceBillingOptions{
			facts: failedTaskFacts,
			thresholds: func(string) billingapi.Thresholds {
				return billingapi.Thresholds{AutoRefundDisabled: true}
			},
		})
		ctx := context.Background()
		runtime := g.newRuntime(t, time.UTC)
		runtime.RunOnce(ctx)

		got, err := module.Order(ctx, order.ID)
		if err != nil {
			t.Fatalf("read order: %v", err)
		}
		if got.Status != "reserved" || got.RefundedMicrocredits.Sign() != 0 {
			t.Fatalf("order with the switch disabled = status %q refunded %s, want reserved / 0",
				got.Status, got.RefundedMicrocredits.String())
		}
		if n := g.count(`SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'order_refund'`, order.ID); n != 0 {
			t.Fatalf("refund ledger rows with the switch disabled = %d, want 0", n)
		}
	})
}

// TestMaintenance_PatrolIsReadOnly: the patrol sweep counts a stale in-flight
// order (the log line carries count=1) and changes neither the order, the
// account nor the ledger.
func TestMaintenance_PatrolIsReadOnly(t *testing.T) {
	g := newMaintenanceGraph(t)
	ctx := context.Background()
	module := g.useBillingModule(t, maintenanceBillingOptions{})
	if _, err := module.AdminGrant(ctx, "seed-admin", "u1", *big.NewInt(1_000_000), "seed"); err != nil {
		t.Fatalf("seed credits: %v", err)
	}
	order, err := module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: "patrol-readonly", Microcredits: *big.NewInt(300),
	})
	if err != nil {
		t.Fatalf("reserve order: %v", err)
	}
	g.advance(16 * time.Minute) // past the default 15m patrol clock

	var status, updatedAt string
	var actual, refunded int64
	readOrder := func() {
		t.Helper()
		if err := g.db.QueryRowContext(ctx,
			`SELECT status, actual_microcredits, refunded_microcredits, updated_at FROM billing_orders WHERE id = ?`, order.ID,
		).Scan(&status, &actual, &refunded, &updatedAt); err != nil {
			t.Fatalf("read order snapshot: %v", err)
		}
	}
	readOrder()
	orderBefore := status + "|" + updatedAt
	accountBefore := fmt.Sprintf("%d|%d", g.count(`SELECT available_microcredits FROM credit_accounts WHERE user_id = 'u1'`),
		g.count(`SELECT reserved_microcredits FROM credit_accounts WHERE user_id = 'u1'`))
	ledgerBefore := g.count(`SELECT COUNT(*) FROM credit_ledger_entries`)

	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	runtime := g.newRuntime(t, time.UTC)
	runtime.RunOnce(ctx)
	log.SetOutput(previous)

	if !strings.Contains(logs.String(), "job=billing_patrol count=1") {
		t.Fatalf("patrol log does not report count=1: %s", logs.String())
	}
	readOrder()
	if after := status + "|" + updatedAt; after != orderBefore {
		t.Fatalf("order changed after patrol: %s -> %s", orderBefore, after)
	}
	if actual != 0 || refunded != 0 {
		t.Fatalf("patrol changed order money: actual %d refunded %d", actual, refunded)
	}
	accountAfter := fmt.Sprintf("%d|%d", g.count(`SELECT available_microcredits FROM credit_accounts WHERE user_id = 'u1'`),
		g.count(`SELECT reserved_microcredits FROM credit_accounts WHERE user_id = 'u1'`))
	if accountAfter != accountBefore {
		t.Fatalf("patrol changed the account: %s -> %s", accountBefore, accountAfter)
	}
	if after := g.count(`SELECT COUNT(*) FROM credit_ledger_entries`); after != ledgerBefore {
		t.Fatalf("patrol wrote ledger rows: %d -> %d", ledgerBefore, after)
	}
}
