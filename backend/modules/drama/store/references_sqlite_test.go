package store

import (
	"context"
	"testing"

	"bashart/backend/modules/drama/api"
)

// TestSQLite_ResourceReferenced_CoversEveryDurableReference pins the exact
// resource-reference surface of Drama: reference bindings, cuts (stale ones
// are deliberately retained), job pinned refs, export artifacts and package
// manifests (export zip + import source). Substring ids must not match, a
// released binding stops counting, and corrupt JSON fails closed.
func TestSQLite_ResourceReferenced_CoversEveryDurableReference(t *testing.T) {
	ctx := context.Background()
	s, now := newDramaStore(t)
	seedWork(t, s, now)

	check := func(resourceID string, want bool) {
		t.Helper()
		got, err := s.ResourceReferenced(ctx, resourceID)
		if err != nil {
			t.Fatalf("ResourceReferenced(%q): %v", resourceID, err)
		}
		if got != want {
			t.Fatalf("ResourceReferenced(%q) = %v, want %v", resourceID, got, want)
		}
	}

	check("", false)
	check("res-unused", false)

	// Reference bindings are replaced per shot: clearing the shot releases the
	// resource.
	bindings := []api.ReferenceBinding{{
		ID: "b1", WorkID: "w1", EpisodeID: "e1", ShotID: "s1", Kind: "image", Ordinal: 1,
		AssetID: "a1", AssetVersion: 1, ResourceID: "res-binding", CreatedAt: now,
	}}
	if err := s.ReplaceReferenceBindings(ctx, "w1", "e1", "s1", bindings); err != nil {
		t.Fatalf("insert binding: %v", err)
	}
	check("res-binding", true)
	if err := s.ReplaceReferenceBindings(ctx, "w1", "e1", "s1", nil); err != nil {
		t.Fatalf("clear binding: %v", err)
	}
	check("res-binding", false)

	// A stale cut is kept on purpose and still names its resource.
	if err := s.UpsertCut(ctx, api.Cut{
		ID: "cut1", WorkID: "w1", EpisodeID: "e1", ShotID: "s1", Kind: api.CutClip,
		AssetID: "a1", AssetVersion: 1, ResourceID: "res-cut", State: api.CutStale,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("insert cut: %v", err)
	}
	check("res-cut", true)

	// A dispatched job keeps its pinned binding list as JSON.
	job := api.Job{
		ID: "j1", WorkID: "w1", EpisodeID: "e1", ShotID: "s1", Kind: api.JobVideo, State: api.JobQueued,
		Attempt: 1, PinnedRefs: []api.ReferenceBinding{{ID: "pin1", ResourceID: "res-pinned"}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.InsertJob(ctx, job); err != nil {
		t.Fatalf("insert job: %v", err)
	}
	check("res-pinned", true)
	// The LIKE pre-filter must be followed by exact decoding, never substring
	// matching.
	check("res-pin", false)
	check("pinned", false)

	if err := s.InsertExportArtifact(ctx, api.ExportArtifact{
		ID: "art1", WorkID: "w1", PackageID: "pk-art", AssetID: "a1", AssetVersion: 1,
		ResourceID: "res-artifact", CreatedAt: now,
	}); err != nil {
		t.Fatalf("insert export artifact: %v", err)
	}
	check("res-artifact", true)

	// Package manifests carry the export archive (zip_resource_id) and the
	// imported archive (source_resource_id); neither is an asset version.
	for _, pkg := range []api.Package{
		{ID: "pk-export", WorkID: "w1", OwnerUserID: "u1", Direction: api.PackageExport, State: api.PackageSucceeded,
			ManifestJSON: `{"work_id":"w1","zip_resource_id":"res-zip"}`, CreatedAt: now, UpdatedAt: now},
		{ID: "pk-import", WorkID: "w1", OwnerUserID: "u1", Direction: api.PackageImport, State: api.PackageSucceeded,
			ManifestJSON: `{"work_id":"w1","source_resource_id":"res-source"}`, CreatedAt: now, UpdatedAt: now},
	} {
		if err := s.InsertPackage(ctx, pkg); err != nil {
			t.Fatalf("insert package %s: %v", pkg.ID, err)
		}
	}
	check("res-zip", true)
	check("res-z", false)
	check("res-source", true)
	check("res-sourc", false)

	// A matching row whose JSON cannot be decoded is an error, not "unreferenced".
	if _, err := s.db.Exec(ctx, `UPDATE drama_jobs SET pinned_refs_json = ? WHERE id = ?`,
		`{"broken":"res-broken"}`, "j1"); err != nil {
		t.Fatalf("corrupt job fixture: %v", err)
	}
	if got, err := s.ResourceReferenced(ctx, "res-broken"); err == nil || got {
		t.Fatalf("corrupt pinned_refs_json = %v, %v; want false with error (fail-closed)", got, err)
	}
	if _, err := s.db.Exec(ctx, `UPDATE drama_packages SET manifest_json = ? WHERE id = ?`,
		`["res-bad-manifest"]`, "pk-export"); err != nil {
		t.Fatalf("corrupt package fixture: %v", err)
	}
	if got, err := s.ResourceReferenced(ctx, "res-bad-manifest"); err == nil || got {
		t.Fatalf("corrupt manifest_json = %v, %v; want false with error (fail-closed)", got, err)
	}
}
