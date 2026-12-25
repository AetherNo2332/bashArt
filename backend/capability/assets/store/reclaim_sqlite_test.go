package store_test

// Recycle-bin retention sweep over the real Module and the real SQLite store:
// the cutoff filter (inclusive boundary), the policy caliber (default 30 days,
// negative falls back to the default, an explicit 0 disables the sweep), the
// batch cap with the oldest-trash-first order and the per-resource failure
// isolation are checked against real rows.

import (
	"context"
	"errors"
	"testing"
	"time"

	assets "bashart/backend/capability/assets"
	"bashart/backend/capability/assets/api"
)

// retentionPolicyStore serves one assets-policy document holding the recycle-bin
// retention leaf, exactly like the assembled adapter hands it to the capability.
type retentionPolicyStore struct {
	days *int
}

func (s retentionPolicyStore) Load(context.Context) (api.AssetsPolicy, int64, error) {
	return api.AssetsPolicy{RecycleBinRetentionDays: s.days}, 1, nil
}

func (s retentionPolicyStore) Save(context.Context, string, api.AssetsPolicy, int64) (int64, error) {
	return 0, api.ErrStoreUnavailable
}

func (s retentionPolicyStore) Reset(context.Context, string, int64) (int64, error) {
	return 0, api.ErrStoreUnavailable
}

// trashResource uploads one image and moves it into the recycle bin, returning
// the row as it was committed.
func trashResource(t *testing.T, fx *sqliteFixture, uploadKey string) api.Resource {
	t.Helper()
	resource, err := fx.module.PutBytes(fx.ctx(), api.UploadRequest{UserID: "u1", UploadKey: uploadKey, Kind: "image"}, make([]byte, 100))
	if err != nil {
		t.Fatalf("put %s: %v", uploadKey, err)
	}
	trashed, err := fx.module.TrashResources(fx.ctx(), "u1", []string{resource.ID})
	if err != nil || len(trashed.Trashed) != 1 {
		t.Fatalf("trash %s = %+v err=%v", resource.ID, trashed, err)
	}
	return resource
}

func resourceRowCount(fx *sqliteFixture, resourceID string) int {
	return fx.count(`SELECT COUNT(*) FROM resources WHERE id = ?`, resourceID)
}

// Without an injected policy the built-in 30-day caliber applies: a resource
// trashed exactly 30 days ago is reclaimed (the cutoff is inclusive) while a
// resource trashed one day later stays in the recycle bin.
func TestReclaimTrash_DefaultCaliberAndInclusiveCutoffSQLite(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	old := trashResource(t, fx, "k-old")
	fx.advance(29 * 24 * time.Hour)
	recent := trashResource(t, fx, "k-recent")

	// 29 days later neither row has reached the 30-day window.
	if reclaimed, err := fx.module.ReclaimTrash(ctx, assets.ReclaimBatch); err != nil || reclaimed != 0 {
		t.Fatalf("reclaim inside the window = %d err=%v, want 0", reclaimed, err)
	}
	if resourceRowCount(fx, old.ID) != 1 || resourceRowCount(fx, recent.ID) != 1 {
		t.Fatal("a resource inside the retention window was reclaimed")
	}

	// One day later the old row sits exactly on the cutoff: it is reclaimed, the
	// row trashed 29 days ago keeps its seal and its object.
	fx.advance(24 * time.Hour)
	reclaimed, err := fx.module.ReclaimTrash(ctx, assets.ReclaimBatch)
	if err != nil || reclaimed != 1 {
		t.Fatalf("reclaim at the cutoff = %d err=%v, want 1", reclaimed, err)
	}
	if resourceRowCount(fx, old.ID) != 0 {
		t.Fatal("resource sealed exactly at the cutoff survived")
	}
	if _, ok := fx.fake.Objects[old.ObjectKey]; ok {
		t.Fatal("reclaimed object left behind")
	}
	if resourceRowCount(fx, recent.ID) != 1 {
		t.Fatal("resource inside the window was reclaimed")
	}
	if _, ok := fx.fake.Objects[recent.ObjectKey]; !ok {
		t.Fatal("object of a retained resource was deleted")
	}
}

// The boundary is a string comparison on the fixed-width timestamp: one
// nanosecond before the 30-day cutoff keeps the row, the exact cutoff reclaims
// it.
func TestReclaimTrash_CutoffIsInclusiveToTheNanosecondSQLite(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	resource := trashResource(t, fx, "k1")

	fx.advance(30*24*time.Hour - time.Nanosecond)
	if reclaimed, err := fx.module.ReclaimTrash(ctx, assets.ReclaimBatch); err != nil || reclaimed != 0 {
		t.Fatalf("reclaim one nanosecond early = %d err=%v, want 0", reclaimed, err)
	}
	fx.advance(time.Nanosecond)
	if reclaimed, err := fx.module.ReclaimTrash(ctx, assets.ReclaimBatch); err != nil || reclaimed != 1 {
		t.Fatalf("reclaim at the cutoff = %d err=%v, want 1", reclaimed, err)
	}
	if resourceRowCount(fx, resource.ID) != 0 {
		t.Fatal("resource at the cutoff survived")
	}
}

// An explicit 0 means "never clean up": even a resource trashed far beyond the
// 365-day ceiling of the leaf is left alone.
func TestReclaimTrash_ExplicitZeroDisablesTheSweepSQLite(t *testing.T) {
	zero := 0
	fx := newSQLiteFixtureWithPolicy(t, retentionPolicyStore{days: &zero})
	resource := trashResource(t, fx, "k1")
	fx.advance(400 * 24 * time.Hour)

	reclaimed, err := fx.module.ReclaimTrash(fx.ctx(), assets.ReclaimBatch)
	if err != nil || reclaimed != 0 {
		t.Fatalf("reclaim with an explicit zero = %d err=%v, want 0", reclaimed, err)
	}
	if resourceRowCount(fx, resource.ID) != 1 {
		t.Fatal("explicit zero still reclaimed the trashed resource")
	}
	if _, ok := fx.fake.Objects[resource.ObjectKey]; !ok {
		t.Fatal("explicit zero deleted the object")
	}
}

