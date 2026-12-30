package assembly

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	assetscap "bashart/backend/capability/assets"
	assetsapi "bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/api/contracttest"
	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
	dramaapi "bashart/backend/modules/drama/api"
)

// fakeFFmpegEnv turns the test binary itself into the configured ffmpeg
// executable for the object-storage render test. The helper needs no external
// media tool: it verifies the clip bytes handed to it and writes a deterministic
// output file, so the test proves the renderer read real object-storage bytes
// without depending on an ffmpeg installation.
const fakeFFmpegEnv = "BASHART_TEST_FAKE_FFMPEG_HELPER"

func TestMain(m *testing.M) {
	if os.Getenv(fakeFFmpegEnv) == "1" {
		os.Exit(runFakeFFmpeg(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func runFakeFFmpeg(args []string) int {
	var inputs []string
	for i := 0; i < len(args); i++ {
		if args[i] == "-i" && i+1 < len(args) {
			inputs = append(inputs, args[i+1])
			i++
		}
	}
	if len(inputs) == 0 || len(args) == 0 {
		fmt.Fprintln(os.Stderr, "fake ffmpeg: no input or output argument")
		return 2
	}
	for _, input := range inputs {
		data, err := os.ReadFile(input)
		if err != nil || len(data) == 0 {
			fmt.Fprintf(os.Stderr, "fake ffmpeg: input %q is not readable: %v\n", input, err)
			return 1
		}
		if strings.HasPrefix(input, "input-") && !bytes.Contains(data, []byte("OFFLOADED-CLIP-BYTES")) {
			fmt.Fprintf(os.Stderr, "fake ffmpeg: input %q lacks the object-storage clip marker\n", input)
			return 1
		}
	}
	out := args[len(args)-1]
	if err := os.WriteFile(out, []byte("ftypFAKE-RENDER-OUTPUT"), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "fake ffmpeg: write %q: %v\n", out, err)
		return 1
	}
	return 0
}

func fakeFFmpegExecutable(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		t.Fatalf("resolve test executable for the fake ffmpeg: %v", err)
	}
	return exe
}

// dramaReadCountingObjects wraps the object-storage port and counts reads so a
// test can prove the bytes came from there, not from the local fallback.
type dramaReadCountingObjects struct {
	assetsapi.Objects
	reads int
}

func (o *dramaReadCountingObjects) Read(ctx context.Context, key string) ([]byte, error) {
	o.reads++
	return o.Objects.Read(ctx, key)
}

type dramaReadCountingLocal struct {
	assetsapi.Local
	reads int
}

func (l *dramaReadCountingLocal) Read(ctx context.Context, path string) ([]byte, error) {
	l.reads++
	return l.Local.Read(ctx, path)
}

// dramaAssetsFixture is a real assets.Module over the contract fake's separate
// local-disk and object-store maps, plus the shared Drama linker. Nothing here
// stubs the assets read: the real ReadResource implementation selects the store.
type dramaAssetsFixture struct {
	t       *testing.T
	ctx     context.Context
	fake    *contracttest.Fake
	objects *dramaReadCountingObjects
	local   *dramaReadCountingLocal
	module  *assetscap.Module
	linker  *dramaAssetLinker
}

func newDramaAssetsFixture(t *testing.T) *dramaAssetsFixture {
	t.Helper()
	fake, deps := contracttest.NewFake()
	objects := &dramaReadCountingObjects{Objects: deps.Objects}
	local := &dramaReadCountingLocal{Local: deps.Local}
	deps.Objects = objects
	deps.Local = local
	module, err := assetscap.New(deps)
	if err != nil {
		t.Fatalf("new assets module: %v", err)
	}
	return &dramaAssetsFixture{
		t: t, ctx: context.Background(), fake: fake, objects: objects, local: local,
		module: module, linker: &dramaAssetLinker{assets: module},
	}
}

// putOffloaded stores bytes through the object store and switches the resource
// row to object_storage, leaving no local file copy behind.
func (f *dramaAssetsFixture) putOffloaded(uploadKey, objectKey string, data []byte) assetsapi.Resource {
	f.t.Helper()
	resource, err := f.module.PutBytes(f.ctx, assetsapi.UploadRequest{
		UserID: "owner", UploadKey: uploadKey, Kind: "video", ObjectKey: objectKey,
	}, data)
	if err != nil {
		f.t.Fatalf("put offloaded resource %s: %v", uploadKey, err)
	}
	switched, err := f.fake.SwitchResourceToObjectStorage(f.ctx, "owner", resource.ID, resource.ObjectKey, f.fake.NowTime)
	if err != nil || !switched {
		f.t.Fatalf("switch resource %s to object storage = %v, %v", resource.ID, switched, err)
	}
	if _, ok := f.fake.LocalFiles[resource.ObjectKey]; ok {
		f.t.Fatalf("test bug: offloaded resource %s has a local file", resource.ID)
	}
	return resource
}

// TestPlatformDrama_ObjectStorageRenderExportImport is the end-to-end storage
// location proof: rendered clips, exported cuts and the exported ZIP all live in
// object storage with no local files, yet the production renderer, packager and
// ReadResource succeed because reads follow the resource's StorageLocation.
func TestPlatformDrama_ObjectStorageRenderExportImport(t *testing.T) {
	fx := newDramaAssetsFixture(t)
	ctx := fx.ctx
	clip1 := fx.putOffloaded("render-clip-1", "drama/clip-1.mp4", []byte("ftypOFFLOADED-CLIP-BYTES-ONE"))
	clip2 := fx.putOffloaded("render-clip-2", "drama/clip-2.mp4", []byte("ftypOFFLOADED-CLIP-BYTES-TWO"))

	// ReadResource itself: object bytes with no local file.
	if data, err := fx.module.ReadResource(ctx, "owner", clip1.ID); err != nil || !bytes.Contains(data, []byte("OFFLOADED-CLIP-BYTES")) {
		t.Fatalf("ReadResource offloaded clip = %q, %v", data, err)
	}
	if fx.objects.reads != 1 || fx.local.reads != 0 {
		t.Fatalf("ReadResource port reads: object=%d local=%d, want 1/0", fx.objects.reads, fx.local.reads)
	}

	t.Setenv(fakeFFmpegEnv, "1")
	renderer := &platformDramaRenderer{
		assets: fx.module, linker: fx.linker, ffmpeg: fakeFFmpegExecutable(t),
	}
	renderReq := dramaapi.RenderRequest{
		Caller: dramaapi.Caller{UserID: "owner"}, OwnerUserID: "owner",
		WorkID: "work-render", EpisodeID: "ep-1", AspectRatio: "9:16",
		OutputName: "Rendered final", TargetDurationMillis: 2400,
		Clips: []dramaapi.RenderClip{
			{ShotID: "shot-1", Index: 1, AssetID: "clip-asset-1", AssetVersion: 1, ResourceID: clip1.ID, DurationMillis: 1200},
			{ShotID: "shot-2", Index: 2, AssetID: "clip-asset-2", AssetVersion: 1, ResourceID: clip2.ID, DurationMillis: 1200},
		},
	}
	rendered, err := renderer.Render(ctx, renderReq)
	if err != nil {
		t.Fatalf("render from object-storage clips: %v", err)
	}
	if rendered.AssetID == "" || rendered.AssetVersion <= 0 || rendered.ResourceID == "" || rendered.Bytes <= 0 {
		t.Fatalf("render result = %+v", rendered)
	}
	// Two offloaded clip reads through the object port; no local read anywhere.
	if fx.objects.reads != 3 || fx.local.reads != 0 {
		t.Fatalf("after render port reads: object=%d local=%d, want 3/0", fx.objects.reads, fx.local.reads)
	}
	finalRow, err := fx.module.Resource(ctx, "owner", rendered.ResourceID)
	if err != nil {
		t.Fatalf("render final resource: %v", err)
	}
	finalBytes := fx.fake.Objects[finalRow.ObjectKey]
	if !bytes.Contains(finalBytes, []byte("FAKE-RENDER-OUTPUT")) {
		t.Fatalf("stored final bytes = %q, want the fake ffmpeg output", finalBytes)
	}
	linked, err := fx.module.AssetVersionByResource(ctx, "owner", rendered.ResourceID)
	if err != nil || linked.AssetID != rendered.AssetID || int(linked.Version) != rendered.AssetVersion || linked.ResourceID != rendered.ResourceID {
		t.Fatalf("final asset link = %+v, %v; render result = %+v", linked, err, rendered)
	}
	asset, err := fx.module.Get(ctx, "owner", rendered.AssetID)
	if err != nil || asset.Name != "Rendered final" || asset.Kind != "video" || asset.OwnerUserID != "owner" {
		t.Fatalf("final asset = %+v, %v", asset, err)
	}

	// A repeated render of the same clips reuses both the stored output and the
	// single linked asset version through the shared linker.
	again, err := renderer.Render(ctx, renderReq)
	if err != nil || again.AssetID != rendered.AssetID || again.AssetVersion != rendered.AssetVersion ||
		again.ResourceID != rendered.ResourceID {
		t.Fatalf("replayed render = %+v, %v; want %+v", again, err, rendered)
	}
	if len(fx.fake.Assets) != 1 || len(fx.fake.Versions) != 1 {
		t.Fatalf("replayed render created duplicate catalog rows: assets=%d versions=%d", len(fx.fake.Assets), len(fx.fake.Versions))
	}
	if fx.local.reads != 0 {
		t.Fatalf("local reads after render = %d, want 0", fx.local.reads)
	}

	// The renderer stores its output locally; offload the final cut before the
	// export so the packager has to read it from object storage too.
	switchedFinal, err := fx.fake.SwitchResourceToObjectStorage(ctx, "owner", finalRow.ID, finalRow.ObjectKey, fx.fake.NowTime)
	if err != nil || !switchedFinal {
		t.Fatalf("switch rendered final to object storage = %v, %v", switchedFinal, err)
	}

	packager := &platformDramaPackager{assets: fx.module}
	exportReq := dramaapi.ExportRequest{
		Caller: dramaapi.Caller{UserID: "owner"},
		Work:   dramaapi.Work{ID: "work-export", OwnerUserID: "owner", Settings: dramaapi.WorkSettings{Title: "Export Flow"}},
		Manifest: dramaapi.PackageManifest{
			WorkID: "work-export", Title: "Export Flow", EpisodeIDs: []string{"ep-1"},
		},
		Assets: []dramaapi.ExportAssetRef{{
			AssetID: rendered.AssetID, AssetVersion: rendered.AssetVersion,
			ResourceID: rendered.ResourceID, Kind: "video", Role: "final",
		}},
	}
	objectsBeforeExport := fx.objects.reads
	exported, err := packager.Export(ctx, exportReq)
	if err != nil {
		t.Fatalf("export cut from object storage: %v", err)
	}
	if exported.ZipResourceID == "" || exported.ZipBytes <= 0 || exported.ManifestJSON == "" {
		t.Fatalf("export result = %+v", exported)
	}
	if fx.objects.reads != objectsBeforeExport+1 || fx.local.reads != 0 {
		t.Fatalf("export port reads: object=%d (want +1) local=%d", fx.objects.reads, fx.local.reads)
	}

	// Offload the exported ZIP itself before importing it.
	zipRow, err := fx.module.Resource(ctx, "owner", exported.ZipResourceID)
	if err != nil {
		t.Fatalf("export zip resource: %v", err)
	}
	switched, err := fx.fake.SwitchResourceToObjectStorage(ctx, "owner", zipRow.ID, zipRow.ObjectKey, fx.fake.NowTime)
	if err != nil || !switched {
		t.Fatalf("switch export zip to object storage = %v, %v", switched, err)
	}
	if _, ok := fx.fake.LocalFiles[zipRow.ObjectKey]; ok {
		t.Fatal("test bug: export zip has a local file")
	}
	importReq := dramaapi.ImportRequest{
		Caller:      dramaapi.Caller{UserID: "owner"},
		Manifest:    dramaapi.PackageManifest{Title: "Imported", SourceResourceID: exported.ZipResourceID},
		ZipResource: exported.ZipResourceID,
	}
	objectsBeforeImport := fx.objects.reads
	_, importErr := packager.Import(ctx, importReq)
	// Content restoration is intentionally unsupported; the archive must first
	// be read from object storage and validated.
	if importErr == nil || !errors.Is(importErr, dramaapi.ErrUnavailable) || !strings.Contains(importErr.Error(), "archive validated") {
		t.Fatalf("import offloaded zip = %v, want validated-then-unsupported ErrUnavailable", importErr)
	}
	if fx.objects.reads != objectsBeforeImport+1 || fx.local.reads != 0 {
		t.Fatalf("import port reads: object=%d (want +1) local=%d", fx.objects.reads, fx.local.reads)
	}
}

// A missing object with no local copy must fail closed instead of falling back.
func TestPlatformDrama_ObjectStorageMissingBytesFailClosed(t *testing.T) {
	fx := newDramaAssetsFixture(t)
	ctx := fx.ctx
	clip := fx.putOffloaded("missing-object", "drama/missing.mp4", []byte("ftypOFFLOADED-CLIP-BYTES-MISSING"))
	delete(fx.fake.Objects, clip.ObjectKey)
	renderer := &platformDramaRenderer{
		assets: fx.module, linker: fx.linker, ffmpeg: fakeFFmpegExecutable(t),
	}
	_, err := renderer.Render(ctx, dramaapi.RenderRequest{
		Caller: dramaapi.Caller{UserID: "owner"}, OwnerUserID: "owner",
		WorkID: "work-missing", EpisodeID: "ep-1",
		Clips: []dramaapi.RenderClip{
			{ResourceID: clip.ID, AssetID: "asset-1", AssetVersion: 1},
			{ResourceID: clip.ID, AssetID: "asset-1", AssetVersion: 1},
		},
	})
	if err == nil || !errors.Is(err, dramaapi.ErrUnavailable) {
		t.Fatalf("render with missing object bytes = %v, want ErrUnavailable", err)
	}
	if fx.local.reads != 0 {
		t.Fatalf("missing object fell back to local reads: %d", fx.local.reads)
	}
	packager := &platformDramaPackager{assets: fx.module}
	_, err = packager.Export(ctx, dramaapi.ExportRequest{
		Caller:   dramaapi.Caller{UserID: "owner"},
		Work:     dramaapi.Work{ID: "work-export", OwnerUserID: "owner"},
		Manifest: dramaapi.PackageManifest{WorkID: "work-export"},
		Assets:   []dramaapi.ExportAssetRef{{ResourceID: clip.ID}},
	})
	if err == nil || !errors.Is(err, dramaapi.ErrUnavailable) {
		t.Fatalf("export with missing object bytes = %v, want ErrUnavailable", err)
	}
}

// dramaFailureAssets wraps the real assets module to inject one catalog failure
// while keeping every other method (and the real storage read) intact.
type dramaFailureAssets struct {
	*assetscap.Module
	createErr   error
	addErr      error
	lookupErr   error
	resourceErr error
}

func (a *dramaFailureAssets) Create(ctx context.Context, ownerUserID, folderID, name, kind string) (assetsapi.Asset, error) {
	if a.createErr != nil {
		return assetsapi.Asset{}, a.createErr
	}
	return a.Module.Create(ctx, ownerUserID, folderID, name, kind)
}

func (a *dramaFailureAssets) AddVersion(ctx context.Context, ownerUserID, assetID, resourceID string) (assetsapi.AssetVersion, error) {
	if a.addErr != nil {
		return assetsapi.AssetVersion{}, a.addErr
	}
	return a.Module.AddVersion(ctx, ownerUserID, assetID, resourceID)
}

func (a *dramaFailureAssets) AssetVersionByResource(ctx context.Context, ownerUserID, resourceID string) (assetsapi.AssetVersion, error) {
	if a.lookupErr != nil {
		return assetsapi.AssetVersion{}, a.lookupErr
	}
	return a.Module.AssetVersionByResource(ctx, ownerUserID, resourceID)
}

func (a *dramaFailureAssets) Resource(ctx context.Context, userID, resourceID string) (assetsapi.Resource, error) {
	if a.resourceErr != nil {
		return assetsapi.Resource{}, a.resourceErr
	}
	return a.Module.Resource(ctx, userID, resourceID)
}

// The render executor must surface a final-link failure instead of returning a
// result with an empty AssetID.
func TestPlatformDrama_RenderSurfacesLinkFailure(t *testing.T) {
	fx := newDramaAssetsFixture(t)
	ctx := fx.ctx
	clip := fx.putOffloaded("render-link-fail", "drama/link-fail.mp4", []byte("ftypOFFLOADED-CLIP-BYTES-FAIL"))
	linkErr := errors.New("catalog create failed")
	failing := &dramaFailureAssets{Module: fx.module, createErr: linkErr}
	renderer := &platformDramaRenderer{
		assets: failing, linker: &dramaAssetLinker{assets: failing}, ffmpeg: fakeFFmpegExecutable(t),
	}
	t.Setenv(fakeFFmpegEnv, "1")
	result, err := renderer.Render(ctx, dramaapi.RenderRequest{
		Caller: dramaapi.Caller{UserID: "owner"}, OwnerUserID: "owner",
		WorkID: "work-link-fail", EpisodeID: "ep-1",
		Clips: []dramaapi.RenderClip{
			{ResourceID: clip.ID, AssetID: "clip-asset", AssetVersion: 1},
			{ResourceID: clip.ID, AssetID: "clip-asset", AssetVersion: 1},
		},
	})
	if err == nil || !errors.Is(err, dramaapi.ErrUnavailable) || !errors.Is(err, linkErr) {
		t.Fatalf("render link failure = %v, want ErrUnavailable wrapping %v", err, linkErr)
	}
	if result.AssetID != "" {
		t.Fatalf("failed render fabricated asset id %q", result.AssetID)
	}
	if len(fx.fake.Assets) != 0 || len(fx.fake.Versions) != 0 {
		t.Fatalf("failed render left catalog rows: assets=%d versions=%d", len(fx.fake.Assets), len(fx.fake.Versions))
	}
}

// snapshotTestIdentity implements identitySubjectReader for the task adapter.
type snapshotTestIdentity struct {
	err error
}

func (s snapshotTestIdentity) TaskPrincipal(_ context.Context, userID string) (identityapi.Principal, error) {
	if s.err != nil {
		return identityapi.Principal{}, s.err
	}
	return identityapi.Principal{UserID: userID}, nil
}

// snapshotTestTasks implements dramaTaskGateway and returns one fixed snapshot.
type snapshotTestTasks struct {
	snapshot taskapi.TaskSnapshot
	err      error
	calls    int
}

func (s *snapshotTestTasks) SubmitForPrincipal(context.Context, taskapi.Principal, taskapi.Submission) (taskapi.Handle, error) {
	return taskapi.Handle{}, errors.New("unexpected SubmitForPrincipal")
}

func (s *snapshotTestTasks) QuoteTask(context.Context, taskapi.Principal, taskapi.Target, taskapi.Intent) (taskapi.TaskQuote, error) {
	return taskapi.TaskQuote{}, errors.New("unexpected QuoteTask")
}

func (s *snapshotTestTasks) Snapshot(_ context.Context, _ taskapi.Principal, taskID string) (taskapi.TaskSnapshot, error) {
	s.calls++
	if s.err != nil {
		return taskapi.TaskSnapshot{}, s.err
	}
	snapshot := s.snapshot
	snapshot.ID = taskID
	return snapshot, nil
}

func newSnapshotDramaTasks(fx *dramaAssetsFixture, resourceID, kind string, linker *dramaAssetLinker) (*platformDramaTasks, *snapshotTestTasks) {
	tasks := &snapshotTestTasks{snapshot: taskapi.TaskSnapshot{
		UserID: "owner",
		Execution: taskapi.Execution{
			Status: "succeeded",
		},
		Billing: taskapi.Billing{OrderID: "order-1", Status: "settled"},
		Resources: []taskapi.TaskResource{
			{ID: resourceID, Kind: kind, Role: "output", Name: "Generated clip"},
			{ID: "text-doc-1", Kind: "text", Role: "document"},
		},
	}}
	return &platformDramaTasks{
		identity: snapshotTestIdentity{}, tasks: tasks, linker: linker,
	}, tasks
}

// TestPlatformDrama_TaskSnapshotLinksGeneratedMedia proves the shared linker is
// used by the task snapshot path: media resources get a real asset version and
// duration, replayed snapshots reuse it, and non-media resources stay unlinked.
func TestPlatformDrama_TaskSnapshotLinksGeneratedMedia(t *testing.T) {
	fx := newDramaAssetsFixture(t)
	ctx := fx.ctx
	digest := []byte("generated-clip-bytes")
	resource, err := fx.module.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: "owner", UploadKey: "snapshot-generated-1", Kind: "video", ObjectKey: "drama/generated-1.mp4",
	}, digest)
	if err != nil {
		t.Fatalf("put generated resource: %v", err)
	}
	row := fx.fake.Resources["owner|snapshot-generated-1"]
	row.DurationMillis = 4321
	fx.fake.Resources["owner|snapshot-generated-1"] = row

	adapter, tasks := newSnapshotDramaTasks(fx, resource.ID, "video", fx.linker)
	view, err := adapter.Snapshot(ctx, dramaapi.Caller{UserID: "owner"}, "task-1")
	if err != nil {
		t.Fatalf("snapshot with generated media: %v", err)
	}
	if tasks.calls != 1 || view.TaskID != "task-1" || view.Status != "succeeded" || view.OrderID != "order-1" {
		t.Fatalf("task view = %+v calls=%d", view, tasks.calls)
	}
	if len(view.Resources) != 2 {
		t.Fatalf("task resources = %+v, want 2", view.Resources)
	}
	media := view.Resources[0]
	if media.AssetID == "" || media.AssetVersion != 1 || media.ResourceID != resource.ID || media.DurationMillis != 4321 {
		t.Fatalf("linked media resource = %+v", media)
	}
	if view.Resources[1].AssetID != "" || view.Resources[1].AssetVersion != 0 {
		t.Fatalf("non-media resource was linked: %+v", view.Resources[1])
	}
	if len(fx.fake.Assets) != 1 || len(fx.fake.Versions) != 1 {
		t.Fatalf("catalog rows assets=%d versions=%d, want 1/1", len(fx.fake.Assets), len(fx.fake.Versions))
	}
	asset := fx.fake.Assets[media.AssetID]
	if asset.Name != "Task output "+resource.ID || asset.Kind != "video" || asset.OwnerUserID != "owner" {
		t.Fatalf("linked asset = %+v", asset)
	}

	replay, err := adapter.Snapshot(ctx, dramaapi.Caller{UserID: "owner"}, "task-1")
	if err != nil || len(replay.Resources) != 2 || replay.Resources[0].AssetID != media.AssetID ||
		replay.Resources[0].AssetVersion != media.AssetVersion || replay.Resources[0].DurationMillis != 4321 {
		t.Fatalf("replayed snapshot = %+v, %v", replay, err)
	}
	if len(fx.fake.Assets) != 1 || len(fx.fake.Versions) != 1 {
		t.Fatalf("snapshot replay created duplicate catalog rows: assets=%d versions=%d", len(fx.fake.Assets), len(fx.fake.Versions))
	}
}

