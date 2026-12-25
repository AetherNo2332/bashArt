package deletion

// The recycle-bin retention sweep reuses the purge path: every candidate is
// classified exactly like a user purge, and one candidate that is already gone,
// still referenced or failing the physical delete never aborts the batch.

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

// A candidate another deleter already removed, and a candidate a live binding
// keeps active, are both non-fatal: the rest of the batch is still reclaimed and
// nothing is reported as a fatal failure.
func TestReclaimTrash_ContinuesPastGoneAndReferencedCandidates(t *testing.T) {
	h := newHarness(t)
	h.rows.reclaimCandidates = []api.Resource{
		{ID: "gone", UserID: "u1", ObjectKey: "objects/u1/gone"},
		{ID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1"},
		{ID: "r2", UserID: "u1", ObjectKey: "objects/u1/r2"},
	}
	h.refs.referenced["r1"] = true

	reclaimed, err := h.deletion(t).ReclaimTrash(context.Background(), h.now, 10)
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if reclaimed != 1 {
		t.Fatalf("reclaimed = %d, want 1", reclaimed)
	}
	if len(h.objects.deleted) != 1 || h.objects.deleted[0] != "objects/u1/r2" {
		t.Fatalf("physical deletes = %v, want only r2", h.objects.deleted)
	}
	if _, ok := h.rows.resources["r2"]; ok {
		t.Fatal("reclaimed row survived")
	}
	if _, ok := h.rows.resources["r1"]; !ok {
		t.Fatal("referenced resource was deleted")
	}
}

// A physical-delete failure is recorded as a failed outbox job (the retry sweep
// owns the row from then on) and the other candidates are still reclaimed.
func TestReclaimTrash_RecordsAFailedPhysicalDeleteAndKeepsGoing(t *testing.T) {
	h := newHarness(t)
	h.rows.reclaimCandidates = []api.Resource{
		{ID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1"},
		{ID: "r2", UserID: "u1", ObjectKey: "objects/u1/r2"},
	}
	h.objects.err = errors.New("oss down")

	reclaimed, err := h.deletion(t).ReclaimTrash(context.Background(), h.now, 10)
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if reclaimed != 0 {
		t.Fatalf("reclaimed = %d, want 0", reclaimed)
	}
	if len(h.jobs.failed) != 2 {
		t.Fatalf("failed jobs = %d, want one per candidate", len(h.jobs.failed))
	}
	if _, ok := h.rows.resources["r1"]; !ok {
		t.Fatal("row of a failed physical delete disappeared")
	}
}

// The candidate query runs through the injected port: a listing failure is the
// capability's classified store error, never a fatal domain error.
func TestReclaimTrash_ClassifiesACandidateListingFailure(t *testing.T) {
	h := newHarness(t)
	h.rows.reclaimErr = errors.New("db down")

	if _, err := h.deletion(t).ReclaimTrash(context.Background(), h.now, 10); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("reclaim err = %v, want ErrStoreUnavailable", err)
	}
}

// A non-positive limit means "one default batch" and the cutoff is forwarded
// unchanged: the sweep never invents its own retention window.
func TestReclaimTrash_ForwardsTheCutoffAndDefaultsTheLimit(t *testing.T) {
	h := newHarness(t)
	cutoff := h.now.Add(-30 * 24 * time.Hour)
	inner := h.deletion(t)

	if reclaimed, err := inner.ReclaimTrash(context.Background(), cutoff, 0); err != nil || reclaimed != 0 {
		t.Fatalf("reclaim = %d err=%v, want 0 without candidates", reclaimed, err)
	}
	if !h.rows.reclaimCutoff.Equal(cutoff) {
		t.Fatalf("cutoff = %v, want %v", h.rows.reclaimCutoff, cutoff)
	}
	if h.rows.reclaimLimit != 32 {
		t.Fatalf("limit = %d, want the default batch 32", h.rows.reclaimLimit)
	}
}
