package assembly

// Maintenance runtime: one goroutine, one distributed lease, one timeout and
// one failure backoff per job. Every sweep calls the capability's existing
// public maintenance method; this file owns scheduling, not business rules.
//
// The runtime is created next to the graph (NewMaintenance) and started by the
// process shell. It is deliberately not a field of Slice1: the graph stays the
// dependency statement of the capabilities, while the scheduler is a process
// lifecycle concern built from it.

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"bashart/backend/capability/assets"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/refund"
	"bashart/backend/foundation/errclass"
)

const (
	maintenanceOwnerPrefix = "maint:"
	maintenanceLeasePrefix = "bashart:maintenance:"
	maintenanceDateLayout  = "2006-01-02"

	// closeExpiredBatch is the per-sweep limit of CloseExpiredOrders.
	closeExpiredBatch = 32

	// notifyRetryBatch is the per-sweep limit of RetryPaymentNotifications.
	notifyRetryBatch = 32

	// The automatic refund job acts as the system account. Leaving the
	// idempotency key empty lets billing derive the stable "auto:<orderID>" key,
	// so a retried sweep never releases the same hold twice.
	autoRefundActor  = "system:auto-refund"
	autoRefundReason = "auto refund: failed task"
)

// Job is one scheduled maintenance sweep. Every field is frozen at
// construction; the runtime gives the job its own goroutine, lease, attempt
// timeout and failure backoff.
type Job struct {
	Name        string
	Interval    time.Duration
	Timeout     time.Duration
	LeaseKey    string
	LeaseTTL    time.Duration
	BackoffBase time.Duration
	Run         func(context.Context) error
}

// MaintenanceDeps is the process seam the runtime needs: the shared lease
// store, the injected clock that stamps every run, the business timezone used
// for day boundaries, and the id source that names this runtime instance.
type MaintenanceDeps struct {
	KV       KV
	Now      func() time.Time
	Location *time.Location
	NewID    func() (string, error)
}

// MaintenanceRuntime schedules the maintenance jobs. Create it with
// NewMaintenance and start it once with Run; RunOnce executes one ordered round
// with the same lease/timeout/backoff rules and no ticker.
type MaintenanceRuntime struct {
	jobs []*maintenanceJob
	kv   KV
	now  func() time.Time
}

type maintenanceJob struct {
	def Job

	mu          sync.Mutex
	failures    int
	nextAllowed time.Time
}

// NewMaintenance validates the wiring and freezes the ten-job schedule. The
// owner id ("maint:<uuid>") is minted once here and stays the same for every
// sweep this runtime runs.
func NewMaintenance(graph *Slice1, deps MaintenanceDeps) (*MaintenanceRuntime, error) {
	if graph == nil {
		return nil, maintenanceWiring("Slice1 graph is required")
	}
	if graph.Identity == nil || graph.Assets == nil || graph.Billing == nil || graph.Payment == nil {
		return nil, maintenanceWiring("Slice1 graph must carry identity, assets, billing and payment before maintenance can start")
	}
	if deps.KV == nil {
		return nil, maintenanceWiring("MaintenanceDeps.KV is required: leases are shared state")
	}
	if deps.Now == nil {
		return nil, maintenanceWiring("MaintenanceDeps.Now is required")
	}
	if deps.Location == nil {
		return nil, maintenanceWiring("MaintenanceDeps.Location is required: reconciliation needs the configured business day")
	}
	if deps.NewID == nil {
		return nil, maintenanceWiring("MaintenanceDeps.NewID is required")
	}
	owner, err := maintenanceOwner(deps.NewID)
	if err != nil {
		return nil, err
	}
	jobs := buildMaintenanceJobs(graph, deps, owner)
	runtime, err := newMaintenanceRuntime(jobs, deps)
	if err != nil {
		return nil, err
	}
	return runtime, nil
}

// Jobs returns the scheduled job names in execution order (sorted by name).
func (m *MaintenanceRuntime) Jobs() []string {
	names := make([]string, len(m.jobs))
	for i, job := range m.jobs {
		names[i] = job.def.Name
	}
	return names
}

// Run starts one goroutine per job. Every job runs immediately once and then
// on its own interval ticker. Cancelling ctx cancels in-flight attempts and
// Run returns only after all job goroutines have stopped.
func (m *MaintenanceRuntime) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, job := range m.jobs {
		wg.Add(1)
		go func(job *maintenanceJob) {
			defer wg.Done()
			m.loop(ctx, job)
		}(job)
	}
	wg.Wait()
}

