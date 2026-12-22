package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/migrate"
)

func seedMigrationResource(ctx context.Context, t *testing.T, fx *sqliteFixture, id, provider, bucket, storageLocID string) api.Resource {
	t.Helper()
	res := api.Resource{
		ID: id, UserID: "u1", Kind: "file", ObjectKey: "k-" + id,
		StoredBytes: 3, SizeBytes: 3, Provider: provider, Bucket: bucket,
		StorageLocID: storageLocID, Status: api.ResourceStatusReady,
	}
	if err := fx.store.CommitResource(ctx, res, fx.fake.Now()); err != nil {
		t.Fatalf("commit resource %s: %v", id, err)
	}
	return res
}

func TestMigrationJobInsertClaimSucceedSwitchesBinding(t *testing.T) {
	t.Parallel()
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	seedMigrationResource(ctx, t, fx, "r1", "oss", "b1", "loc-a")

	now := fx.fake.Now()
	job := migrate.Job{
		ID: "j1", ResourceID: "r1", UserID: "u1",
		SourceLocationID: "loc-a", TargetLocationID: "loc-b", SourceObjectKey: "k-r1",
		Status: "pending", NextAttemptAt: now,
	}
	inserted, err := fx.store.InsertMigrationJob(ctx, job)
	if err != nil {
		t.Fatalf("insert job: %v", err)
	}
	if !inserted {
		t.Fatalf("inserted = false, want true")
	}

	claimed, err := fx.store.ClaimMigrationJobs(ctx, "w1", now, 10, 2*time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if len(claimed) != 1 || claimed[0].LeaseOwner != "w1" {
		t.Fatalf("claimed = %+v, want one w1 job", claimed)
	}

	target := api.LocationSnapshot{LocationID: "loc-b", Provider: "oss2", Bucket: "b2", PublicBaseURL: "https://cdn/b2"}
	switched, err := fx.store.SucceedMigrationJob(ctx, claimed[0], target, now)
	if err != nil {
		t.Fatalf("succeed: %v", err)
	}
	if !switched {
		t.Fatalf("switched = false, want true")
	}

	res, err := fx.store.ResourceByID(ctx, "r1")
	if err != nil {
		t.Fatalf("read resource: %v", err)
	}
	if res.StorageLocID != "loc-b" || res.Provider != "oss2" || res.Bucket != "b2" || res.PublicURL != "https://cdn/b2" {
		t.Fatalf("binding = %+v, want loc-b/oss2/b2/https://cdn/b2", res)
	}

	page, err := fx.store.ListMigrationJobs(ctx, migrate.Filter{TargetLocationID: "loc-b"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if page.Total != 1 || page.Items[0].Status != "succeeded" || page.Items[0].CompletedAt.IsZero() {
		t.Fatalf("page = %+v, want one succeeded job", page)
	}
}

func TestMigrationJobClaimMutexAndLeaseExpiry(t *testing.T) {
	t.Parallel()
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	seedMigrationResource(ctx, t, fx, "r1", "oss", "b1", "loc-a")

	now := fx.fake.Now()
	job := migrate.Job{
		ID: "j1", ResourceID: "r1", UserID: "u1",
		SourceLocationID: "loc-a", TargetLocationID: "loc-b", SourceObjectKey: "k-r1",
		Status: "pending", NextAttemptAt: now,
	}
	if _, err := fx.store.InsertMigrationJob(ctx, job); err != nil {
		t.Fatalf("insert job: %v", err)
	}

	first, err := fx.store.ClaimMigrationJobs(ctx, "w1", now, 10, 2*time.Minute)
	if err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if len(first) != 1 {
		t.Fatalf("first claim = %d, want 1", len(first))
	}

	// Lease active: second owner cannot claim.
	second, err := fx.store.ClaimMigrationJobs(ctx, "w2", now, 10, 2*time.Minute)
	if err != nil {
		t.Fatalf("second claim: %v", err)
	}
	if len(second) != 0 {
		t.Fatalf("second claim = %d, want 0 (mutex)", len(second))
	}

	// Lease expired: w2 reclaims.
	fx.advance(3 * time.Minute)
	reclaim, err := fx.store.ClaimMigrationJobs(ctx, "w2", fx.fake.Now(), 10, 2*time.Minute)
	if err != nil {
		t.Fatalf("reclaim claim: %v", err)
	}
	if len(reclaim) != 1 || reclaim[0].LeaseOwner != "w2" {
		t.Fatalf("reclaim = %+v, want one w2 job", reclaim)
	}
}

func TestMigrationJobFinishRetryAndTerminal(t *testing.T) {
	t.Parallel()
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	seedMigrationResource(ctx, t, fx, "r1", "oss", "b1", "loc-a")

	now := fx.fake.Now()
	job := migrate.Job{
		ID: "j1", ResourceID: "r1", UserID: "u1",
		SourceLocationID: "loc-a", TargetLocationID: "loc-b", SourceObjectKey: "k-r1",
		Status: "pending", NextAttemptAt: now,
	}
	if _, err := fx.store.InsertMigrationJob(ctx, job); err != nil {
		t.Fatalf("insert job: %v", err)
	}
	claimed, err := fx.store.ClaimMigrationJobs(ctx, "w1", now, 10, 2*time.Minute)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim: %v len=%d", err, len(claimed))
	}

	// First failure: retryable pending with backoff.
	next := now.Add(15 * time.Second)
	if err := fx.store.FinishMigrationJob(ctx, "j1", "pending", "boom", "object_store_failed", 1, next, time.Time{}); err != nil {
		t.Fatalf("finish retryable: %v", err)
	}
	page, err := fx.store.ListMigrationJobs(ctx, migrate.Filter{ResourceID: "r1"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if page.Items[0].Status != "pending" || page.Items[0].Attempts != 1 || !page.Items[0].CompletedAt.IsZero() {
		t.Fatalf("retryable row = %+v", page.Items[0])
	}

	// Second failure: terminal failed.
	if err := fx.store.FinishMigrationJob(ctx, "j1", "failed", "boom", "object_store_failed", 2, now, now); err != nil {
		t.Fatalf("finish terminal: %v", err)
	}
	page, err = fx.store.ListMigrationJobs(ctx, migrate.Filter{ResourceID: "r1"})
	if err != nil {
		t.Fatalf("list terminal: %v", err)
	}
	if page.Items[0].Status != "failed" || page.Items[0].Attempts != 2 || page.Items[0].CompletedAt.IsZero() {
		t.Fatalf("terminal row = %+v", page.Items[0])
	}
}

func TestMigrationJobGetAndResetFailedJob(t *testing.T) {
	t.Parallel()
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	seedMigrationResource(ctx, t, fx, "r1", "oss", "b1", "loc-a")

	now := fx.fake.Now()
	job := migrate.Job{
		ID: "j1", ResourceID: "r1", UserID: "u1",
		SourceLocationID: "loc-a", TargetLocationID: "loc-b", SourceObjectKey: "k-r1",
		Status: "pending", NextAttemptAt: now,
	}
	if _, err := fx.store.InsertMigrationJob(ctx, job); err != nil {
		t.Fatalf("insert job: %v", err)
	}
	claimed, err := fx.store.ClaimMigrationJobs(ctx, "w1", now, 10, 2*time.Minute)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim: %v len=%d", err, len(claimed))
	}
	if err := fx.store.FinishMigrationJob(ctx, "j1", "failed", "boom", "object_store_failed", 2, now, now); err != nil {
		t.Fatalf("finish terminal: %v", err)
	}

	got, err := fx.store.GetMigrationJob(ctx, "j1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Status != "failed" || got.Attempts != 2 || got.LastError != "boom" {
		t.Fatalf("get row = %+v", got)
	}
	if _, err := fx.store.GetMigrationJob(ctx, "missing"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("get missing = %v, want ErrNotFound", err)
	}

	next := now.Add(15 * time.Second)
	if err := fx.store.ResetMigrationJob(ctx, "j1", next); err != nil {
		t.Fatalf("reset: %v", err)
	}
	got, err = fx.store.GetMigrationJob(ctx, "j1")
	if err != nil {
		t.Fatalf("get after reset: %v", err)
	}
	if got.Status != "pending" || got.Attempts != 0 || got.LastError != "" ||
		got.LeaseOwner != "" || !got.CompletedAt.IsZero() || !got.NextAttemptAt.Equal(next) {
		t.Fatalf("reset row = %+v", got)
	}

	// The reset guard only rewrites a terminal failed row; a pending row is left
	// untouched and reported as NotFound.
	if err := fx.store.ResetMigrationJob(ctx, "j1", next); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("reset pending = %v, want ErrNotFound", err)
	}
}

func TestMigrationJobListFilterAndPagination(t *testing.T) {
	t.Parallel()
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	seedMigrationResource(ctx, t, fx, "r1", "oss", "b1", "loc-a")
	seedMigrationResource(ctx, t, fx, "r2", "oss", "b1", "loc-a")

	now := fx.fake.Now()
	jobs := []migrate.Job{
		{ID: "j1", ResourceID: "r1", UserID: "u1", SourceLocationID: "loc-a", TargetLocationID: "loc-b", SourceObjectKey: "k-r1", Status: "pending", NextAttemptAt: now},
		{ID: "j2", ResourceID: "r2", UserID: "u1", SourceLocationID: "loc-a", TargetLocationID: "loc-c", SourceObjectKey: "k-r2", Status: "succeeded", NextAttemptAt: now, CompletedAt: now},
	}
	for _, job := range jobs {
		if _, err := fx.store.InsertMigrationJob(ctx, job); err != nil {
			t.Fatalf("insert job %s: %v", job.ID, err)
		}
	}

	byTarget, err := fx.store.ListMigrationJobs(ctx, migrate.Filter{TargetLocationID: "loc-b"})
	if err != nil {
		t.Fatalf("list by target: %v", err)
	}
	if byTarget.Total != 1 || byTarget.Items[0].ID != "j1" {
		t.Fatalf("by target = %+v", byTarget)
	}

	byStatus, err := fx.store.ListMigrationJobs(ctx, migrate.Filter{Status: "succeeded"})
	if err != nil {
		t.Fatalf("list by status: %v", err)
	}
	if byStatus.Total != 1 || byStatus.Items[0].ID != "j2" {
		t.Fatalf("by status = %+v", byStatus)
	}

	page, err := fx.store.ListMigrationJobs(ctx, migrate.Filter{Page: 1, PageSize: 1})
	if err != nil {
		t.Fatalf("list page: %v", err)
	}
	if page.Total != 2 || len(page.Items) != 1 {
		t.Fatalf("page = total %d items %d, want 2/1", page.Total, len(page.Items))
	}
}

func TestMigrationJobInsertIdempotent(t *testing.T) {
	t.Parallel()
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	seedMigrationResource(ctx, t, fx, "r1", "oss", "b1", "loc-a")

	now := fx.fake.Now()
	job := migrate.Job{
		ID: "j1", ResourceID: "r1", UserID: "u1",
		SourceLocationID: "loc-a", TargetLocationID: "loc-b", SourceObjectKey: "k-r1",
		Status: "pending", NextAttemptAt: now,
	}
	first, err := fx.store.InsertMigrationJob(ctx, job)
	if err != nil {
		t.Fatalf("first insert: %v", err)
	}
	second, err := fx.store.InsertMigrationJob(ctx, job)
	if err != nil {
		t.Fatalf("second insert: %v", err)
	}
	if !first || second {
		t.Fatalf("first/second inserted = %v/%v, want true/false", first, second)
	}

	page, err := fx.store.ListMigrationJobs(ctx, migrate.Filter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if page.Total != 1 {
		t.Fatalf("total = %d, want 1 (no duplicate)", page.Total)
	}
}

func TestListResourcesForMigrationExcludesTargetBoundAndSealed(t *testing.T) {
	t.Parallel()
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	// r1: unbound legacy, candidate for loc-b.
	seedMigrationResource(ctx, t, fx, "r1", "oss", "b1", "")
	// r2: already bound to the target, excluded.
	seedMigrationResource(ctx, t, fx, "r2", "oss2", "b2", "loc-b")
	// r3: sealed for deletion, excluded.
	seedMigrationResource(ctx, t, fx, "r3", "oss", "b1", "loc-a")
	if _, err := fx.db.ExecContext(ctx, "UPDATE resources SET delete_sealed_at = ? WHERE id = ?", fx.fake.Now().Format("2006-01-02 15:04:05.000"), "r3"); err != nil {
		t.Fatalf("seal r3: %v", err)
	}
	// r4: bound to another location, candidate.
	seedMigrationResource(ctx, t, fx, "r4", "oss", "b1", "loc-a")

	candidates, err := fx.store.ListResourcesForMigration(ctx, "loc-b", 10)
	if err != nil {
		t.Fatalf("list candidates: %v", err)
	}
	ids := map[string]bool{}
	for _, res := range candidates {
		ids[res.ID] = true
	}
	if !ids["r1"] || !ids["r4"] {
		t.Fatalf("candidates = %v, want r1 and r4", ids)
	}
	if ids["r2"] || ids["r3"] {
		t.Fatalf("candidates = %v, r2/r3 must be excluded", ids)
	}
}
