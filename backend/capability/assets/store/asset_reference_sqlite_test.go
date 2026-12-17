package store_test

import (
	"errors"
	"testing"

	assets "bashart/backend/capability/assets"
	"bashart/backend/capability/assets/api"
)

func seededResource(t *testing.T, fx *sqliteFixture, key string) api.Resource {
	t.Helper()
	fx.grant("u1", 1<<20)
	resource, err := fx.module.RegisterDirect(fx.ctx(), assets.UploadRequest{
		UserID: "u1", UploadKey: key, TotalSize: 100, Mode: assets.IngestDirect,
	})
	if err != nil {
		t.Fatalf("register %s: %v", key, err)
	}
	return resource
}

func TestAssetReference_AcquireReleaseAndDeleteArbitration(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	resource := seededResource(t, fx, "ref-1")
	fx.fake.Objects[resource.ObjectKey] = []byte("payload")
	const kind = "project"

	if err := fx.module.AcquireAssetReference(ctx, "u2", "ref-a", resource.ID, kind, "asset-1", "version-1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign acquire err=%v, want ErrNotFound", err)
	}
	if err := fx.module.AcquireAssetReference(ctx, "u1", "ref-a", "missing-resource", kind, "asset-1", "version-1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing resource acquire err=%v, want ErrNotFound", err)
	}
	if err := fx.module.AcquireAssetReference(ctx, "u1", "ref-a", resource.ID, kind, "asset-1", "version-1"); err != nil {
		t.Fatalf("acquire: %v", err)
	}
	// Replaying the identical binding is idempotent; the same ref_id pointing
	// at another target is refused.
	if err := fx.module.AcquireAssetReference(ctx, "u1", "ref-a", resource.ID, kind, "asset-1", "version-1"); err != nil {
		t.Fatalf("acquire replay: %v", err)
	}
	if err := fx.module.AcquireAssetReference(ctx, "u1", "ref-a", resource.ID, kind, "asset-2", "version-2"); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("ref_id retarget err=%v, want ErrInvalidInput", err)
	}
	if got := fx.count(`SELECT COUNT(*) FROM asset_references WHERE resource_id = ?`, resource.ID); got != 1 {
		t.Fatalf("ledger rows = %d, want 1", got)
	}
	// A live ledger binding blocks delete: the resource is reported referenced
	// and neither the row nor its object disappears.
	result, err := fx.module.DeleteResources(ctx, "u1", []string{resource.ID})
	if err != nil {
		t.Fatalf("delete referenced stay: %v", err)
	}
	if len(result.Deleted) != 0 || len(result.Referenced) != 1 || result.Referenced[0] != resource.ID {
		t.Fatalf("delete result = %+v, want referenced only", result)
	}
	if got := fx.count(`SELECT COUNT(*) FROM resources WHERE id = ?`, resource.ID); got != 1 {
		t.Fatalf("resource rows after referenced delete = %d, want 1", got)
	}
	if _, ok := fx.fake.Objects[resource.ObjectKey]; !ok {
		t.Fatal("referenced resource object was physically removed")
	}
	// A second independent binding keeps the resource protected after the
	// first is released: release removes only that one ref.
	if err := fx.module.AcquireAssetReference(ctx, "u1", "ref-b", resource.ID, kind, "asset-1", "version-1"); err != nil {
		t.Fatalf("acquire second binding: %v", err)
	}
	if err := fx.module.ReleaseAssetReference(ctx, "u1", "ref-a"); err != nil {
		t.Fatalf("release ref-a: %v", err)
	}
	if got := fx.count(`SELECT COUNT(*) FROM asset_references WHERE resource_id = ?`, resource.ID); got != 1 {
		t.Fatalf("ledger rows after releasing one = %d, want 1", got)
	}
	result, err = fx.module.DeleteResources(ctx, "u1", []string{resource.ID})
	if err != nil || len(result.Deleted) != 0 || len(result.Referenced) != 1 {
		t.Fatalf("delete with second binding = %+v err=%v", result, err)
	}
	// Release of an absent ref is a no-op and never touches another owner.
	if err := fx.module.ReleaseAssetReference(ctx, "u1", "ref-missing"); err != nil {
		t.Fatalf("release missing: %v", err)
	}
	if err := fx.module.ReleaseAssetReference(ctx, "u2", "ref-b"); err != nil {
		t.Fatalf("release foreign ref: %v", err)
	}
	if got := fx.count(`SELECT COUNT(*) FROM asset_references WHERE resource_id = ?`, resource.ID); got != 1 {
		t.Fatalf("foreign release removed a binding: %d", got)
	}
	if err := fx.module.ReleaseAssetReference(ctx, "u1", "ref-b"); err != nil {
		t.Fatalf("release ref-b: %v", err)
	}
	result, err = fx.module.DeleteResources(ctx, "u1", []string{resource.ID})
	if err != nil || len(result.Deleted) != 1 || len(result.Referenced) != 0 {
		t.Fatalf("delete after all releases = %+v err=%v", result, err)
	}
	if got := fx.count(`SELECT COUNT(*) FROM resources WHERE id = ?`, resource.ID); got != 0 {
		t.Fatalf("resource rows after delete = %d, want 0", got)
	}
	// Delete won: an acquire for the deleted resource is refused (missing),
	// it can never resurrect a binding to bytes that are gone.
	if err := fx.module.AcquireAssetReference(ctx, "u1", "ref-c", resource.ID, kind, "asset-1", "version-1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("acquire after delete err=%v, want ErrNotFound", err)
	}
}

func TestAssetReference_SealedResourceRefusesAcquire(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	resource := seededResource(t, fx, "ref-seal")
	sealed, referenced, err := fx.store.SealResourceForDelete(ctx, "u1", resource.ID, fx.fake.NowTime)
	if err != nil || !sealed || referenced {
		t.Fatalf("seal = %v/%v err=%v", sealed, referenced, err)
	}
	if err := fx.module.AcquireAssetReference(ctx, "u1", "ref-new", resource.ID, "project", "asset", "version"); !errors.Is(err, api.ErrReferenced) {
		t.Fatalf("acquire after seal err=%v, want ErrReferenced", err)
	}
	if got := fx.count(`SELECT COUNT(*) FROM asset_references WHERE resource_id = ?`, resource.ID); got != 0 {
		t.Fatalf("sealed resource gained a binding: %d", got)
	}
}
