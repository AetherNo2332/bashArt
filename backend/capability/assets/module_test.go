package assets

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/api/contracttest"
)

// TestAssetsContract runs the consumer-side contract against the real Module.
func TestAssetsContract(t *testing.T) {
	contracttest.Run(t, func(deps contracttest.Deps) (contracttest.Domain, error) {
		module, err := New(deps)
		if err != nil {
			return nil, err
		}
		return module, nil
	})
}

// The contracttest fake does not expose the migration jobs port, so the migrate
// subpackage stays unwired and every migration seam fails closed instead of
// fabricating a second persistence path.
func TestModule_MigrationSeamFailsClosedWhenStoreUnwired(t *testing.T) {
	_, deps := contracttest.NewFake()
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	ctx := context.Background()

	if _, err := module.ListMigrationJobs(ctx, api.MigrationFilter{}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("list = %v, want ErrStoreUnavailable", err)
	}
	if _, _, err := module.BackfillMigration(ctx, "loc1", 5); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("backfill = %v, want ErrStoreUnavailable", err)
	}
	if err := module.RetryMigration(ctx, "m1"); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("retry = %v, want ErrStoreUnavailable", err)
	}
	if _, err := module.DrainMigrations(ctx, "worker-1", 10); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("drain = %v, want ErrStoreUnavailable", err)
	}
}

func TestNew_RequiresEveryPort(t *testing.T) {
	_, base := contracttest.NewFake()
	cases := []struct {
		name string
		want string
		mut  func(*contracttest.Deps)
	}{
		{name: "objects", want: "Objects", mut: func(d *contracttest.Deps) { d.Objects = nil }},
		{name: "kv", want: "KV", mut: func(d *contracttest.Deps) { d.KV = nil }},
		{name: "quota", want: "StorageQuota", mut: func(d *contracttest.Deps) { d.StorageQuota = nil }},
		{name: "store", want: "Store", mut: func(d *contracttest.Deps) { d.Store = nil }},
		{name: "locations", want: "Locations", mut: func(d *contracttest.Deps) { d.Locations = nil }},
		{name: "refs", want: "Refs", mut: func(d *contracttest.Deps) { d.Refs = nil }},
		{name: "clock", want: "Clock", mut: func(d *contracttest.Deps) { d.Clock = nil }},
		{name: "idgen", want: "IDGen", mut: func(d *contracttest.Deps) { d.IDGen = nil }},
		{name: "local", want: "Local", mut: func(d *contracttest.Deps) { d.Local = nil }},
		{name: "storage_setting", want: "storage setting", mut: func(d *contracttest.Deps) { d.StorageSetting = nil }},
		{name: "seal_key", want: "seal key", mut: func(d *contracttest.Deps) { d.SealKey = nil }},
		{name: "audit", want: "Audit", mut: func(d *contracttest.Deps) { d.Audit = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deps := base
			tc.mut(&deps)
			_, err := New(deps)
			if err == nil {
				t.Fatalf("missing %s accepted", tc.name)
			}
			if tc.want != "" && !contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

// Hard behaviour 4: two independent Module instances over the same ports agree
// on the quota reservation and on the chunk session, and either may continue the
// upload the other started. This is only possible because no fact lives in a
// process field.
func TestTwoInstancesShareQuotaAndChunkSessions(t *testing.T) {
	ctx := context.Background()
	fake, deps := contracttest.NewFake()
	total := int64(16 << 20)

	instanceA, err := New(deps)
	if err != nil {
		t.Fatalf("instance A: %v", err)
	}
	instanceB, err := New(deps)
	if err != nil {
		t.Fatalf("instance B: %v", err)
	}

	// A reserves and opens the session.
	reservation, err := instanceA.ReserveUpload(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Mode: IngestChunk})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	stateA, err := instanceA.UploadChunk(ctx, api.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Index: 0, Data: make([]byte, 8<<20)})
	if err != nil {
		t.Fatalf("chunk on A: %v", err)
	}

	// B reads the same reservation and the same session.
	if reservation.UploadKey != "k1" || reservation.Size != total {
		t.Fatalf("reservation = %+v", reservation)
	}
	stateB, err := instanceB.UploadChunk(ctx, api.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Index: 1, Data: make([]byte, 8<<20)})
	if err != nil {
		t.Fatalf("chunk on B: %v", err)
	}
	if stateB.SessionID != stateA.SessionID {
		t.Fatalf("B opened a second session: %q vs %q", stateB.SessionID, stateA.SessionID)
	}
	if len(stateB.Parts) != 2 {
		t.Fatalf("B does not see A's part: %+v", stateB.Parts)
	}

	// B completes the upload A started.
	resource, err := instanceB.CompleteChunk(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: total})
	if err != nil {
		t.Fatalf("complete on B: %v", err)
	}
	if resource.StoredBytes != total {
		t.Fatalf("resource = %+v", resource)
	}
	if len(fake.Sessions) != 1 {
		t.Fatalf("sessions = %d, want 1", len(fake.Sessions))
	}

	// A sees the bytes B registered through the shared quota port.
	bound, err := instanceA.UserScopeBoundBytes(ctx, "u1")
	if err != nil {
		t.Fatalf("bound bytes on A: %v", err)
	}
	if bound != total {
		t.Fatalf("A does not see the registered bytes: bound=%d", bound)
	}

	// A third instance over different ports sees nothing: the state is in the
	// ports, not in the process.
	_, otherDeps := contracttest.NewFake()
	other, err := New(otherDeps)
	if err != nil {
		t.Fatalf("third instance: %v", err)
	}
	otherReserved, err := other.UserScopeBoundBytes(ctx, "u1")
	if err != nil {
		t.Fatalf("read on other: %v", err)
	}
	if otherReserved != 0 {
		t.Fatalf("state leaked across port sets: bound=%d", otherReserved)
	}
	if reservation.ID == "" {
		t.Fatal("empty reservation id")
	}
}