// RunOnce executes one round of every job in name order without a ticker. It
// still honors the shared lease, the per-job timeout and the per-job backoff
// window (a job that is still backing off is skipped just like a tick).
func (m *MaintenanceRuntime) RunOnce(ctx context.Context) {
	for _, job := range m.jobs {
		if ctx.Err() != nil {
			return
		}
		m.runScheduled(ctx, job)
	}
}

func (m *MaintenanceRuntime) loop(ctx context.Context, job *maintenanceJob) {
	if ctx.Err() != nil {
		return
	}
	m.runScheduled(ctx, job)
	ticker := time.NewTicker(job.def.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.runScheduled(ctx, job)
		}
	}
}

// runScheduled runs one attempt when the job is due. now comes from the
// injected clock each time, so tests and replay can freeze the scheduler.
func (m *MaintenanceRuntime) runScheduled(ctx context.Context, job *maintenanceJob) {
	now := m.now()
	job.mu.Lock()
	due := job.nextAllowed.IsZero() || !now.Before(job.nextAllowed)
	job.mu.Unlock()
	if !due {
		return
	}
	m.attempt(ctx, job)
}

// attempt owns one leased, timed run. A held lease is a skip, not a failure; a
// lease error or a job error is a failure that starts the backoff window.
func (m *MaintenanceRuntime) attempt(ctx context.Context, job *maintenanceJob) {
	attemptCtx, cancel := context.WithTimeout(ctx, job.def.Timeout)
	defer cancel()

	// The lease is acquired on the run context (not the attempt context): the
	// KV release closure carries the context it was acquired with, so a job that
	// hits its attempt timeout can still release the lease immediately instead
	// of waiting for the TTL.
	release, ok, err := m.kv.Lease(ctx, job.def.LeaseKey, job.def.LeaseTTL)
	if err != nil {
		if ctx.Err() != nil {
			log.Printf("maintenance: job=%s stopped: %v", job.def.Name, err)
			return
		}
		m.recordFailure(job, fmt.Errorf("acquire lease: %w", err))
		return
	}
	if !ok {
		log.Printf("maintenance: job=%s skipped=lease_held", job.def.Name)
		return
	}

	runErr := job.def.Run(attemptCtx)
	// A capability sweep that returns nil after its context expired was still
	// cut short by the per-job timeout: treat that attempt as a failure so it
	// backs off instead of being counted as a success.
	if runErr == nil && attemptCtx.Err() != nil {
		runErr = attemptCtx.Err()
	}

	// The lease TTL is the last-resort cleanup if the release itself fails.
	releaseErr := release()
	if releaseErr != nil {
		log.Printf("maintenance: job=%s lease_release_failed: %v", job.def.Name, releaseErr)
	}

	if runErr != nil {
		if ctx.Err() != nil {
			log.Printf("maintenance: job=%s stopped: %v", job.def.Name, runErr)
			return
		}
		m.recordFailure(job, runErr)
		return
	}
	m.recordSuccess(job)
}

func (m *MaintenanceRuntime) recordFailure(job *maintenanceJob, err error) {
	now := m.now()
	job.mu.Lock()
	job.failures++
	attempts := job.failures
	delay := maintenanceBackoff(job.def.BackoffBase, job.def.Interval, attempts)
	job.nextAllowed = now.Add(delay)
	job.mu.Unlock()
	log.Printf("maintenance: job=%s failed attempts=%d retry_in=%s: %v", job.def.Name, attempts, delay, err)
}

func (m *MaintenanceRuntime) recordSuccess(job *maintenanceJob) {
	job.mu.Lock()
	job.failures = 0
	job.nextAllowed = time.Time{}
	job.mu.Unlock()
}

// maintenanceBackoff is the per-instance exponential window: base * 2^(n-1),
// capped at the job interval. It is scheduler state, not cross-instance truth;
// correctness across instances is the lease's job.
func maintenanceBackoff(base, limit time.Duration, failures int) time.Duration {
	if base <= 0 || limit <= 0 {
		return 0
	}
	if failures <= 0 {
		failures = 1
	}
	delay := base
	for i := 1; i < failures; i++ {
		if delay >= limit {
			return limit
		}
		if delay > limit/2 {
			return limit
		}
		delay *= 2
	}
	if delay > limit {
		return limit
	}
	return delay
}

