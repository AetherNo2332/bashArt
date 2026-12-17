package deletion

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

type fakeRows struct {
	mu        sync.Mutex
	resources map[string]api.Resource
	deleted   []string
	deleteErr error
	readErr   error
	// sealReferenced simulates a binding acquired between arbitrate and the
	// atomic delete seal.
	sealReferenced map[string]bool
}

func (f *fakeRows) Resource(_ context.Context, userID, resourceID string) (api.Resource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readErr != nil {
		return api.Resource{}, f.readErr
	}
	row, ok := f.resources[resourceID]
	if !ok || row.UserID != userID {
		return api.Resource{}, api.ErrNotFound
	}
	return row, nil
}

func (f *fakeRows) DeleteResourceRow(_ context.Context, resourceID string) error {
	return f.DeleteResourceRowThen(context.Background(), resourceID, nil)
}

func (f *fakeRows) DeleteResourceRowThen(_ context.Context, resourceID string, then func(tx.Tx) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleteErr != nil {
		return f.deleteErr
	}
	if _, ok := f.resources[resourceID]; !ok {
		// A missing row is a no-op: no callback, no audit row.
		return nil
	}
	if then != nil {
		if err := then(fakeTx{}); err != nil {
			// Callback failure rolls the in-memory "transaction" back.
			return err
		}
	}
	delete(f.resources, resourceID)
	f.deleted = append(f.deleted, resourceID)
	return nil
}

func (f *fakeRows) SealResourceForDelete(_ context.Context, userID, resourceID string, _ time.Time) (bool, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.resources[resourceID]
	if !ok || row.UserID != userID {
		return false, false, nil
	}
	if f.sealReferenced[resourceID] {
		return false, true, nil
	}
	return true, false, nil
}

// fakeTx is the non-nil transaction token the rows fake hands the audit hook.
type fakeTx struct{}

func (fakeTx) Exec(context.Context, string, ...any) (int64, error) { return 0, nil }
func (fakeTx) Query(context.Context, string, ...any) (tx.Rows, error) {
	return nil, errors.New("deletion fake: no query expected")
}

// fakeAudit is the zero-IO audit sink: it records entries and can fail the next
// append so the rollback path is exercised.
type fakeAudit struct {
	mu       sync.Mutex
	entries  []auditmodel.Entry
	failNext error
}

func (a *fakeAudit) AppendTx(_ context.Context, txn tx.Tx, entry auditmodel.Entry) error {
	if txn == nil {
		return errors.New("deletion fake: AppendTx requires an open transaction")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.failNext != nil {
		err := a.failNext
		a.failNext = nil
		return err
	}
	a.entries = append(a.entries, entry)
	return nil
}

func (a *fakeAudit) Entries() []auditmodel.Entry {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]auditmodel.Entry, len(a.entries))
	copy(out, a.entries)
	return out
}

type fakeObjects struct {
	mu      sync.Mutex
	deleted []string
	err     error
}

func (f *fakeObjects) Delete(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.deleted = append(f.deleted, key)
	return nil
}

type fakeJobs struct {
	mu       sync.Mutex
	failed   []api.DeletionJob
	done     []string
	claimed  []api.DeletionJob
	claimErr error
	failErr  error
}

func (f *fakeJobs) FailDeletionJob(_ context.Context, job api.DeletionJob) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failErr != nil {
		return f.failErr
	}
	f.failed = append(f.failed, job)
	return nil
}

func (f *fakeJobs) DoneDeletionJob(_ context.Context, resourceID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.done = append(f.done, resourceID)
	return nil
}

func (f *fakeJobs) ClaimDeletionJobs(_ context.Context, _ string, _ time.Time, limit int, _ time.Duration) ([]api.DeletionJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.claimErr != nil {
		return nil, f.claimErr
	}
	if len(f.claimed) > limit {
		return f.claimed[:limit], nil
	}
	return f.claimed, nil
}

type fakeRefs struct {
	referenced map[string]bool
	err        error
}

func (f *fakeRefs) Referenced(_ context.Context, resourceID string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.referenced[resourceID], nil
}

