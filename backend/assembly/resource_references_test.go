package assembly_test

// Real SQLite round-trip for the assets delete-arbitration reference gate: a
// resource referenced by a live canvas output or by a durable Drama row must
// survive DeleteResources; clearing the canvas output must release it. Uses the
// real composition root (BuildPlatform), real stores, real writes and real
// identity sessions, not test headers.

import (
	"encoding/json"
	"testing"

	assetsapi "bashart/backend/capability/assets/api"
	canvasapi "bashart/backend/modules/canvas/api"
	dramaapi "bashart/backend/modules/drama/api"
)

func TestPlatform_ResourceDeletionHonorsCanvasAndDramaReferences(t *testing.T) {
	g := newPlatformTestGraph(t)
	ctx := g.ctx
	userID := g.user.UserID
	principal, err := g.graph.Slice1.Identity.TaskPrincipal(ctx, userID)
	if err != nil {
		t.Fatalf("task principal: %v", err)
	}

	// ---------- canvas: a live node's outputs[] names a produced resource ----------
	canvasBytes := []byte("canvas-output-fixture-bytes")
	canvasResource, err := g.graph.Slice1.Assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: userID, UploadKey: "canvas-resource-ref-1", TotalSize: int64(len(canvasBytes)),
		Kind: "image", ObjectKey: "canvas/ref-resource.png",
	}, canvasBytes)
	if err != nil {
		t.Fatalf("upload canvas output resource: %v", err)
	}
	created, err := g.graph.Slice1.Canvas.Create(ctx, principal, "resource references")
	if err != nil {
		t.Fatalf("create canvas: %v", err)
	}
	receipt, err := g.graph.Slice1.Canvas.Apply(ctx, principal, canvasapi.Command{
		CanvasID: created.CanvasID, Surface: canvasapi.SurfaceUser, OpID: "canvas-ref-create",
		BaseRevision: created.Revision, Creates: []canvasapi.NodeCreate{{Type: "image"}},
	})
	if err != nil {
		t.Fatalf("create image node: %v", err)
	}
	nodeID := ""
	for _, change := range receipt.Changes {
		if change.Type == canvasapi.ChangeNodeUpsert && change.NodeType == "image" {
			nodeID = change.NodeID
		}
	}
	if nodeID == "" {
		t.Fatalf("receipt has no created image node: %+v", receipt.Changes)
	}
	// Same value mapping as platformCanvasDeliverySink: the task result's
	// resource id is TaskResource.ID and the writeback stores it as
	// Output.AssetID (version 1).
	if _, err := g.graph.Slice1.Canvas.ApplyResult(ctx, principal, canvasapi.TaskResult{
		TaskID: "task-canvas-ref-1", BusinessRef: canvasapi.EncodeBusinessRef(created.CanvasID, nodeID, 0),
		Status: canvasapi.TaskStatusSucceeded, At: "2026-12-21T00:00:00Z",
		Resources: []canvasapi.TaskResource{{ID: canvasResource.ID, Kind: "image", Role: "output"}},
	}); err != nil {
		t.Fatalf("write back canvas output: %v", err)
	}
	if referenced, err := g.graph.Slice1.Canvas.ResourceReferenced(ctx, canvasResource.ID); err != nil || !referenced {
		t.Fatalf("canvas ResourceReferenced = %v, %v; want true", referenced, err)
	}
	deleted, err := g.graph.Slice1.Assets.DeleteResources(ctx, userID, []string{canvasResource.ID})
	if err != nil {
		t.Fatalf("delete canvas-referenced resource: %v", err)
	}
	if len(deleted.Deleted) != 0 || len(deleted.Referenced) != 1 || deleted.Referenced[0] != canvasResource.ID {
		t.Fatalf("delete canvas-referenced = %+v; want referenced only", deleted)
	}
	if _, err := g.graph.Slice1.Assets.Resource(ctx, userID, canvasResource.ID); err != nil {
		t.Fatalf("referenced resource row disappeared: %v", err)
	}
	if _, err := g.objects.Read(ctx, canvasResource.ObjectKey); err != nil {
		t.Fatalf("referenced object bytes disappeared: %v", err)
	}

	// Release: clear outputs[] on the live node. No reference remains and the
	// next delete reclaims the object and row.
	if _, err := g.graph.Slice1.Canvas.Apply(ctx, principal, canvasapi.Command{
		CanvasID: created.CanvasID, Surface: canvasapi.SurfaceProgram, OpID: "canvas-ref-release",
		FieldWrites: []canvasapi.FieldWrite{
			{NodeID: nodeID, Path: "outputs", Op: canvasapi.FieldOpUnset},
			{NodeID: nodeID, Path: "currentOutputId", Op: canvasapi.FieldOpUnset},
		},
	}); err != nil {
		t.Fatalf("release canvas output: %v", err)
	}
	if referenced, err := g.graph.Slice1.Canvas.ResourceReferenced(ctx, canvasResource.ID); err != nil || referenced {
		t.Fatalf("canvas ResourceReferenced after release = %v, %v; want false", referenced, err)
	}
	deleted, err = g.graph.Slice1.Assets.DeleteResources(ctx, userID, []string{canvasResource.ID})
	if err != nil {
		t.Fatalf("delete released resource: %v", err)
	}
	if len(deleted.Deleted) != 1 || len(deleted.Referenced) != 0 || deleted.Deleted[0] != canvasResource.ID {
		t.Fatalf("delete released = %+v; want deleted", deleted)
	}
	if _, err := g.objects.Read(ctx, canvasResource.ObjectKey); err == nil {
		t.Fatal("released resource object bytes still exist after delete")
	}

	// ---------- drama: bindings (reversible) and cuts/manifests (retained) ----------
	setting, ok, err := g.graph.Slice1.Policy.Get(ctx, dramaapi.FeatureDramaEnabled)
	if err != nil || !ok {
		t.Fatalf("drama.enabled policy: ok=%v err=%v", ok, err)
	}
	if _, err := g.graph.Slice1.Policy.Set(ctx, g.admin.UserID, dramaapi.FeatureDramaEnabled,
		json.RawMessage(`true`), setting.Revision); err != nil {
		t.Fatalf("enable drama: %v", err)
	}
	caller := dramaapi.Caller{UserID: userID}
	work, err := g.graph.Drama.CreateWork(ctx, caller, dramaapi.CreateWorkRequest{
		Title: "Reference Gate", Mode: dramaapi.ModeAuto, Concurrency: 2,
	})
	if err != nil {
		t.Fatalf("create drama work: %v", err)
	}
	imported, err := g.graph.Drama.ImportChapters(ctx, caller, dramaapi.ImportChaptersRequest{
		WorkID: work.ID, Revision: work.Revision,
		Chapters: []dramaapi.ChapterInput{{Title: "第一章", Content: "第一章的正文内容足够用于分集测试。"}},
	})
	if err != nil {
		t.Fatalf("import drama chapters: %v", err)
	}
	if _, err := g.graph.Drama.AutoSplitEpisodes(ctx, caller, dramaapi.AutoSplitRequest{WorkID: imported.Work.ID}); err != nil {
		t.Fatalf("split drama episodes: %v", err)
	}
	episodes, err := g.graph.Drama.ListEpisodes(ctx, caller, imported.Work.ID)
	if err != nil || len(episodes) == 0 {
		t.Fatalf("list drama episodes: %v %v", episodes, err)
	}
	episode := episodes[0]
	if _, err := g.graph.Drama.SaveStoryboard(ctx, caller, dramaapi.SaveStoryboardRequest{
		WorkID: imported.Work.ID, EpisodeID: episode.ID,
		Shots: []dramaapi.StoryboardShotInput{{Index: 1, DurationSeconds: 5, Action: "a"}},
	}); err != nil {
		t.Fatalf("save drama storyboard: %v", err)
	}
	episodeView, err := g.graph.Drama.EpisodeContext(ctx, caller, imported.Work.ID, episode.ID)
	if err != nil || len(episodeView.Shots) == 0 {
		t.Fatalf("drama episode shots: %+v %v", episodeView, err)
	}
	shotID := episodeView.Shots[0].ID

	// A shot reference binding: pinning an asset version also puts its resource
	// in the assets catalog, so deletion is already protected by
	// CatalogReferenced. The Drama projection must answer for its own binding
	// and stop doing so when the shot is rebound to nothing.
	bindBytes := []byte("drama-binding-fixture-bytes")
	bindResource, err := g.graph.Slice1.Assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: userID, UploadKey: "drama-resource-binding-1", TotalSize: int64(len(bindBytes)),
		Kind: "image", ObjectKey: "drama/ref-binding.png",
	}, bindBytes)
	if err != nil {
		t.Fatalf("upload drama binding resource: %v", err)
	}
	bindAsset, err := g.graph.Slice1.Assets.Create(ctx, userID, "", "Drama reference asset", "image")
	if err != nil {
		t.Fatalf("create drama binding asset: %v", err)
	}
	bindVersion, err := g.graph.Slice1.Assets.AddVersion(ctx, userID, bindAsset.ID, bindResource.ID)
	if err != nil {
		t.Fatalf("add drama binding version: %v", err)
	}
	if _, err := g.graph.Drama.BindReferences(ctx, caller, dramaapi.BindReferencesRequest{
		WorkID: imported.Work.ID, ShotID: shotID,
		References: []dramaapi.ReferenceInput{{
			Kind: "image", Role: "hero", AssetID: bindAsset.ID, AssetVersion: int(bindVersion.Version),
		}},
	}); err != nil {
		t.Fatalf("bind drama reference: %v", err)
	}
	if referenced, err := g.graph.Drama.ResourceReferenced(ctx, bindResource.ID); err != nil || !referenced {
		t.Fatalf("drama ResourceReferenced(binding) = %v, %v; want true", referenced, err)
	}
	if referenced, err := g.graph.Slice1.Canvas.ResourceReferenced(ctx, bindResource.ID); err != nil || referenced {
		t.Fatalf("canvas ResourceReferenced(drama binding resource) = %v, %v; want false", referenced, err)
	}
	if _, err := g.graph.Drama.BindReferences(ctx, caller, dramaapi.BindReferencesRequest{
		WorkID: imported.Work.ID, ShotID: shotID,
	}); err != nil {
		t.Fatalf("rebind drama reference to nothing: %v", err)
	}
	if referenced, err := g.graph.Drama.ResourceReferenced(ctx, bindResource.ID); err != nil || referenced {
		t.Fatalf("drama ResourceReferenced after rebind = %v, %v; want false", referenced, err)
	}

	// A recorded cut is a retained reference with no asset-version row behind
	// it: only the Drama projection can stop its resource from being physically
	// deleted. The render-stage precondition is seeded directly, as the
	// existing Drama package flow test does.
	if _, err := g.db.ExecContext(ctx,
		`UPDATE drama_episodes SET stage = 'render', status = 'running' WHERE id = ?`, episode.ID); err != nil {
		t.Fatalf("stage drama episode fixture: %v", err)
	}
	cutBytes := []byte("\x00\x00\x00\x18ftypmp42bashart-drama-ref-cut-bytes")
	cutResource, err := g.graph.Slice1.Assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: userID, UploadKey: "drama-resource-cut-1", TotalSize: int64(len(cutBytes)),
		Kind: "video", ObjectKey: "drama/ref-cut.mp4",
	}, cutBytes)
	if err != nil {
		t.Fatalf("upload drama cut resource: %v", err)
	}
	if _, err := g.graph.Drama.RecordCut(ctx, caller, dramaapi.RecordCutRequest{
		WorkID: imported.Work.ID, EpisodeID: episode.ID, Kind: dramaapi.CutFinal,
		AssetID: "drama-cut-asset", AssetVersion: 1, ResourceID: cutResource.ID, DurationMillis: 5000,
	}); err != nil {
		t.Fatalf("record drama cut: %v", err)
	}
	if referenced, err := g.graph.Drama.ResourceReferenced(ctx, cutResource.ID); err != nil || !referenced {
		t.Fatalf("drama ResourceReferenced(cut) = %v, %v; want true", referenced, err)
	}
	deleted, err = g.graph.Slice1.Assets.DeleteResources(ctx, userID, []string{cutResource.ID})
	if err != nil {
		t.Fatalf("delete drama-referenced resource: %v", err)
	}
	if len(deleted.Deleted) != 0 || len(deleted.Referenced) != 1 || deleted.Referenced[0] != cutResource.ID {
		t.Fatalf("delete drama-referenced = %+v; want referenced only", deleted)
	}
	if _, err := g.graph.Slice1.Assets.Resource(ctx, userID, cutResource.ID); err != nil {
		t.Fatalf("drama cut resource row disappeared: %v", err)
	}
	if _, err := g.objects.Read(ctx, cutResource.ObjectKey); err != nil {
		t.Fatalf("drama cut object bytes disappeared: %v", err)
	}

	// The export archive is referenced only by the package manifest's
	// zip_resource_id, never by an asset version: it must be protected too.
	pkg, err := g.graph.Drama.StartExport(ctx, caller, dramaapi.PackageManifest{
		WorkID: imported.Work.ID, Title: "Reference Gate Export",
	})
	if err != nil {
		t.Fatalf("start drama export: %v", err)
	}
	var exportView struct {
		ZipResourceID string `json:"zip_resource_id"`
	}
	if err := json.Unmarshal([]byte(pkg.ManifestJSON), &exportView); err != nil || exportView.ZipResourceID == "" {
		t.Fatalf("export manifest = %s err=%v", pkg.ManifestJSON, err)
	}
	if referenced, err := g.graph.Drama.ResourceReferenced(ctx, exportView.ZipResourceID); err != nil || !referenced {
		t.Fatalf("drama ResourceReferenced(export zip) = %v, %v; want true", referenced, err)
	}
	deleted, err = g.graph.Slice1.Assets.DeleteResources(ctx, userID, []string{exportView.ZipResourceID})
	if err != nil {
		t.Fatalf("delete drama export archive: %v", err)
	}
	if len(deleted.Deleted) != 0 || len(deleted.Referenced) != 1 || deleted.Referenced[0] != exportView.ZipResourceID {
		t.Fatalf("delete drama export archive = %+v; want referenced only", deleted)
	}
}