// newMaintenanceRuntime validates and orders the job definitions. Tests call it
// directly with narrow jobs; production goes through NewMaintenance.
func newMaintenanceRuntime(jobs []Job, deps MaintenanceDeps) (*MaintenanceRuntime, error) {
	if len(jobs) == 0 {
		return nil, maintenanceWiring("at least one maintenance job is required")
	}
	if deps.KV == nil {
		return nil, maintenanceWiring("MaintenanceDeps.KV is required: leases are shared state")
	}
	if deps.Now == nil {
		return nil, maintenanceWiring("MaintenanceDeps.Now is required")
	}
	states := make([]*maintenanceJob, 0, len(jobs))
	seen := make(map[string]bool, len(jobs))
	for _, job := range jobs {
		if err := validateMaintenanceJob(job); err != nil {
			return nil, err
		}
		if seen[job.Name] {
			return nil, maintenanceWiring(fmt.Sprintf("duplicate maintenance job name %q", job.Name))
		}
		seen[job.Name] = true
		states = append(states, &maintenanceJob{def: job})
	}
	sort.Slice(states, func(i, j int) bool { return states[i].def.Name < states[j].def.Name })
	return &MaintenanceRuntime{jobs: states, kv: deps.KV, now: deps.Now}, nil
}

func validateMaintenanceJob(job Job) error {
	switch {
	case strings.TrimSpace(job.Name) == "":
		return maintenanceWiring("maintenance job name is required")
	case job.Interval <= 0:
		return maintenanceWiring(fmt.Sprintf("maintenance job %q: Interval must be positive", job.Name))
	case job.Timeout <= 0:
		return maintenanceWiring(fmt.Sprintf("maintenance job %q: Timeout must be positive", job.Name))
	case job.Timeout > job.LeaseTTL:
		return maintenanceWiring(fmt.Sprintf("maintenance job %q: Timeout must not exceed LeaseTTL", job.Name))
	case strings.TrimSpace(job.LeaseKey) == "":
		return maintenanceWiring(fmt.Sprintf("maintenance job %q: LeaseKey is required", job.Name))
	case job.LeaseTTL <= 0:
		return maintenanceWiring(fmt.Sprintf("maintenance job %q: LeaseTTL must be positive", job.Name))
	case job.BackoffBase <= 0:
		return maintenanceWiring(fmt.Sprintf("maintenance job %q: BackoffBase must be positive", job.Name))
	case job.Run == nil:
		return maintenanceWiring(fmt.Sprintf("maintenance job %q: Run is required", job.Name))
	}
	return nil
}

func maintenanceWiring(message string) error {
	return errclass.NewError(errclass.ClassInternal, "assembly.maintenance", message)
}