// A second instance can also finish a deletion the first one failed.
func TestTwoInstancesShareTheDeletionOutbox(t *testing.T) {
	ctx := context.Background()
	fake, deps := contracttest.NewFake()
	fake.Resources["u1|k1"] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1", UploadKey: "k1"}
	fake.Objects["objects/u1/k1"] = []byte("bytes")
	fake.DeleteErr = errors.New("oss down")

	instanceA, err := New(deps)
	if err != nil {
		t.Fatalf("instance A: %v", err)
	}
	instanceB, err := New(deps)
	if err != nil {
		t.Fatalf("instance B: %v", err)
	}
	result, err := instanceA.DeleteResources(ctx, "u1", []string{"r1"})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(result.Failed) != 1 {
		t.Fatalf("result = %+v", result)
	}
	job := fake.DeletionJobs["r1"]
	if job.Status != "failed" || job.Attempts != 1 {
		t.Fatalf("job = %+v", job)
	}

	// Storage recovers; B sweeps the outbox with its own lease owner once the
	// 15 s backoff of the first failure has elapsed.
	fake.DeleteErr = nil
	fake.NowTime = fake.NowTime.Add(16 * time.Second)
	retried, err := instanceB.RetryDeletions(ctx, "instance-b", 32)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if retried != 1 {
		t.Fatalf("retried = %d", retried)
	}
	if len(fake.Resources) != 0 {
		t.Fatal("row survived the retry")
	}
	if fake.DeletionJobs["r1"].Status != "done" {
		t.Fatalf("job = %+v", fake.DeletionJobs["r1"])
	}
}

func contains(haystack, needle string) bool {
	return len(needle) == 0 || strings.Contains(haystack, needle)
}

// Image probing is part of the probe budget: a PNG/JPEG/GIF within 32 MiB is
// probed for its dimensions, an image above the 32 MiB ceiling is refused before
// any decode.
func TestProbe_ImageDimensionsAndThe32MBCeiling(t *testing.T) {
	_, deps := contracttest.NewFake()
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 32, 24))); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	info, err := module.Probe(buf.Bytes())
	if err != nil {
		t.Fatalf("probe png: %v", err)
	}
	if info.Container != "image:png" || info.Width != 32 || info.Height != 24 || info.NeedsTranscode {
		t.Fatalf("image info = %+v", info)
	}
	big := make([]byte, (32<<20)+1)
	copy(big, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	if _, err := module.Probe(big); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("image above 32 MiB accepted: %v", err)
	}
}