// TestPlatformDrama_TaskSnapshotLinkFailureIsNotSwallowed proves Snapshot
// returns link failures (with their classification) instead of a view with an
// empty AssetID.
func TestPlatformDrama_TaskSnapshotLinkFailureIsNotSwallowed(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name    string
		mutate  func(*dramaFailureAssets)
		wantErr error
	}{
		{
			name:    "create_failure",
			mutate:  func(a *dramaFailureAssets) { a.createErr = errors.New("catalog create failed") },
			wantErr: dramaapi.ErrUnavailable,
		},
		{
			name:    "add_version_failure",
			mutate:  func(a *dramaFailureAssets) { a.addErr = errors.New("catalog add version failed") },
			wantErr: dramaapi.ErrUnavailable,
		},
		{
			name: "lookup_unavailable",
			mutate: func(a *dramaFailureAssets) {
				a.lookupErr = fmt.Errorf("%w: catalog down", assetsapi.ErrStoreUnavailable)
			},
			wantErr: dramaapi.ErrUnavailable,
		},
		{
			name:    "resource_disappeared",
			mutate:  func(a *dramaFailureAssets) { a.resourceErr = fmt.Errorf("%w: resource gone", assetsapi.ErrNotFound) },
			wantErr: dramaapi.ErrNotFound,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fx := newDramaAssetsFixture(t)
			resource, err := fx.module.PutBytes(ctx, assetsapi.UploadRequest{
				UserID: "owner", UploadKey: "snapshot-link-fail", Kind: "video", ObjectKey: "drama/link-fail.mp4",
			}, []byte("generated-clip-bytes"))
			if err != nil {
				t.Fatalf("put generated resource: %v", err)
			}
			failing := &dramaFailureAssets{Module: fx.module}
			tc.mutate(failing)
			adapter, _ := newSnapshotDramaTasks(fx, resource.ID, "video", &dramaAssetLinker{assets: failing})
			view, err := adapter.Snapshot(ctx, dramaapi.Caller{UserID: "owner"}, "task-1")
			if err == nil {
				t.Fatalf("Snapshot returned nil error with view %+v; link failure was swallowed", view)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Snapshot error = %v, want errors.Is(%v)", err, tc.wantErr)
			}
			if len(view.Resources) != 0 {
				t.Fatalf("failed Snapshot returned partial resources: %+v", view.Resources)
			}
		})
	}
}