// A negative retention leaf is a misconfiguration, not "never": it falls back to
// the 30-day default.
func TestReclaimTrash_NegativeRetentionFallsBackToTheDefaultSQLite(t *testing.T) {
	negative := -7
	fx := newSQLiteFixtureWithPolicy(t, retentionPolicyStore{days: &negative})
	ctx := fx.ctx()
	resource := trashResource(t, fx, "k1")

	fx.advance(29 * 24 * time.Hour)
	if reclaimed, err := fx.module.ReclaimTrash(ctx, assets.ReclaimBatch); err != nil || reclaimed != 0 {
		t.Fatalf("reclaim at 29 days = %d err=%v, want 0", reclaimed, err)
	}
	fx.advance(2 * 24 * time.Hour)
	if reclaimed, err := fx.module.ReclaimTrash(ctx, assets.ReclaimBatch); err != nil || reclaimed != 1 {
		t.Fatalf("reclaim at 31 days = %d err=%v, want 1", reclaimed, err)
	}
	if resourceRowCount(fx, resource.ID) != 0 {
		t.Fatal("resource past the default window survived")
	}
}

// A run reclaims at most the requested batch and always the oldest trash first;
// the next run picks the remainder up.
func TestReclaimTrash_BatchCapKeepsTheOldestFirstSQLite(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	first := trashResource(t, fx, "k1")
	fx.advance(time.Hour)
	second := trashResource(t, fx, "k2")
	fx.advance(time.Hour)
	third := trashResource(t, fx, "k3")
	fx.advance(31 * 24 * time.Hour)

	reclaimed, err := fx.module.ReclaimTrash(ctx, 2)
	if err != nil || reclaimed != 2 {
		t.Fatalf("reclaim with a batch of 2 = %d err=%v, want 2", reclaimed, err)
	}
	if resourceRowCount(fx, first.ID) != 0 || resourceRowCount(fx, second.ID) != 0 {
		t.Fatal("the two oldest trashed resources were not reclaimed first")
	}
	if resourceRowCount(fx, third.ID) != 1 {
		t.Fatal("the newest trashed resource was reclaimed past the batch cap")
	}

	if reclaimed, err = fx.module.ReclaimTrash(ctx, 2); err != nil || reclaimed != 1 {
		t.Fatalf("second reclaim = %d err=%v, want 1", reclaimed, err)
	}
	if resourceRowCount(fx, third.ID) != 0 {
		t.Fatal("the remainder was not reclaimed by the next run")
	}
}

// One resource whose physical delete fails keeps its row and its trash seal with
// a failed outbox job, while the rest of the batch is still reclaimed. The next
// run does not pick the failed row again: the outbox retry sweep owns it.
func TestReclaimTrash_OneFailureDoesNotStopTheBatchSQLite(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	failing := trashResource(t, fx, "k1")
	healthy := trashResource(t, fx, "k2")
	fx.advance(31 * 24 * time.Hour)
	fx.fake.ObjectDeleteErrs = map[string]error{failing.ObjectKey: errors.New("oss 500")}

	reclaimed, err := fx.module.ReclaimTrash(ctx, assets.ReclaimBatch)
	if err != nil || reclaimed != 1 {
		t.Fatalf("reclaim with one failing object = %d err=%v, want 1", reclaimed, err)
	}
	if resourceRowCount(fx, healthy.ID) != 0 {
		t.Fatal("the healthy candidate was not reclaimed")
	}
	if resourceRowCount(fx, failing.ID) != 1 {
		t.Fatal("the failing candidate lost its row")
	}
	if failed := fx.count(`SELECT COUNT(*) FROM resource_deletion_jobs WHERE resource_id = ? AND status = 'failed'`, failing.ID); failed != 1 {
		t.Fatalf("failed outbox jobs = %d, want 1", failed)
	}

	if reclaimed, err = fx.module.ReclaimTrash(ctx, assets.ReclaimBatch); err != nil || reclaimed != 0 {
		t.Fatalf("second reclaim = %d err=%v, want 0 (the outbox owns the failed row)", reclaimed, err)
	}
}

// A missing object is not a failure: the object-storage drivers report a 404 as
// a successful delete, so the row is removed and the sweep reports it reclaimed.
func TestReclaimTrash_MissingObjectCountsAsSuccessSQLite(t *testing.T) {
	fx := newSQLiteFixture(t)
	resource := trashResource(t, fx, "k1")
	// The bytes are already gone from the backing store (an out-of-band delete).
	delete(fx.fake.Objects, resource.ObjectKey)
	fx.advance(31 * 24 * time.Hour)

	reclaimed, err := fx.module.ReclaimTrash(fx.ctx(), assets.ReclaimBatch)
	if err != nil || reclaimed != 1 {
		t.Fatalf("reclaim with a missing object = %d err=%v, want 1", reclaimed, err)
	}
	if resourceRowCount(fx, resource.ID) != 0 {
		t.Fatal("row of a resource whose object was already gone survived")
	}
	if failed := fx.count(`SELECT COUNT(*) FROM resource_deletion_jobs WHERE resource_id = ?`, resource.ID); failed != 0 {
		t.Fatalf("failed outbox jobs = %d, want 0", failed)
	}
}
