package assets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/api/contracttest"
)

// readObjectsPort and readLocalPort are the test-local shapes of the two
// storage ports. Naming them here (instead of the api.Deps port types) keeps the
// port declarations confined to module.go and the composition root, as G3
// requires; the wrappers satisfy the real ports structurally.
type readObjectsPort interface {
	Put(ctx context.Context, key string, data []byte) error
	Read(ctx context.Context, key string) ([]byte, error)
	ReadHead(ctx context.Context, key string, limit int64) ([]byte, error)
	Delete(ctx context.Context, key string) error
	Join(ctx context.Context, destKey string, partKeys []string) error
}

type readLocalPort interface {
	FreeBytes(ctx context.Context, dir string) (int64, error)
	Read(ctx context.Context, path string) ([]byte, error)
	ReadHead(ctx context.Context, path string, limit int64) ([]byte, error)
	Remove(ctx context.Context, path string) error
}

// readSpyObjects counts object-storage reads so a test can prove the read went
// through the object-storage port instead of the local fallback.
type readSpyObjects struct {
	inner   readObjectsPort
	reads   int
	readErr error
}

func (s *readSpyObjects) Put(ctx context.Context, key string, data []byte) error {
	return s.inner.Put(ctx, key, data)
}

func (s *readSpyObjects) Read(ctx context.Context, key string) ([]byte, error) {
	s.reads++
	if s.readErr != nil {
		return nil, s.readErr
	}
	return s.inner.Read(ctx, key)
}

func (s *readSpyObjects) Delete(ctx context.Context, key string) error {
	return s.inner.Delete(ctx, key)
}

func (s *readSpyObjects) Join(ctx context.Context, destKey string, partKeys []string) error {
	return s.inner.Join(ctx, destKey, partKeys)
}

// ReadHead delegates the bounded head read so the spy stays a full api.Objects.
func (s *readSpyObjects) ReadHead(ctx context.Context, key string, limit int64) ([]byte, error) {
	return s.inner.ReadHead(ctx, key, limit)
}

// Verify runs the round-trip probe over the inner port and reports the verdict.
func (s *readSpyObjects) Verify(ctx context.Context, key string, sample []byte) (bool, string, int64, error) {
	digest := sha256.Sum256(sample)
	hexDigest := hex.EncodeToString(digest[:])
	size := int64(len(sample))
	if err := s.inner.Put(ctx, key, sample); err != nil {
		return false, hexDigest, size, err
	}
	readBack, err := s.inner.Read(ctx, key)
	if err != nil {
		_ = s.inner.Delete(ctx, key)
		return false, hexDigest, size, err
	}
	ok := bytes.Equal(readBack, sample)
	_ = s.inner.Delete(ctx, key)
	return ok, hexDigest, size, nil
}

// readSpyLocal counts local-port reads for the same reason.
type readSpyLocal struct {
	inner   readLocalPort
	reads   int
	readErr error
}

func (s *readSpyLocal) FreeBytes(ctx context.Context, dir string) (int64, error) {
	return s.inner.FreeBytes(ctx, dir)
}

func (s *readSpyLocal) Read(ctx context.Context, path string) ([]byte, error) {
	s.reads++
	if s.readErr != nil {
		return nil, s.readErr
	}
	return s.inner.Read(ctx, path)
}

func (s *readSpyLocal) ReadHead(ctx context.Context, path string, limit int64) ([]byte, error) {
	return s.inner.ReadHead(ctx, path, limit)
}

func (s *readSpyLocal) Remove(ctx context.Context, path string) error {
	return s.inner.Remove(ctx, path)
}

func newReadFixture(t *testing.T) (*contracttest.Fake, *readSpyObjects, *readSpyLocal, *Module) {
	t.Helper()
	fake, deps := contracttest.NewFake()
	objects := &readSpyObjects{inner: deps.Objects}
	local := &readSpyLocal{inner: deps.Local}
	deps.Objects = objects
	deps.Local = local
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new assets module: %v", err)
	}
	return fake, objects, local, module
}

// An offloaded resource is read through the object-storage port with no local
// copy present. This is the storage-location contract Drama relies on.
func TestReadResource_ObjectStorageUsesObjectPort(t *testing.T) {
	ctx := context.Background()
	fake, objects, local, module := newReadFixture(t)
	data := []byte("offloaded-video-bytes")
	resource, err := module.PutBytes(ctx, api.UploadRequest{
		UserID: "u1", UploadKey: "k-offload", Kind: "video", ObjectKey: "objects/u1/offloaded.mp4",
	}, data)
	if err != nil {
		t.Fatalf("put bytes: %v", err)
	}
	if _, ok := fake.LocalFiles[resource.ObjectKey]; ok {
		t.Fatal("test bug: the offloaded object must have no local file")
	}
	switched, err := fake.SwitchResourceToObjectStorage(ctx, "u1", resource.ID, resource.ObjectKey, fake.NowTime)
	if err != nil || !switched {
		t.Fatalf("switch to object storage = %v, %v", switched, err)
	}
	got, err := module.ReadResource(ctx, "u1", resource.ID)
	if err != nil || string(got) != string(data) {
		t.Fatalf("read offloaded resource = %q, %v; want %q", got, err, data)
	}
	if objects.reads != 1 || local.reads != 0 {
		t.Fatalf("port reads: object=%d local=%d, want 1/0", objects.reads, local.reads)
	}
}