// The renderer and the task snapshot path share one linker object, so a
// resource linked by one is reused by the other without a second catalog row.
func TestPlatformDrama_SharedLinkerIsReusedAcrossTaskAndRenderer(t *testing.T) {
	fx := newDramaAssetsFixture(t)
	ctx := fx.ctx
	resource, err := fx.module.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: "owner", UploadKey: "shared-linker", Kind: "video", ObjectKey: "drama/shared.mp4",
	}, []byte("ftypOFFLOADED-CLIP-BYTES-SHARED"))
	if err != nil {
		t.Fatalf("put resource: %v", err)
	}
	adapter, _ := newSnapshotDramaTasks(fx, resource.ID, "video", fx.linker)
	view, err := adapter.Snapshot(ctx, dramaapi.Caller{UserID: "owner"}, "task-shared")
	if err != nil || len(view.Resources) == 0 || view.Resources[0].AssetID == "" {
		t.Fatalf("snapshot link = %+v, %v", view, err)
	}
	// The renderer's linker is the same instance; linking the same resource under
	// another name must reuse the existing version.
	version, _, err := fx.linker.Link(ctx, "owner", resource.ID, "Renderer final", "video")
	if err != nil || version.AssetID != view.Resources[0].AssetID || int(version.Version) != view.Resources[0].AssetVersion {
		t.Fatalf("renderer-side link = %+v, %v; snapshot = %+v", version, err, view.Resources[0])
	}
	if len(fx.fake.Assets) != 1 || len(fx.fake.Versions) != 1 {
		t.Fatalf("shared linker created duplicates: assets=%d versions=%d", len(fx.fake.Assets), len(fx.fake.Versions))
	}
}
