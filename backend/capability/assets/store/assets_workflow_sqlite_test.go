package store_test

// Assets workflow acceptance tests: catalog write side + owner scoping, the real
// DB -> probe -> update backfill, the storage-location switch of a successful
// offload and the retained-local-copy budget. Every row asserted here lives in a
// real SQLite database built by the real migration executor; only the non-DB
// ports (objects/local/KV/clock/ids/refs) come from the contracttest fake.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"testing"
	"time"

	assets "bashart/backend/capability/assets"
	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/offload"
)

func sampleMP4Bytes(codec string) []byte {
	u16 := func(v uint16) []byte { b := make([]byte, 2); binary.BigEndian.PutUint16(b, v); return b }
	u32 := func(v uint32) []byte { b := make([]byte, 4); binary.BigEndian.PutUint32(b, v); return b }
	box := func(typ string, parts ...[]byte) []byte {
		var body []byte
		for _, p := range parts {
			body = append(body, p...)
		}
		out := make([]byte, 8, 8+len(body))
		binary.BigEndian.PutUint32(out[:4], uint32(8+len(body)))
		copy(out[4:8], typ)
		return append(out, body...)
	}
	mvhd := make([]byte, 100)
	binary.BigEndian.PutUint32(mvhd[12:16], 1000)
	binary.BigEndian.PutUint32(mvhd[16:20], 5000)
	tkhd := make([]byte, 84)
	binary.BigEndian.PutUint32(tkhd[76:80], uint32(640)<<16)
	binary.BigEndian.PutUint32(tkhd[80:84], uint32(480)<<16)
	hdlr := make([]byte, 12)
	copy(hdlr[8:12], "vide")
	entry := make([]byte, 78)
	copy(entry[24:26], u16(640))
	copy(entry[26:28], u16(480))
	stsd := append([]byte{0, 0, 0, 0}, u32(1)...)
	stsd = append(stsd, box(codec, entry)...)
	moov := box("moov",
		box("mvhd", mvhd),
		box("trak", box("tkhd", tkhd), box("mdia", box("hdlr", hdlr), box("minf", box("stbl", box("stsd", stsd))))),
	)
	out := box("ftyp", []byte("isom"), u32(0), []byte("isom"))
	out = append(out, moov...)
	return append(out, box("mdat", make([]byte, 32))...)
}

func samplePNGBytes(t *testing.T, width, height int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

// TestPin_AfterAddVersion: the catalog write side exists, so Pin can succeed on
// a version written through AddVersion. AddRepresentation attaches a derivative
// that Pin returns, a second AddVersion gets version 2, and folders are real
// rows that Create can bind to.
func TestPin_AfterAddVersion(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	fx.grant("u1", 1<<20)

	resource, err := fx.module.RegisterDirect(ctx, assets.UploadRequest{
		UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: assets.IngestDirect,
	})
	if err != nil {
		t.Fatalf("register resource: %v", err)
	}
	folder, err := fx.module.CreateFolder(ctx, "u1", "", "covers")
	if err != nil {
		t.Fatalf("create folder: %v", err)
	}
	if folder.ID == "" || folder.OwnerUserID != "u1" || folder.Name != "covers" {
		t.Fatalf("folder = %+v", folder)
	}
	asset, err := fx.module.Create(ctx, "u1", folder.ID, "hero.png", "image")
	if err != nil {
		t.Fatalf("create asset: %v", err)
	}
	if asset.FolderID != folder.ID {
		t.Fatalf("asset folder = %q, want %q", asset.FolderID, folder.ID)
	}

	first, err := fx.module.AddVersion(ctx, "u1", asset.ID, resource.ID)
	if err != nil {
		t.Fatalf("add version: %v", err)
	}
	if first.ID == "" || first.AssetID != asset.ID || first.Version != 1 || first.ResourceID != resource.ID {
		t.Fatalf("first version = %+v", first)
	}
	rep, err := fx.module.AddRepresentation(ctx, "u1", first.ID, "thumbnail", resource.ID)
	if err != nil {
		t.Fatalf("add representation: %v", err)
	}
	if rep.ID == "" || rep.AssetVersionID != first.ID || rep.Kind != "thumbnail" || rep.ResourceID != resource.ID {
		t.Fatalf("representation = %+v", rep)
	}

	pinned, err := fx.module.Pin(ctx, "u1", asset.ID, 1)
	if err != nil {
		t.Fatalf("pin version 1: %v", err)
	}
	if pinned.ID != first.ID || pinned.ResourceID != resource.ID || len(pinned.Representations) != 1 {
		t.Fatalf("pinned = %+v", pinned)
	}
	if pinned.Representations[0].Kind != "thumbnail" || pinned.Representations[0].ResourceID != resource.ID {
		t.Fatalf("pinned representations = %+v", pinned.Representations)
	}

	second, err := fx.module.AddVersion(ctx, "u1", asset.ID, resource.ID)
	if err != nil {
		t.Fatalf("add second version: %v", err)
	}
	if second.Version != 2 || second.ID == first.ID {
		t.Fatalf("second version = %+v", second)
	}
	if _, err := fx.module.Pin(ctx, "u1", asset.ID, 1); err != nil {
		t.Fatalf("pin version 1 after adding version 2: %v", err)
	}
	if got, err := fx.module.Pin(ctx, "u1", asset.ID, 2); err != nil || got.Version != 2 {
		t.Fatalf("pin version 2 = %+v, %v", got, err)
	}
	if _, err := fx.module.Pin(ctx, "u1", asset.ID, 3); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("pin missing version 3 = %v, want ErrNotFound", err)
	}
	if n := fx.count(`SELECT COUNT(*) FROM asset_versions WHERE asset_id = ?`, asset.ID); n != 2 {
		t.Fatalf("version rows = %d, want 2", n)
	}
	if n := fx.count(`SELECT COUNT(*) FROM asset_representations WHERE asset_version_id = ?`, first.ID); n != 1 {
		t.Fatalf("representation rows = %d, want 1", n)
	}
}