func maintenanceOwner(newID func() (string, error)) (string, error) {
	if newID == nil {
		return "", maintenanceWiring("MaintenanceDeps.NewID is required")
	}
	id, err := newID()
	if err != nil {
		return "", errclass.Wrap(errclass.ClassInternal, "assembly.maintenance", "maintenance owner id generation failed", err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return "", maintenanceWiring("NewID returned an empty maintenance owner id")
	}
	return maintenanceOwnerPrefix + id, nil
}

// BillingThresholdsFromDurations turns the validated process clocks into the
// per-capability override BillingDeps.Thresholds expects. cmd/ may not import a
// capability api, so this is the composition-root seam between config and
// billing: zero durations are left unset and billing's Normalized fills the
// contract defaults.
func BillingThresholdsFromDurations(reviewStaleAfter, autoRefundCutoff time.Duration) func(string) billingapi.Thresholds {
	return func(string) billingapi.Thresholds {
		return billingapi.Thresholds{
			ReviewStaleAfter: reviewStaleAfter,
			AutoRefundCutoff: autoRefundCutoff,
		}
	}
}

// buildMaintenanceJobs freezes the ten real sweeps. Every Run closure calls
// the capability's existing public maintenance method and logs counts only; no
// business sweep logic is duplicated here.
//
// billing_notify_retry replays the durable payment-notification inbox: the
// payment capability records a retryable callback failure and this sweep
// retries the rows whose next_attempt_at is due, until the 20-attempt budget
// is exhausted. The legacy job name keeps the billing prefix for compatibility
// with the existing scheduler registration.
func buildMaintenanceJobs(graph *Slice1, deps MaintenanceDeps, owner string) []Job {
	return []Job{
		{
			Name:        "mail_sweep",
			Interval:    time.Hour,
			Timeout:     5 * time.Minute,
			LeaseKey:    maintenanceLeasePrefix + "mail_sweep",
			LeaseTTL:    6 * time.Minute,
			BackoffBase: 10 * time.Second,
			Run: func(ctx context.Context) error {
				deleted, skipped, err := graph.Mail.Sweep(ctx, deps.Now())
				if err != nil {
					return fmt.Errorf("mail sweep: %w", err)
				}
				log.Printf("maintenance: job=mail_sweep deleted=%d skipped=%t", deleted, skipped)
				return nil
			},
		},
		{
			Name:        "assets_retry_deletions",
			Interval:    15 * time.Second,
			Timeout:     30 * time.Second,
			LeaseKey:    maintenanceLeasePrefix + "assets_retry_deletions",
			LeaseTTL:    time.Minute,
			BackoffBase: 5 * time.Second,
			Run: func(ctx context.Context) error {
				retried, err := graph.Assets.RetryDeletions(ctx, owner, assets.DeletionClaimBatch)
				if err != nil {
					return fmt.Errorf("retry deletions: %w", err)
				}
				log.Printf("maintenance: job=assets_retry_deletions retried=%d", retried)
				return nil
			},
		},
		{
			// The recycle-bin retention sweep. assets.policy
			// recycle_bin_retention_days decides the cutoff (nil -> 30 days,
			// explicit 0 -> the sweep is skipped entirely); the sweep itself is
			// idempotent and defers failures to assets_retry_deletions.
			Name:        "assets_reclaim_trash",
			Interval:    time.Hour,
			Timeout:     5 * time.Minute,
			LeaseKey:    maintenanceLeasePrefix + "assets_reclaim_trash",
			LeaseTTL:    6 * time.Minute,
			BackoffBase: 30 * time.Second,
			Run: func(ctx context.Context) error {
				reclaimed, err := graph.Assets.ReclaimTrash(ctx, assets.ReclaimBatch)
				if err != nil {
					return fmt.Errorf("reclaim trash: %w", err)
				}
				log.Printf("maintenance: job=assets_reclaim_trash reclaimed=%d", reclaimed)
				return nil
			},
		},
		{
			// The unreferenced-upload retention sweep: active rows with no durable
			// reference past their retention cutoff are reclaimed by the assets
			// capability; this sweep only calls the existing public method.
			Name:        "assets_reclaim_unreferenced",
			Interval:    time.Hour,
			Timeout:     5 * time.Minute,
			LeaseKey:    maintenanceLeasePrefix + "assets_reclaim_unreferenced",
			LeaseTTL:    6 * time.Minute,
			BackoffBase: 30 * time.Second,
			Run: func(ctx context.Context) error {
				reclaimed, err := graph.Assets.ReclaimUnreferenced(ctx, assets.UnreferencedBatch)
				if err != nil {
					return fmt.Errorf("reclaim unreferenced: %w", err)
				}
				log.Printf("maintenance: job=assets_reclaim_unreferenced reclaimed=%d", reclaimed)
				return nil
			},
		},
		{
			Name:        "assets_drain_offloads",
			Interval:    30 * time.Second,
			Timeout:     time.Minute,
			LeaseKey:    maintenanceLeasePrefix + "assets_drain_offloads",
			LeaseTTL:    2 * time.Minute,
			BackoffBase: 10 * time.Second,
			Run: func(ctx context.Context) error {
				drained, err := graph.Assets.DrainOffloads(ctx, owner, assets.OffloadClaimBatch)
				if err != nil {
					return fmt.Errorf("drain offloads: %w", err)
				}
				log.Printf("maintenance: job=assets_drain_offloads drained=%d", drained)
				return nil
			},
		},
		{
			Name:        "assets_drain_migrations",
			Interval:    30 * time.Second,
			Timeout:     time.Minute,
			LeaseKey:    maintenanceLeasePrefix + "assets_drain_migrations",
			LeaseTTL:    2 * time.Minute,
			BackoffBase: 10 * time.Second,
			Run: func(ctx context.Context) error {
				drained, err := graph.Assets.DrainMigrations(ctx, owner, assets.MigrationClaimBatch)
				if err != nil {
					return fmt.Errorf("drain migrations: %w", err)
				}
				log.Printf("maintenance: job=assets_drain_migrations drained=%d", drained)
				return nil
			},
		},
		{
			Name:        "assets_backfill_probe",
			Interval:    6 * time.Hour,
			Timeout:     10 * time.Minute,
			LeaseKey:    maintenanceLeasePrefix + "assets_backfill_probe",
			LeaseTTL:    15 * time.Minute,
			BackoffBase: 30 * time.Second,
			Run: func(ctx context.Context) error {
				updated, err := graph.Assets.BackfillProbe(ctx, owner)
				if err != nil {
					return fmt.Errorf("backfill probe: %w", err)
				}
				log.Printf("maintenance: job=assets_backfill_probe updated=%d", updated)
				return nil
			},
		},
		{
			Name:        "billing_patrol",
			Interval:    15 * time.Minute,
			Timeout:     2 * time.Minute,
			LeaseKey:    maintenanceLeasePrefix + "billing_patrol",
			LeaseTTL:    3 * time.Minute,
			BackoffBase: 10 * time.Second,
			Run: func(ctx context.Context) error {
				stats, err := graph.Billing.Patrol(ctx, deps.Now())
				if err != nil {
					return fmt.Errorf("billing patrol: %w", err)
				}
				// The patrol is an alarm only: log the count and change nothing.
				log.Printf("maintenance: job=billing_patrol count=%d", stats.Count)
				return nil
			},
		},
		{
			Name:        "billing_auto_refund",
			Interval:    time.Minute,
			Timeout:     2 * time.Minute,
			LeaseKey:    maintenanceLeasePrefix + "billing_auto_refund",
			LeaseTTL:    3 * time.Minute,
			BackoffBase: 10 * time.Second,
			Run: func(ctx context.Context) error {
				scan, err := graph.Billing.ScanRefunds(ctx, deps.Now())
				if err != nil {
					return fmt.Errorf("billing auto refund scan: %w", err)
				}
				applied, failed := 0, 0
				for _, candidate := range scan.Candidates {
					if ctxErr := ctx.Err(); ctxErr != nil {
						return ctxErr
					}
					applyErr := graph.Billing.ApplyRefund(ctx, refund.Request{
						OrderID:      candidate.OrderID,
						Microcredits: candidate.Microcredits,
						ActorUserID:  autoRefundActor,
						Reason:       autoRefundReason,
						// Empty key lets billing derive "auto:<orderID>".
						IdempotencyKey: "",
					})
					if applyErr != nil {
						// One bad order must not stop the rest of the sweep;
						// billing records that order's retry backoff itself.
						failed++
						log.Printf("maintenance: job=billing_auto_refund candidate_failed: %v", applyErr)
						continue
					}
					applied++
				}
				log.Printf("maintenance: job=billing_auto_refund scanned=%d candidates=%d applied=%d failed=%d",
					scan.Scanned, len(scan.Candidates), applied, failed)
				return nil
			},
		},
		{
			Name:        "billing_close_expired",
			Interval:    time.Minute,
			Timeout:     time.Minute,
			LeaseKey:    maintenanceLeasePrefix + "billing_close_expired",
			LeaseTTL:    2 * time.Minute,
			BackoffBase: 10 * time.Second,
			Run: func(ctx context.Context) error {
				closed, err := graph.Payment.CloseExpiredOrders(ctx, deps.Now(), closeExpiredBatch)
				if err != nil {
					return fmt.Errorf("close expired orders: %w", err)
				}
				log.Printf("maintenance: job=billing_close_expired closed=%d", closed)
				return nil
			},
		},
		{
			Name:        "billing_reconcile",
			Interval:    time.Hour,
			Timeout:     5 * time.Minute,
			LeaseKey:    maintenanceLeasePrefix + "billing_reconcile",
			LeaseTTL:    6 * time.Minute,
			BackoffBase: time.Minute,
			Run: func(ctx context.Context) error {
				// Business-day boundary: yesterday in the configured timezone.
				day := deps.Now().In(deps.Location).AddDate(0, 0, -1).Format(maintenanceDateLayout)
				report, err := graph.Payment.Reconcile(ctx, day)
				if err != nil {
					return fmt.Errorf("billing reconcile %s: %w", day, err)
				}
				log.Printf("maintenance: job=billing_reconcile day=%s checked=%d mismatched=%d items=%d",
					report.Day, report.Checked, report.Mismatched, len(report.Items))
				return nil
			},
		},
		{
			Name:        "billing_notify_retry",
			Interval:    15 * time.Second,
			Timeout:     30 * time.Second,
			LeaseKey:    maintenanceLeasePrefix + "billing_notify_retry",
			LeaseTTL:    time.Minute,
			BackoffBase: 5 * time.Second,
			Run: func(ctx context.Context) error {
				processed, err := graph.Payment.RetryPaymentNotifications(ctx, deps.Now(), notifyRetryBatch)
				if err != nil {
					return fmt.Errorf("billing notify retry: %w", err)
				}
				log.Printf("maintenance: job=billing_notify_retry processed=%d", processed)
				return nil
			},
		},
	}
}
