package store_test

// Recycle-bin workflow through the real assets.Module over a real SQLite store:
// scope bindings, trash (soft delete), restore and purge (hard delete) are
// checked against real rows and the quota ledger. Only the non-database ports
// (object store, KV, clock, refs) are the in-memory contracttest fake.

import (
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

func TestAssetRecycleBin_TrashRestorePurgeWorkflowSQLite(t *testing.T) {
	fx := newSQLiteFixture(t)
	fx.grant("u1", 1<<20)
	ctx := fx.ctx()

	r1, err := fx.module.PutBytes(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k1", Kind: "image"}, make([]byte, 100))
	if err != nil {
		t.Fatalf("put r1: %v", err)
	}
	r2, err := fx.module.PutBytes(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k2", Kind: "video"}, make([]byte, 200))
	if err != nil {
		t.Fatalf("put r2: %v", err)
	}
	r3, err := fx.module.PutBytes(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k3", Kind: "audio"}, make([]byte, 300))
	if err != nil {
		t.Fatalf("put r3: %v", err)
	}
	if used := fx.usedBytes("u1"); used != 600 {
		t.Fatalf("used after puts = %d, want 600", used)
	}

	// r1 is referenced by an external consumer; r2 is bound to opaque project
	// and canvas scopes. A scope binding is an ownership index, not a content
	// reference: it must not block trash/purge and it survives restore, but it
	// disappears with the resource row on a real hard delete.
	fx.fake.RefSet[r1.ID] = true
	if err := fx.module.BindResourceScope(ctx, "u1", r2.ID, api.ResourceScope{Type: "project", ID: "p1"}); err != nil {
		t.Fatalf("bind project scope: %v", err)
	}
	if err := fx.module.BindResourceScope(ctx, "u1", r2.ID, api.ResourceScope{Type: "canvas", ID: "c1"}); err != nil {
		t.Fatalf("bind canvas scope: %v", err)
	}
	scoped, err := fx.module.ListResources(ctx, api.AdminResourceFilter{
		UserID: "u1", State: api.ResourceStateActive,
		Scopes: []api.ResourceScope{{Type: "project", ID: "p1"}, {Type: "canvas", ID: "c1"}},
	})
	if err != nil {
		t.Fatalf("list scoped: %v", err)
	}
	if scoped.Total != 1 || scoped.Items[0].ID != r2.ID {
		t.Fatalf("scoped list = %+v, want [r2]", scoped.Items)
	}

	// Trash classifies every requested id in request order: r1 is referenced and
	// stays active, r2 is trashed (usage stays counted), the missing id is
	// classified not_found instead of being silently dropped.
	trashed, err := fx.module.TrashResources(ctx, "u1", []string{r1.ID, r2.ID, "missing", r2.ID})
	if err != nil {
		t.Fatalf("trash: %v", err)
	}
	if len(trashed.Trashed) != 1 || trashed.Trashed[0] != r2.ID ||
		len(trashed.Referenced) != 1 || trashed.Referenced[0] != r1.ID ||
		len(trashed.NotFound) != 1 || trashed.NotFound[0] != "missing" || len(trashed.Failed) != 0 {
		t.Fatalf("trash result = %+v", trashed)
	}
	wantOutcomes := []api.ResourceOutcome{
		{ResourceID: r1.ID, Outcome: api.OutcomeReferenced, Reason: api.ReasonReferenced},
		{ResourceID: r2.ID, Outcome: api.OutcomeTrashed},
		{ResourceID: "missing", Outcome: api.OutcomeNotFound, Reason: api.ReasonNotFound},
	}
	if len(trashed.Outcomes) != len(wantOutcomes) {
		t.Fatalf("trash outcomes = %+v, want %+v", trashed.Outcomes, wantOutcomes)
	}
	for i := range wantOutcomes {
		if trashed.Outcomes[i] != wantOutcomes[i] {
			t.Fatalf("outcome %d = %+v, want %+v", i, trashed.Outcomes[i], wantOutcomes[i])
		}
	}
	if used := fx.usedBytes("u1"); used != 600 {
		t.Fatalf("trash changed used bytes to %d, want 600 (only a hard delete reclaims)", used)
	}
	if _, ok := fx.fake.Objects[r2.ObjectKey]; !ok {
		t.Fatal("trash deleted the physical object")
	}
	active, err := fx.module.ListResources(ctx, api.AdminResourceFilter{UserID: "u1", State: api.ResourceStateActive})
	if err != nil || active.Total != 2 {
		t.Fatalf("active after trash = %+v err=%v, want r1+r3", active.Items, err)
	}
	for _, item := range active.Items {
		if item.ID == r2.ID {
			t.Fatalf("trashed resource still listed active: %+v", active.Items)
		}
	}
	trashPage, err := fx.module.ListResources(ctx, api.AdminResourceFilter{UserID: "u1", State: api.ResourceStateTrashed})
	if err != nil || trashPage.Total != 1 || trashPage.Items[0].ID != r2.ID || trashPage.Items[0].TrashedAt.IsZero() {
		t.Fatalf("trash page = %+v err=%v, want [r2 with TrashedAt]", trashPage.Items, err)
	}
	// The scope filter also narrows the recycle bin: r2 is still owned by p1/c1.
	scopedTrash, err := fx.module.ListResources(ctx, api.AdminResourceFilter{
		UserID: "u1", State: api.ResourceStateTrashed,
		Scopes: []api.ResourceScope{{Type: "project", ID: "p1"}},
	})
	if err != nil || scopedTrash.Total != 1 || scopedTrash.Items[0].ID != r2.ID {
		t.Fatalf("scoped trash = %+v err=%v, want [r2]", scopedTrash.Items, err)
	}
	// A new scope binding on a trashed resource is refused: it is sealed.
	if err := fx.module.BindResourceScope(ctx, "u1", r2.ID, api.ResourceScope{Type: "project", ID: "p2"}); !errors.Is(err, api.ErrReferenced) {
		t.Fatalf("bind on trashed resource err=%v, want ErrReferenced", err)
	}
	// Trashing an already trashed resource is idempotent and says so.
	again, err := fx.module.TrashResources(ctx, "u1", []string{r2.ID})
	if err != nil || len(again.Trashed) != 1 || len(again.Outcomes) != 1 || again.Outcomes[0].Reason != api.ReasonAlreadyTrashed {
		t.Fatalf("repeat trash = %+v err=%v", again, err)
	}

	// Restore clears the trash seal and brings r2 back in its scopes, with the
	// ledger untouched. Restoring an active resource is an idempotent success;
	// a foreign id is classified not_found.
	restored, err := fx.module.RestoreResources(ctx, "u1", []string{r2.ID, r1.ID, "missing"})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if len(restored.Restored) != 2 || len(restored.NotFound) != 1 || len(restored.Failed) != 0 {
		t.Fatalf("restore result = %+v", restored)
	}
	if restored.Outcomes[0].Outcome != api.OutcomeRestored || restored.Outcomes[0].Reason != "" ||
		restored.Outcomes[1].Outcome != api.OutcomeRestored || restored.Outcomes[1].Reason != api.ReasonAlreadyActive ||
		restored.Outcomes[2].Outcome != api.OutcomeNotFound {
		t.Fatalf("restore outcomes = %+v", restored.Outcomes)
	}
	restoredScoped, err := fx.module.ListResources(ctx, api.AdminResourceFilter{
		UserID: "u1", State: api.ResourceStateActive,
		Scopes: []api.ResourceScope{{Type: "project", ID: "p1"}},
	})
	if err != nil || restoredScoped.Total != 1 || restoredScoped.Items[0].ID != r2.ID {
		t.Fatalf("restored scoped = %+v err=%v, want [r2]", restoredScoped.Items, err)
	}
	foreignRestore, err := fx.module.RestoreResources(ctx, "u2", []string{r2.ID})
	if err != nil || len(foreignRestore.NotFound) != 1 || len(foreignRestore.Restored) != 0 {
		t.Fatalf("foreign restore = %+v err=%v", foreignRestore, err)
	}

	// Trash r2 again and purge it: the hard delete removes object, row and the
	// scope index rows, reclaims exactly its bytes and records the audit entry.
	if res, err := fx.module.TrashResources(ctx, "u1", []string{r2.ID}); err != nil || len(res.Trashed) != 1 {
		t.Fatalf("re-trash r2 = %+v err=%v", res, err)
	}
	purged, err := fx.module.DeleteResources(ctx, "u1", []string{r2.ID})
	if err != nil {
		t.Fatalf("purge r2: %v", err)
	}
	if len(purged.Deleted) != 1 || purged.Deleted[0] != r2.ID || len(purged.Outcomes) != 1 ||
		purged.Outcomes[0].Outcome != api.OutcomeDeleted {
		t.Fatalf("purge result = %+v", purged)
	}
	if used := fx.usedBytes("u1"); used != 400 {
		t.Fatalf("used after purge r2 = %d, want 400", used)
	}
	if _, ok := fx.fake.Objects[r2.ObjectKey]; ok {
		t.Fatal("purge left the physical object behind")
	}
	if got := fx.count(`SELECT COUNT(*) FROM asset_references WHERE resource_id = ?`, r2.ID); got != 0 {
		t.Fatalf("scope bindings left after purge = %d, want 0", got)
	}
	if got := fx.count(`SELECT COUNT(*) FROM resources WHERE id = ?`, r2.ID); got != 0 {
		t.Fatalf("resource row left after purge = %d, want 0", got)
	}
	if audits := fx.fake.Audits(); len(audits) != 1 || audits[0].TargetID != r2.ID || audits[0].Action != "assets.resource_delete" {
		t.Fatalf("audits after purge = %+v, want one resource_delete for r2", audits)
	}

	// Purging a referenced resource is refused: it stays in Referenced and its
	// row and bytes are untouched, with the reason recorded.
	refused, err := fx.module.DeleteResources(ctx, "u1", []string{r1.ID})
	if err != nil {
		t.Fatalf("purge referenced r1: %v", err)
	}
	if len(refused.Referenced) != 1 || refused.Referenced[0] != r1.ID || len(refused.Deleted) != 0 ||
		len(refused.Outcomes) != 1 || refused.Outcomes[0].Outcome != api.OutcomeReferenced || refused.Outcomes[0].Reason != api.ReasonReferenced {
		t.Fatalf("referenced purge = %+v", refused)
	}
	if _, ok := fx.fake.Objects[r1.ObjectKey]; !ok {
		t.Fatal("referenced purge deleted the object")
	}
	if used := fx.usedBytes("u1"); used != 400 {
		t.Fatalf("referenced purge changed used bytes to %d, want 400", used)
	}

	// A failed physical delete keeps the row, records a failed outbox job with
	// the cause, reports a classified failure and still appears in the trash
	// listing as deletion-pending. Restore is refused while that retry owns it;
	// the leased retry finishes the job once storage recovers.
	r4, err := fx.module.PutBytes(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k4", Kind: "image"}, make([]byte, 50))
	if err != nil {
		t.Fatalf("put r4: %v", err)
	}
	if res, err := fx.module.TrashResources(ctx, "u1", []string{r4.ID}); err != nil || len(res.Trashed) != 1 {
		t.Fatalf("trash r4 = %+v err=%v", res, err)
	}
	fx.fake.DeleteErr = errors.New("oss down")
	failed, err := fx.module.DeleteResources(ctx, "u1", []string{r4.ID})
	if err != nil {
		t.Fatalf("purge r4 with storage down: %v", err)
	}
	if len(failed.Failed) != 1 || failed.Failed[0] != r4.ID || len(failed.Deleted) != 0 ||
		len(failed.Outcomes) != 1 || failed.Outcomes[0].Outcome != api.OutcomeFailed || failed.Outcomes[0].Reason != api.ReasonDeleteFailed {
		t.Fatalf("failed purge = %+v", failed)
	}
	if used := fx.usedBytes("u1"); used != 450 {
		t.Fatalf("failed purge changed used bytes to %d, want 450", used)
	}
	pendingPage, err := fx.module.ListResources(ctx, api.AdminResourceFilter{UserID: "u1", State: api.ResourceStateTrashed})
	if err != nil || pendingPage.Total != 1 || pendingPage.Items[0].ID != r4.ID ||
		!pendingPage.Items[0].DeletionPending || pendingPage.Items[0].DeletionError != "oss down" {
		t.Fatalf("pending trash page = %+v err=%v, want r4 pending with reason", pendingPage.Items, err)
	}
	blockedRestore, err := fx.module.RestoreResources(ctx, "u1", []string{r4.ID})
	if err != nil {
		t.Fatalf("restore pending r4: %v", err)
	}
	if len(blockedRestore.Failed) != 1 || blockedRestore.Failed[0] != r4.ID || len(blockedRestore.Restored) != 0 ||
		len(blockedRestore.Outcomes) != 1 || blockedRestore.Outcomes[0].Reason != api.ReasonDeletionPending {
		t.Fatalf("restore pending result = %+v", blockedRestore)
	}
	blockedTrash, err := fx.module.TrashResources(ctx, "u1", []string{r4.ID})
	if err != nil || len(blockedTrash.Failed) != 1 || blockedTrash.Outcomes[0].Reason != api.ReasonDeletionPending {
		t.Fatalf("trash pending result = %+v err=%v", blockedTrash, err)
	}

	fx.fake.DeleteErr = nil
	fx.advance(16 * time.Second)
	retried, err := fx.module.RetryDeletions(ctx, "worker-a", 32)
	if err != nil || retried != 1 {
		t.Fatalf("retry deletions = %d err=%v, want 1", retried, err)
	}
	if got := fx.count(`SELECT COUNT(*) FROM resources WHERE id = ?`, r4.ID); got != 0 {
		t.Fatalf("r4 row survived retry: %d", got)
	}
	if used := fx.usedBytes("u1"); used != 400 {
		t.Fatalf("used after retry = %d, want 400", used)
	}
	finalTrash, err := fx.module.ListResources(ctx, api.AdminResourceFilter{UserID: "u1", State: api.ResourceStateTrashed})
	if err != nil || finalTrash.Total != 0 || finalTrash.Items == nil {
		t.Fatalf("final trash = %+v err=%v, want empty non-nil", finalTrash.Items, err)
	}
	_ = r3
}