// A local resource (explicit or the empty schema default) is read through the
// local port; the object store is not touched.
func TestReadResource_LocalUsesLocalPort(t *testing.T) {
	ctx := context.Background()
	for _, location := range []string{"", "local"} {
		t.Run("location_"+location, func(t *testing.T) {
			fake, objects, local, module := newReadFixture(t)
			data := []byte("local-video-bytes")
			fake.Resources["u1|k-local"] = api.Resource{
				ID: "r-local", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/local.mp4",
				UploadKey: "k-local", StorageLocation: location,
			}
			fake.LocalFiles["objects/u1/local.mp4"] = data
			got, err := module.ReadResource(ctx, "u1", "r-local")
			if err != nil || string(got) != string(data) {
				t.Fatalf("read local resource = %q, %v; want %q", got, err, data)
			}
			if local.reads != 1 || objects.reads != 0 {
				t.Fatalf("port reads: object=%d local=%d, want 0/1", objects.reads, local.reads)
			}
		})
	}
}

// Failures never fall back to the other storage location.
func TestReadResource_FailsClosed(t *testing.T) {
	ctx := context.Background()

	t.Run("unknown_location_never_guesses", func(t *testing.T) {
		fake, objects, local, module := newReadFixture(t)
		data := []byte("bytes")
		fake.Resources["u1|k-weird"] = api.Resource{
			ID: "r-weird", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/weird.mp4",
			UploadKey: "k-weird", StorageLocation: "archive",
		}
		fake.Objects["objects/u1/weird.mp4"] = data
		fake.LocalFiles["objects/u1/weird.mp4"] = data
		if _, err := module.ReadResource(ctx, "u1", "r-weird"); !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("unknown location read = %v, want ErrStoreUnavailable", err)
		}
		if objects.reads != 0 || local.reads != 0 {
			t.Fatalf("unknown location touched ports: object=%d local=%d", objects.reads, local.reads)
		}
	})

	t.Run("object_storage_read_failure", func(t *testing.T) {
		fake, objects, local, module := newReadFixture(t)
		fake.Resources["u1|k-remote"] = api.Resource{
			ID: "r-remote", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/remote.mp4",
			UploadKey: "k-remote", StorageLocation: "object_storage",
		}
		ossErr := errors.New("object store down")
		objects.readErr = ossErr
		_, err := module.ReadResource(ctx, "u1", "r-remote")
		if !errors.Is(err, api.ErrStoreUnavailable) || !errors.Is(err, ossErr) {
			t.Fatalf("object read failure = %v, want ErrStoreUnavailable wrapping the port error", err)
		}
		if objects.reads != 1 || local.reads != 0 {
			t.Fatalf("port reads: object=%d local=%d, want 1/0", objects.reads, local.reads)
		}
	})

	t.Run("local_read_failure", func(t *testing.T) {
		fake, objects, local, module := newReadFixture(t)
		fake.Resources["u1|k-local-fail"] = api.Resource{
			ID: "r-local-fail", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/local.mp4",
			UploadKey: "k-local-fail", StorageLocation: "local",
		}
		diskErr := errors.New("disk read failed")
		local.readErr = diskErr
		_, err := module.ReadResource(ctx, "u1", "r-local-fail")
		if !errors.Is(err, api.ErrStoreUnavailable) || !errors.Is(err, diskErr) {
			t.Fatalf("local read failure = %v, want ErrStoreUnavailable wrapping the port error", err)
		}
		if objects.reads != 0 || local.reads != 1 {
			t.Fatalf("port reads: object=%d local=%d, want 0/1", objects.reads, local.reads)
		}
	})

	t.Run("missing_object_in_object_storage", func(t *testing.T) {
		fake, objects, local, module := newReadFixture(t)
		fake.Resources["u1|k-gone"] = api.Resource{
			ID: "r-gone", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/gone.mp4",
			UploadKey: "k-gone", StorageLocation: "object_storage",
		}
		if _, err := module.ReadResource(ctx, "u1", "r-gone"); !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("missing object read = %v, want ErrStoreUnavailable", err)
		}
		if objects.reads != 1 || local.reads != 0 {
			t.Fatalf("port reads: object=%d local=%d, want 1/0", objects.reads, local.reads)
		}
	})
}

// The owner check happens before any storage read: a foreign resource is
// indistinguishable from a missing one and never touches a port.
func TestReadResource_OwnerScopedBeforeRead(t *testing.T) {
	ctx := context.Background()
	fake, objects, local, module := newReadFixture(t)
	fake.Resources["u1|k-owned"] = api.Resource{
		ID: "r-owned", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/owned.mp4",
		UploadKey: "k-owned", StorageLocation: "object_storage",
	}
	fake.Objects["objects/u1/owned.mp4"] = []byte("bytes")
	if _, err := module.ReadResource(ctx, "u2", "r-owned"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign read = %v, want ErrNotFound", err)
	}
	if _, err := module.ReadResource(ctx, "u1", "missing"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing read = %v, want ErrNotFound", err)
	}
	if _, err := module.ReadResource(ctx, "", "r-owned"); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("empty user read = %v, want ErrInvalidInput", err)
	}
	if objects.reads != 0 || local.reads != 0 {
		t.Fatalf("refused reads touched ports: object=%d local=%d", objects.reads, local.reads)
	}
}