// TestCatalog_OwnerScoped: Get, Pin, AddVersion, AddRepresentation and folder
// binding are all owner scoped. A foreign asset/folder/version is ErrNotFound,
// never confirmed to exist, and writes pointing at a foreign resource fail.
func TestCatalog_OwnerScoped(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	now := fx.fake.NowTime
	for _, r := range []assets.Resource{
		{ID: "r1", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/r1", StoredBytes: 10, IngestMode: "direct", UploadKey: "k1", CreatedAt: now},
		{ID: "r2", UserID: "u2", Kind: "image", ObjectKey: "objects/u2/r2", StoredBytes: 10, IngestMode: "direct", UploadKey: "k2", CreatedAt: now},
	} {
		if err := fx.store.InsertResource(ctx, r); err != nil {
			t.Fatalf("seed resource %s: %v", r.ID, err)
		}
	}
	asset, err := fx.module.Create(ctx, "u1", "", "mine", "image")
	if err != nil {
		t.Fatalf("create asset: %v", err)
	}
	version, err := fx.module.AddVersion(ctx, "u1", asset.ID, "r1")
	if err != nil {
		t.Fatalf("add version: %v", err)
	}
	folder, err := fx.module.CreateFolder(ctx, "u1", "", "private-folder")
	if err != nil {
		t.Fatalf("create folder: %v", err)
	}

	if _, err := fx.module.Get(ctx, "u2", asset.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign Get = %v, want ErrNotFound", err)
	}
	if _, err := fx.module.Pin(ctx, "u2", asset.ID, 1); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign Pin = %v, want ErrNotFound", err)
	}
	if _, err := fx.module.AddVersion(ctx, "u2", asset.ID, "r2"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign AddVersion = %v, want ErrNotFound", err)
	}
	if _, err := fx.module.AddRepresentation(ctx, "u2", version.ID, "thumbnail", "r2"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign AddRepresentation = %v, want ErrNotFound", err)
	}
	// A foreign resource cannot be bound by the owner of the asset either.
	if _, err := fx.module.AddVersion(ctx, "u1", asset.ID, "r2"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("AddVersion with a foreign resource = %v, want ErrNotFound", err)
	}
	if _, err := fx.module.AddRepresentation(ctx, "u1", version.ID, "thumbnail", "r2"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("AddRepresentation with a foreign resource = %v, want ErrNotFound", err)
	}
	// A folder of another user cannot be used as a parent or as Create's folder.
	if _, err := fx.module.CreateFolder(ctx, "u2", folder.ID, "child"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("CreateFolder under a foreign parent = %v, want ErrNotFound", err)
	}
	if _, err := fx.module.Create(ctx, "u2", folder.ID, "x", "image"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("Create in a foreign folder = %v, want ErrNotFound", err)
	}
	// The owner still reads and pins its own asset.
	if got, err := fx.module.Get(ctx, "u1", asset.ID); err != nil || got.ID != asset.ID {
		t.Fatalf("owned Get = %+v, %v", got, err)
	}
	if got, err := fx.module.Pin(ctx, "u1", asset.ID, 1); err != nil || got.ID != version.ID {
		t.Fatalf("owned Pin = %+v, %v", got, err)
	}
	if n := fx.count(`SELECT COUNT(*) FROM asset_versions WHERE asset_id = ?`, asset.ID); n != 1 {
		t.Fatalf("foreign writes leaked version rows: %d", n)
	}
}