type harness struct {
	rows    *fakeRows
	objects *fakeObjects
	jobs    *fakeJobs
	refs    *fakeRefs
	audit   *fakeAudit
	now     time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	return &harness{
		rows: &fakeRows{resources: map[string]api.Resource{
			"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1"},
			"r2": {ID: "r2", UserID: "u1", ObjectKey: "objects/u1/r2"},
		}},
		objects: &fakeObjects{},
		jobs:    &fakeJobs{},
		refs:    &fakeRefs{referenced: map[string]bool{}},
		audit:   &fakeAudit{},
		now:     now,
	}
}

func (h *harness) deletion(t *testing.T) *T {
	t.Helper()
	var seq int
	var mu sync.Mutex
	inner, err := New(Deps{
		Refs:    h.refs,
		Rows:    h.rows,
		Objects: h.objects,
		Jobs:    h.jobs,
		Audit:   h.audit,
		Now:     func() time.Time { return h.now },
		NewID: func() (string, error) {
			mu.Lock()
			defer mu.Unlock()
			seq++
			return "job-" + string(rune('0'+seq)), nil
		},
		Batch:       32,
		Lease:       2 * time.Minute,
		BackoffUnit: 15 * time.Second,
		MaxShift:    8,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner
}

func TestNew_RequiresEveryPort(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
}

// Hard behaviour 3: a referenced resource is never deleted, and the physical
// delete is not even attempted. The reference only excludes that resource from
// the batch (Result.Referenced); it is not an error of the call.
func TestDelete_RefusesReferencedResourceAndNeverTouchesStorage(t *testing.T) {
	h := newHarness(t)
	h.refs.referenced["r1"] = true
	inner := h.deletion(t)
	result, err := inner.Delete(context.Background(), "u1", []string{"r1"})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(result.Deleted) != 0 || len(result.Failed) != 0 {
		t.Fatalf("result = %+v, want nothing deleted or failed", result)
	}
	if len(result.Referenced) != 1 || result.Referenced[0] != "r1" {
		t.Fatalf("referenced = %v, want r1", result.Referenced)
	}
	if len(h.objects.deleted) != 0 {
		t.Fatalf("physical delete attempted: %v", h.objects.deleted)
	}
	if len(h.rows.deleted) != 0 {
		t.Fatalf("db row deleted: %v", h.rows.deleted)
	}
	if len(h.jobs.failed) != 0 || len(h.jobs.done) != 0 {
		t.Fatalf("outbox touched: failed=%v done=%v", h.jobs.failed, h.jobs.done)
	}
}

// A binding acquired after the arbitrate read makes the atomic delete seal
// report referenced: the object is never touched and the resource row stays.
func TestDelete_SealReferencedRaceSkipsObjectAndRow(t *testing.T) {
	h := newHarness(t)
	h.rows.sealReferenced = map[string]bool{"r1": true}
	inner := h.deletion(t)
	result, err := inner.Delete(context.Background(), "u1", []string{"r1"})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(result.Deleted) != 0 || len(result.Referenced) != 1 || result.Referenced[0] != "r1" {
		t.Fatalf("result = %+v, want referenced r1 only", result)
	}
	if len(h.objects.deleted) != 0 {
		t.Fatalf("objects deleted = %v, want none", h.objects.deleted)
	}
	if _, ok := h.rows.resources["r1"]; !ok {
		t.Fatal("sealed-referenced resource row disappeared")
	}
}

// Old purge semantics: only the shared (referenced) resources are excluded
// from the delete set; the rest of the batch still proceeds.
func TestDelete_ExcludesOnlySharedResourcesAndDeletesTheRest(t *testing.T) {
	h := newHarness(t)
	h.refs.referenced["r1"] = true
	inner := h.deletion(t)
	result, err := inner.Delete(context.Background(), "u1", []string{"r1", "r2"})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(result.Deleted) != 1 || result.Deleted[0] != "r2" {
		t.Fatalf("deleted = %v, want [r2]", result.Deleted)
	}
	if len(result.Referenced) != 1 || result.Referenced[0] != "r1" {
		t.Fatalf("referenced = %v, want [r1]", result.Referenced)
	}
	if len(result.Failed) != 0 {
		t.Fatalf("failed = %v", result.Failed)
	}
	if _, ok := h.rows.resources["r1"]; !ok {
		t.Fatal("shared resource row was deleted")
	}
	if _, ok := h.rows.resources["r2"]; ok {
		t.Fatal("unreferenced resource row survived")
	}
	if len(h.objects.deleted) != 1 || h.objects.deleted[0] != "objects/u1/r2" {
		t.Fatalf("physical deletes = %v, want only r2", h.objects.deleted)
	}
	if len(h.jobs.done) != 1 || h.jobs.done[0] != "r2" {
		t.Fatalf("done jobs = %v", h.jobs.done)
	}
}

// Without knowing whether a resource is referenced nothing may be deleted: a
// reference-check error fails the whole call closed before any object is touched.
func TestDelete_FailsClosedWhenTheReferenceCheckErrors(t *testing.T) {
	h := newHarness(t)
	h.refs.err = errors.New("reference index down")
	inner := h.deletion(t)
	if _, err := inner.Delete(context.Background(), "u1", []string{"r1", "r2"}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("want ErrStoreUnavailable, got %v", err)
	}
	if len(h.objects.deleted) != 0 || len(h.rows.deleted) != 0 || len(h.jobs.failed) != 0 {
		t.Fatalf("deletion proceeded without a reference verdict: objects=%v rows=%v jobs=%v",
			h.objects.deleted, h.rows.deleted, h.jobs.failed)
	}
}

// Hard behaviour 2: a failed physical delete keeps the row and records a failed
// outbox job with attempts=1 and the 15 s backoff.
func TestDelete_KeepsRowAndWritesFailedJobWhenPhysicalDeleteFails(t *testing.T) {
	h := newHarness(t)
	h.objects.err = errors.New("oss unreachable")
	inner := h.deletion(t)
	result, err := inner.Delete(context.Background(), "u1", []string{"r1"})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(result.Failed) != 1 || result.Failed[0] != "r1" {
		t.Fatalf("result = %+v", result)
	}
	if _, ok := h.rows.resources["r1"]; !ok {
		t.Fatal("db row removed although the physical delete failed")
	}
	if len(h.jobs.failed) != 1 {
		t.Fatalf("failed jobs = %d", len(h.jobs.failed))
	}
	job := h.jobs.failed[0]
	if job.ResourceID != "r1" || job.ObjectKey != "objects/u1/r1" {
		t.Fatalf("job = %+v", job)
	}
	if job.Attempts != 1 || job.Status != "failed" {
		t.Fatalf("job attempts/status = %d/%q", job.Attempts, job.Status)
	}
	if want := h.now.Add(15 * time.Second); !job.NextAttemptAt.Equal(want) {
		t.Fatalf("next attempt = %v, want %v", job.NextAttemptAt, want)
	}
	if len(h.jobs.done) != 0 {
		t.Fatalf("job marked done on failure: %v", h.jobs.done)
	}
}

func TestDelete_ClearsRowAndMarksJobDoneOnSuccess(t *testing.T) {
	h := newHarness(t)
	inner := h.deletion(t)
	result, err := inner.Delete(context.Background(), "u1", []string{"r1", "r2"})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(result.Deleted) != 2 {
		t.Fatalf("deleted = %v", result.Deleted)
	}
	if len(h.objects.deleted) != 2 {
		t.Fatalf("physical deletes = %v", h.objects.deleted)
	}
	if len(h.rows.resources) != 0 {
		t.Fatalf("rows left: %v", h.rows.resources)
	}
	if len(h.jobs.done) != 2 {
		t.Fatalf("done jobs = %v", h.jobs.done)
	}
	if len(h.jobs.failed) != 0 {
		t.Fatalf("failed jobs = %v", h.jobs.failed)
	}
}

func TestDelete_IsIdempotentForUnknownResources(t *testing.T) {
	h := newHarness(t)
	inner := h.deletion(t)
	result, err := inner.Delete(context.Background(), "u1", []string{"missing", "missing"})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(result.Deleted) != 0 || len(result.Failed) != 0 {
		t.Fatalf("result = %+v", result)
	}
	if len(h.objects.deleted) != 0 {
		t.Fatalf("physical delete attempted for an unknown row")
	}
}

func TestDelete_RejectsForeignOwnerAsNotFound(t *testing.T) {
	h := newHarness(t)
	inner := h.deletion(t)
	result, err := inner.Delete(context.Background(), "intruder", []string{"r1"})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(result.Deleted) != 0 {
		t.Fatalf("foreign resource deleted: %+v", result)
	}
}

func TestRetryDue_BacksOffAndThenSucceeds(t *testing.T) {
	h := newHarness(t)
	inner := h.deletion(t)
	// First sweep: the object store is still down, the job moves to attempts=2.
	h.jobs.claimed = []api.DeletionJob{{ID: "j1", ResourceID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1", Status: "failed", Attempts: 1}}
	h.objects.err = errors.New("oss unreachable")
	if n, err := inner.RetryDue(context.Background(), "owner-a", 10); err != nil || n != 0 {
		t.Fatalf("retry = %d, %v", n, err)
	}
	if len(h.jobs.failed) != 1 {
		t.Fatalf("failed = %v", h.jobs.failed)
	}
	if h.jobs.failed[0].Attempts != 2 {
		t.Fatalf("attempts = %d", h.jobs.failed[0].Attempts)
	}
	if want := h.now.Add(30 * time.Second); !h.jobs.failed[0].NextAttemptAt.Equal(want) {
		t.Fatalf("backoff = %v, want %v", h.jobs.failed[0].NextAttemptAt, want)
	}

	// Second sweep: storage recovered, the row and the job both finish.
	h.objects.err = nil
	h.jobs.claimed = []api.DeletionJob{{ID: "j1", ResourceID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1", Status: "failed", Attempts: 2}}
	n, err := inner.RetryDue(context.Background(), "owner-b", 10)
	if err != nil || n != 1 {
		t.Fatalf("retry = %d, %v", n, err)
	}
	if _, ok := h.rows.resources["r1"]; ok {
		t.Fatal("row survived a successful retry")
	}
	if len(h.jobs.done) != 1 {
		t.Fatalf("done = %v", h.jobs.done)
	}
}

func TestRetryDue_RequiresLeaseOwner(t *testing.T) {
	h := newHarness(t)
	inner := h.deletion(t)
	if _, err := inner.RetryDue(context.Background(), "", 10); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

// A resource that became referenced after the first delete attempt must not be
// deleted by the retry sweep: references are arbitrated again, the job stays
// failed with backoff and neither the object nor the row is touched.
func TestRetryDue_DoesNotDeleteAResourceThatBecameReferenced(t *testing.T) {
	h := newHarness(t)
	h.refs.referenced["r1"] = true
	inner := h.deletion(t)
	h.jobs.claimed = []api.DeletionJob{{ID: "j1", ResourceID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1", Status: "failed", Attempts: 1}}
	n, err := inner.RetryDue(context.Background(), "owner-a", 10)
	if err != nil || n != 0 {
		t.Fatalf("retry = %d, %v; want 0 retried", n, err)
	}
	if len(h.objects.deleted) != 0 {
		t.Fatalf("physical delete attempted on a referenced resource: %v", h.objects.deleted)
	}
	if _, ok := h.rows.resources["r1"]; !ok {
		t.Fatal("referenced resource row was removed by the retry")
	}
	if len(h.jobs.failed) != 1 || h.jobs.failed[0].Attempts != 2 || !strings.Contains(h.jobs.failed[0].LastError, "referenced") {
		t.Fatalf("failed jobs = %+v", h.jobs.failed)
	}
}

// When the reference check itself errors the retry fails closed too.
func TestRetryDue_FailsClosedWhenTheReferenceCheckErrors(t *testing.T) {
	h := newHarness(t)
	h.refs.err = errors.New("reference index down")
	inner := h.deletion(t)
	h.jobs.claimed = []api.DeletionJob{{ID: "j1", ResourceID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1", Status: "failed", Attempts: 1}}
	if n, err := inner.RetryDue(context.Background(), "owner-a", 10); err != nil || n != 0 {
		t.Fatalf("retry = %d, %v; want 0", n, err)
	}
	if len(h.objects.deleted) != 0 || len(h.rows.deleted) != 0 {
		t.Fatalf("deletion proceeded without a reference verdict: objects=%v rows=%v", h.objects.deleted, h.rows.deleted)
	}
	if len(h.jobs.failed) != 1 {
		t.Fatalf("failed jobs = %+v", h.jobs.failed)
	}
}

// TestDeleteResources_WritesAuditInSameTx: every resource row that is actually
// deleted writes exactly one audit entry (actor, target, metadata, a fresh
// request id); a referenced resource, an unknown id and a row that was already
// gone write none.
func TestDeleteResources_WritesAuditInSameTx(t *testing.T) {
	h := newHarness(t)
	r1 := h.rows.resources["r1"]
	r1.StoredBytes = 42
	h.rows.resources["r1"] = r1
	inner := h.deletion(t)
	ctx := context.Background()

	result, err := inner.Delete(ctx, "u1", []string{"r1", "missing"})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(result.Deleted) != 1 || result.Deleted[0] != "r1" {
		t.Fatalf("result = %+v", result)
	}
	entries := h.audit.Entries()
	if len(entries) != 1 {
		t.Fatalf("audit entries = %d, want exactly 1", len(entries))
	}
	entry := entries[0]
	if entry.ActorUserID != "u1" || entry.Action != "assets.resource_delete" ||
		entry.TargetType != "asset_resource" || entry.TargetID != "r1" {
		t.Fatalf("audit identity = %+v", entry)
	}
	if entry.Summary != "delete resource r1" || entry.Reason != "" {
		t.Fatalf("audit text = %q / %q", entry.Summary, entry.Reason)
	}
	if entry.RequestID == "" || entry.RequestID != entry.TraceID {
		t.Fatalf("correlation ids = %q / %q", entry.RequestID, entry.TraceID)
	}
	if entry.Metadata["resource_id"] != "r1" || entry.Metadata["size_bytes"] != "42" || len(entry.Metadata) != 2 {
		t.Fatalf("audit metadata = %v", entry.Metadata)
	}
	for _, banned := range []string{"objects/u1/r1"} {
		if strings.Contains(entry.Summary, banned) {
			t.Fatalf("audit summary leaked the object key")
		}
		for _, value := range entry.Metadata {
			if strings.Contains(value, banned) {
				t.Fatalf("audit metadata leaked the object key: %v", entry.Metadata)
			}
		}
	}

	// A referenced resource (never deleted) writes no audit entry.
	h.refs.referenced["r2"] = true
	if _, err := inner.Delete(ctx, "u1", []string{"r2"}); err != nil {
		t.Fatalf("delete referenced: %v", err)
	}
	if got := len(h.audit.Entries()); got != 1 {
		t.Fatalf("referenced delete appended audit: entries=%d, want 1", got)
	}
}

// TestDeleteResources_AuditFailureKeepsResourceRow: a failing audit callback
// rolls the row deletion back. The object is already physically gone, so the
// resource is reported Failed and a failed job is recorded; the retry then
// deletes the row and writes the audit entry exactly once.
func TestDeleteResources_AuditFailureKeepsResourceRow(t *testing.T) {
	h := newHarness(t)
	r1 := h.rows.resources["r1"]
	r1.StoredBytes = 42
	h.rows.resources["r1"] = r1
	h.audit.failNext = errors.New("audit store down")
	inner := h.deletion(t)
	ctx := context.Background()

	result, err := inner.Delete(ctx, "u1", []string{"r1"})
	if err != nil {
		t.Fatalf("delete returned a top-level error: %v", err)
	}
	if len(result.Deleted) != 0 || len(result.Failed) != 1 || result.Failed[0] != "r1" {
		t.Fatalf("result = %+v, want r1 failed and not deleted", result)
	}
	if _, ok := h.rows.resources["r1"]; !ok {
		t.Fatal("audit failure deleted the resource row")
	}
	if len(h.rows.deleted) != 0 {
		t.Fatalf("row delete was not rolled back: %v", h.rows.deleted)
	}
	if len(h.jobs.failed) != 1 {
		t.Fatalf("failed jobs = %+v, want 1 retry job", h.jobs.failed)
	}
	if got := len(h.audit.Entries()); got != 0 {
		t.Fatalf("audit entries = %d, want 0", got)
	}

	// The recorded failed job retries: the row delete and its audit now commit.
	h.jobs.claimed = append([]api.DeletionJob(nil), h.jobs.failed...)
	h.jobs.failed = nil
	retried, err := inner.RetryDue(ctx, "owner-a", 10)
	if err != nil || retried != 1 {
		t.Fatalf("retry = %d, %v; want 1", retried, err)
	}
	if _, ok := h.rows.resources["r1"]; ok {
		t.Fatal("retry did not delete the row")
	}
	entries := h.audit.Entries()
	if len(entries) != 1 || entries[0].TargetID != "r1" || entries[0].ActorUserID != "u1" {
		t.Fatalf("retry audit = %+v, want one entry for r1 by u1", entries)
	}
	if entries[0].Metadata["resource_id"] != "r1" {
		t.Fatalf("retry audit metadata = %v", entries[0].Metadata)
	}
	if len(h.rows.deleted) != 1 || len(h.jobs.done) != 1 {
		t.Fatalf("retry side effects: deleted=%v done=%v", h.rows.deleted, h.jobs.done)
	}
}

// TestRetryDue_WritesNoSecondAuditWhenRowAlreadyGone: the retried job's object
// delete succeeds but its row is already absent. The store no-ops without
// calling the audit callback, so no ghost audit row is written.
func TestRetryDue_WritesNoSecondAuditWhenRowAlreadyGone(t *testing.T) {
	h := newHarness(t)
	delete(h.rows.resources, "r1") // the row was already removed by another deleter
	inner := h.deletion(t)
	h.jobs.claimed = []api.DeletionJob{{ID: "j1", ResourceID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1", Status: "failed", Attempts: 1}}

	if n, err := inner.RetryDue(context.Background(), "owner-a", 10); err != nil || n != 1 {
		t.Fatalf("retry = %d, %v; want 1", n, err)
	}
	if got := len(h.audit.Entries()); got != 0 {
		t.Fatalf("retry of an already-gone row appended %d audit entries, want 0", got)
	}
	if len(h.rows.deleted) != 0 {
		t.Fatalf("row delete ran for an absent row: %v", h.rows.deleted)
	}
	if len(h.jobs.done) != 1 {
		t.Fatalf("done jobs = %v, want the retry marked done", h.jobs.done)
	}
}

// TestRetryDue_WritesAuditForTheFinalDeletion: when the retry actually removes
// the row, the audit entry is written inside that same delete call and records
// the job's owner as actor.
func TestRetryDue_WritesAuditForTheFinalDeletion(t *testing.T) {
	h := newHarness(t)
	inner := h.deletion(t)
	h.jobs.claimed = []api.DeletionJob{{ID: "j1", ResourceID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1", Status: "failed", Attempts: 1}}

	if n, err := inner.RetryDue(context.Background(), "owner-a", 10); err != nil || n != 1 {
		t.Fatalf("retry = %d, %v; want 1", n, err)
	}
	entries := h.audit.Entries()
	if len(entries) != 1 {
		t.Fatalf("retry audit entries = %d, want 1", len(entries))
	}
	if entries[0].ActorUserID != "u1" || entries[0].TargetID != "r1" || entries[0].Action != "assets.resource_delete" {
		t.Fatalf("retry audit entry = %+v", entries[0])
	}
	if _, ok := entries[0].Metadata["size_bytes"]; ok {
		t.Fatalf("retry entry should carry resource_id only, got %v", entries[0].Metadata)
	}
	if entries[0].Metadata["resource_id"] != "r1" {
		t.Fatalf("retry audit metadata = %v", entries[0].Metadata)
	}
}