// TestProbe_BackfillUpdatesRows: BackfillProbe reads unprobed rows from the DB,
// probes their stored bytes and writes width/height/codec/needs-transcode back.
// A probe failure is recorded and not retried; once the rows are stamped the
// next sweep has nothing left to update.
func TestProbe_BackfillUpdatesRows(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	now := fx.fake.NowTime

	videoBytes := sampleMP4Bytes("hvc1")
	imageBytes := samplePNGBytes(t, 64, 48)
	for _, row := range []assets.Resource{
		{ID: "r-video", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/r-video", StoredBytes: int64(len(videoBytes)), IngestMode: "direct", UploadKey: "k-video", CreatedAt: now},
		{ID: "r-image", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/r-image", StoredBytes: int64(len(imageBytes)), IngestMode: "direct", UploadKey: "k-image", CreatedAt: now},
		{ID: "r-bad", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/r-bad", StoredBytes: 16, IngestMode: "direct", UploadKey: "k-bad", CreatedAt: now},
	} {
		if err := fx.store.InsertResource(ctx, row); err != nil {
			t.Fatalf("seed %s: %v", row.ID, err)
		}
	}
	// The probe backfill reads final-object bytes through the Objects port.
	fx.fake.Objects["objects/u1/r-video"] = videoBytes
	fx.fake.Objects["objects/u1/r-image"] = imageBytes
	fx.fake.Objects["objects/u1/r-bad"] = []byte("not a real media file")

	updated, err := fx.module.BackfillProbe(ctx, "owner-a")
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if updated != 2 {
		t.Fatalf("updated rows = %d, want 2 (video + image; bad media records an error)", updated)
	}

	video, err := fx.store.Resource(ctx, "u1", "r-video")
	if err != nil {
		t.Fatalf("read video row: %v", err)
	}
	if video.Container != "mp4:isom" || video.VideoCodec != "hvc1" || video.Width != 640 || video.Height != 480 ||
		video.DurationMillis != 5000 || !video.FastStart || !video.NeedsTranscode {
		t.Fatalf("probed video row = %+v", video)
	}
	if !video.ProbedAt.Equal(now) || video.ProbeError != "" {
		t.Fatalf("video probe stamp = %v / %q", video.ProbedAt, video.ProbeError)
	}

	imageRow, err := fx.store.Resource(ctx, "u1", "r-image")
	if err != nil {
		t.Fatalf("read image row: %v", err)
	}
	if imageRow.Container != "image:png" || imageRow.Width != 64 || imageRow.Height != 48 || imageRow.ProbedAt.IsZero() {
		t.Fatalf("probed image row = %+v", imageRow)
	}

	bad, err := fx.store.Resource(ctx, "u1", "r-bad")
	if err != nil {
		t.Fatalf("read bad row: %v", err)
	}
	if bad.ProbeError == "" || bad.ProbedAt.IsZero() {
		t.Fatalf("media failure not recorded: %+v", bad)
	}
	if raw := fx.count(`SELECT COUNT(*) FROM resources WHERE probed_at = ''`); raw != 0 {
		t.Fatalf("rows left unprobed after the sweep: %d", raw)
	}

	// With the lease still held by the first owner the sweep is skipped; after
	// the lease is released and the rows are stamped there is nothing to do.
	if again, err := fx.module.BackfillProbe(ctx, "owner-b"); err != nil || again != 0 {
		t.Fatalf("backfill without the lease = %d, %v", again, err)
	}
	delete(fx.fake.KV, "assets:backfill:probe")
	if again, err := fx.module.BackfillProbe(ctx, "owner-b"); err != nil || again != 0 {
		t.Fatalf("second backfill = %d, %v; want 0", again, err)
	}
}

// TestOffload_SwitchesResourceLocation: a successful offload switches the
// resource row to object_storage (dropping the local-only playback copy), both
// in the immediate fallback path and in the outbox retry; the local copy stays
// counted until the retention sweep removes it.
func TestOffload_SwitchesResourceLocation(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	now := fx.fake.NowTime

	if err := fx.store.InsertResource(ctx, assets.Resource{
		ID: "r-direct", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/r-direct",
		StoredBytes: 1000, IngestMode: "store", PlaybackStatus: "ready", PlaybackObjectKey: "playback/r-direct",
		UploadKey: "k-direct", StorageLocation: assets.StorageLocationLocal, CreatedAt: now,
	}); err != nil {
		t.Fatalf("seed r-direct: %v", err)
	}
	fx.fake.LocalFiles["/var/lib/assets/r-direct"] = bytes.Repeat([]byte("d"), 1000)
	result, err := fx.module.OffloadLocal(ctx, offload.Request{
		UserID: "u1", ResourceID: "r-direct", ObjectKey: "objects/u1/r-direct",
		LocalPath: "/var/lib/assets/r-direct", Dir: "/var/lib/assets", Size: 1000,
	})
	if err != nil {
		t.Fatalf("offload local: %v", err)
	}
	if !result.Offloaded {
		t.Fatalf("result = %+v, want transferred", result)
	}
	if got := len(fx.fake.Objects["objects/u1/r-direct"]); got != 1000 {
		t.Fatalf("object bytes = %d, want 1000", got)
	}
	direct, err := fx.store.Resource(ctx, "u1", "r-direct")
	if err != nil {
		t.Fatalf("read switched row: %v", err)
	}
	if direct.StorageLocation != assets.StorageLocationObjectStorage {
		t.Fatalf("storage location = %q, want object_storage", direct.StorageLocation)
	}
	if direct.PlaybackStatus != "none" || direct.PlaybackObjectKey != "" {
		t.Fatalf("local playback copy not cleared: %+v", direct)
	}
	if raw := fx.count(`SELECT COUNT(*) FROM resource_offload_jobs WHERE resource_id = ? AND status = 'done' AND size = 1000`, "r-direct"); raw != 1 {
		t.Fatalf("done offload job rows = %d, want 1", raw)
	}
	if used, err := fx.store.LocalOffloadBytes(ctx); err != nil || used != 1000 {
		t.Fatalf("local offload bytes after transfer = %d, %v; want the retained copy still counted", used, err)
	}

	// A failed job reaches object storage through the Drain retry; that path must
	// switch the row too.
	if err := fx.store.InsertResource(ctx, assets.Resource{
		ID: "r-retry", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/r-retry",
		StoredBytes: 500, IngestMode: "store", PlaybackStatus: "ready", PlaybackObjectKey: "playback/r-retry",
		UploadKey: "k-retry", StorageLocation: assets.StorageLocationLocal, CreatedAt: now,
	}); err != nil {
		t.Fatalf("seed r-retry: %v", err)
	}
	fx.fake.LocalFiles["/var/lib/assets/r-retry"] = bytes.Repeat([]byte("r"), 500)
	if err := fx.store.EnqueueOffloadJob(ctx, api.OffloadJob{
		ID: "off-retry", ResourceID: "r-retry", UserID: "u1", LocalPath: "/var/lib/assets/r-retry",
		Size: 500, Status: "failed", Attempts: 1, NextAttemptAt: now,
	}); err != nil {
		t.Fatalf("seed failed offload job: %v", err)
	}
	if used, err := fx.store.LocalOffloadBytes(ctx); err != nil || used != 1500 {
		t.Fatalf("local offload bytes with pending retry = %d, %v; want 1500", used, err)
	}
	if n, err := fx.module.DrainOffloads(ctx, "owner-a", 10); err != nil || n != 1 {
		t.Fatalf("drain retry = %d, %v; want 1", n, err)
	}
	retried, err := fx.store.Resource(ctx, "u1", "r-retry")
	if err != nil {
		t.Fatalf("read retried row: %v", err)
	}
	if retried.StorageLocation != assets.StorageLocationObjectStorage || retried.PlaybackStatus != "none" || retried.PlaybackObjectKey != "" {
		t.Fatalf("drain retry did not switch the row: %+v", retried)
	}
	if raw := fx.count(`SELECT COUNT(*) FROM resource_offload_jobs WHERE id = 'off-retry' AND status = 'done'`); raw != 1 {
		t.Fatalf("retried job not done: %d", raw)
	}

	// After the 15 minute retention window the cleanup removes the local copies
	// and marks the jobs removed; only then does the budget go back to zero.
	fx.advance(16 * time.Minute)
	if n, err := fx.module.DrainOffloads(ctx, "owner-a", 10); err != nil || n != 2 {
		t.Fatalf("drain cleanup = %d, %v; want 2", n, err)
	}
	if _, ok := fx.fake.LocalFiles["/var/lib/assets/r-direct"]; ok {
		t.Fatal("retained local copy of r-direct was not removed")
	}
	if _, ok := fx.fake.LocalFiles["/var/lib/assets/r-retry"]; ok {
		t.Fatal("retained local copy of r-retry was not removed")
	}
	if used, err := fx.store.LocalOffloadBytes(ctx); err != nil || used != 0 {
		t.Fatalf("local offload bytes after cleanup = %d, %v; want 0", used, err)
	}
}

// TestDelete_SkipsCatalogReferencedResources: the capability's own catalog is a
// real reference source. A resource pinned by an asset version is excluded from
// the delete batch (reported in Referenced) while the unreferenced resource in
// the same call is still deleted.
func TestDelete_SkipsCatalogReferencedResources(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	now := fx.fake.NowTime
	for _, r := range []assets.Resource{
		{ID: "r1", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/r1", StoredBytes: 10, IngestMode: "direct", UploadKey: "k1", CreatedAt: now},
		{ID: "r2", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/r2", StoredBytes: 20, IngestMode: "direct", UploadKey: "k2", CreatedAt: now},
	} {
		if err := fx.store.InsertResource(ctx, r); err != nil {
			t.Fatalf("seed %s: %v", r.ID, err)
		}
		fx.fake.Objects[r.ObjectKey] = []byte(r.ID)
	}
	asset, err := fx.module.Create(ctx, "u1", "", "cover", "image")
	if err != nil {
		t.Fatalf("create asset: %v", err)
	}
	if _, err := fx.module.AddVersion(ctx, "u1", asset.ID, "r1"); err != nil {
		t.Fatalf("add version: %v", err)
	}

	result, err := fx.module.DeleteResources(ctx, "u1", []string{"r1", "r2"})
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
	if _, err := fx.store.Resource(ctx, "u1", "r1"); err != nil {
		t.Fatalf("catalog-pinned resource row was deleted: %v", err)
	}
	if _, err := fx.store.Resource(ctx, "u1", "r2"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("unreferenced resource row survived: %v", err)
	}
	if _, ok := fx.fake.Objects["objects/u1/r1"]; !ok {
		t.Fatal("catalog-pinned object was deleted")
	}
	if _, ok := fx.fake.Objects["objects/u1/r2"]; ok {
		t.Fatal("unreferenced object survived")
	}
}

// TestSwitchResourceToObjectStorage_IsACASOnTheLocalObjectKey: the store only
// switches a local row that still points at the expected object key; a changed
// key or an already switched row reports false and stays untouched.
func TestSwitchResourceToObjectStorage_IsACASOnTheLocalObjectKey(t *testing.T) {
	fx := newSQLiteFixture(t)
	ctx := fx.ctx()
	now := fx.fake.NowTime
	if err := fx.store.InsertResource(ctx, assets.Resource{
		ID: "r1", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/r1", StoredBytes: 10,
		IngestMode: "store", PlaybackStatus: "ready", PlaybackObjectKey: "playback/r1",
		UploadKey: "k1", CreatedAt: now,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if ok, err := fx.store.SwitchResourceToObjectStorage(ctx, "u1", "r1", "objects/u1/other", now); err != nil || ok {
		t.Fatalf("switch with a changed key = %v, %v; want false", ok, err)
	}
	if ok, err := fx.store.SwitchResourceToObjectStorage(ctx, "u2", "r1", "objects/u1/r1", now); err != nil || ok {
		t.Fatalf("switch by a foreign user = %v, %v; want false", ok, err)
	}
	row, err := fx.store.Resource(ctx, "u1", "r1")
	if err != nil {
		t.Fatalf("read after refused switches: %v", err)
	}
	if row.StorageLocation != assets.StorageLocationLocal || row.PlaybackStatus != "ready" {
		t.Fatalf("refused switch changed the row: %+v", row)
	}
	if ok, err := fx.store.SwitchResourceToObjectStorage(ctx, "u1", "r1", "objects/u1/r1", now); err != nil || !ok {
		t.Fatalf("switch = %v, %v; want true", ok, err)
	}
	row, err = fx.store.Resource(ctx, "u1", "r1")
	if err != nil {
		t.Fatalf("read after switch: %v", err)
	}
	if row.StorageLocation != assets.StorageLocationObjectStorage || row.PlaybackStatus != "none" || row.PlaybackObjectKey != "" {
		t.Fatalf("switch result = %+v", row)
	}
	if ok, err := fx.store.SwitchResourceToObjectStorage(ctx, "u1", "r1", "objects/u1/r1", now); err != nil || ok {
		t.Fatalf("second switch = %v, %v; want false", ok, err)
	}
}
