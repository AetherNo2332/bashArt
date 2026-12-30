package assembly

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"testing"

	identityapi "bashart/backend/capability/identity/api"
)

// memoryObjects is the assets Objects port in memory. Reads are counted and can
// be made to fail so the avatar read path's classification is testable.
type memoryObjects struct {
	blobs   map[string][]byte
	reads   int
	readErr error
}

func (m *memoryObjects) Put(_ context.Context, key string, data []byte) error {
	m.blobs[key] = append([]byte(nil), data...)
	return nil
}

func (m *memoryObjects) Read(_ context.Context, key string) ([]byte, error) {
	m.reads++
	if m.readErr != nil {
		return nil, m.readErr
	}
	body, ok := m.blobs[key]
	if !ok {
		return nil, fmt.Errorf("%w: %s", os.ErrNotExist, key)
	}
	return body, nil
}

func (m *memoryObjects) Delete(_ context.Context, key string) error {
	delete(m.blobs, key)
	return nil
}

func (m *memoryObjects) Join(_ context.Context, destKey string, partKeys []string) error {
	var joined []byte
	for _, part := range partKeys {
		joined = append(joined, m.blobs[part]...)
	}
	m.blobs[destKey] = joined
	return nil
}

func (m *memoryObjects) ReadHead(_ context.Context, key string, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, errors.New("memory local: read limit must be positive")
	}
	body, ok := m.blobs[key]
	if !ok {
		return nil, fmt.Errorf("%w: %s", os.ErrNotExist, key)
	}
	if int64(len(body)) > limit {
		body = body[:limit]
	}
	return body, nil
}

// Verify runs the write → read-back → delete round-trip probe over the in-memory
// blobs and reports the verdict.
func (m *memoryObjects) Verify(_ context.Context, key string, sample []byte) (bool, string, int64, error) {
	digest := sha256.Sum256(sample)
	hexDigest := hex.EncodeToString(digest[:])
	size := int64(len(sample))
	m.blobs[key] = append([]byte(nil), sample...)
	readBack, ok := m.blobs[key]
	ok = ok && bytes.Equal(readBack, sample)
	delete(m.blobs, key)
	return ok, hexDigest, size, nil
}

// TestAvatarStore_WiresTheIdentitySurfaceToTheObjectStore is the wiring the
// reviewer asked for: the identity HTTP surface gets a real Avatars port built
// from the assets object store plus identity's own profile projection, and the
// versioned key is what keeps stale avatars unreachable.
func TestAvatarStore_WiresTheIdentitySurfaceToTheObjectStore(t *testing.T) {
	objects := &memoryObjects{blobs: map[string][]byte{}}
	version := int64(7)
	store := avatarStore{
		objects: objects,
		profile: func(context.Context, string) (identityapi.Profile, error) {
			return identityapi.Profile{UserID: "u1", AvatarVersion: version}, nil
		},
	}
	ctx := context.Background()
	if _, ok, err := store.Load(ctx, "u1"); err != nil || ok {
		t.Fatalf("empty avatar = ok:%v err:%v", ok, err)
	}
	png := []byte("png-bytes")
	if err := store.Put(ctx, "u1", version, png); err != nil {
		t.Fatalf("put: %v", err)
	}
	if _, ok := objects.blobs["avatars/u1/7.png"]; !ok {
		t.Fatalf("avatar key missing: %v", objects.blobs)
	}
	body, ok, err := store.Load(ctx, "u1")
	if err != nil || !ok || string(body) != string(png) {
		t.Fatalf("load = %q ok:%v err:%v", body, ok, err)
	}

	// A version bump makes the previous object unreachable without deleting it.
	version = 8
	if _, ok, err := store.Load(ctx, "u1"); err != nil || ok {
		t.Fatalf("stale version still served: ok:%v err:%v", ok, err)
	}
}

func TestAvatarStore_NoObjectStoreIsUnavailable(t *testing.T) {
	store := avatarStore{}
	if err := store.Put(context.Background(), "u1", 1, []byte("x")); err == nil {
		t.Fatal("put without an object store succeeded")
	}
	if _, ok, err := store.Load(context.Background(), "u1"); err != nil || ok {
		t.Fatalf("load without ports = ok:%v err:%v", ok, err)
	}
}

// A missing avatar object is a normal state. memoryObjects wraps os.ErrNotExist,
// so Load must classify it as not-found with no
// error instead of reporting a storage failure.
func TestAvatarStore_LoadMissingObjectIsNotFound(t *testing.T) {
	objects := &memoryObjects{blobs: map[string][]byte{}}
	store := avatarStore{
		objects: objects,
		profile: func(context.Context, string) (identityapi.Profile, error) {
			return identityapi.Profile{UserID: "u1", AvatarVersion: 7}, nil
		},
	}
	body, ok, err := store.Load(context.Background(), "u1")
	if err != nil || ok || body != nil {
		t.Fatalf("missing avatar = body:%q ok:%v err:%v, want nil/false/nil", body, ok, err)
	}
	if objects.reads != 1 {
		t.Fatalf("object reads = %d, want 1", objects.reads)
	}
}

// Real IO failures are not "no avatar": Load must return the error so the
// identity surface can report avatar storage as unavailable, not 404 missing.
func TestAvatarStore_LoadPropagatesIOFailure(t *testing.T) {
	diskErr := errors.New("disk read failed")
	objects := &memoryObjects{
		blobs:   map[string][]byte{},
		readErr: fmt.Errorf("read avatar object: %w", diskErr),
	}
	store := avatarStore{
		objects: objects,
		profile: func(context.Context, string) (identityapi.Profile, error) {
			return identityapi.Profile{UserID: "u1", AvatarVersion: 7}, nil
		},
	}
	body, ok, err := store.Load(context.Background(), "u1")
	if !errors.Is(err, diskErr) {
		t.Fatalf("load error = %v, want wrapped disk error", err)
	}
	if ok || body != nil {
		t.Fatalf("IO failure returned body:%q ok:%v", body, ok)
	}
	if objects.reads != 1 {
		t.Fatalf("object reads = %d, want 1", objects.reads)
	}
}

// The profile lookup and the version gate are evaluated before any object read
// and keep their existing behavior: a profile error propagates, and a zero
// avatar version means "no avatar" without touching the object store.
func TestAvatarStore_LoadProfileFailureAndZeroVersion(t *testing.T) {
	ctx := context.Background()
	objects := &memoryObjects{blobs: map[string][]byte{}}
	profileErr := errors.New("identity store unavailable")
	store := avatarStore{
		objects: objects,
		profile: func(context.Context, string) (identityapi.Profile, error) {
			return identityapi.Profile{}, profileErr
		},
	}
	body, ok, err := store.Load(ctx, "u1")
	if !errors.Is(err, profileErr) || ok || body != nil {
		t.Fatalf("profile failure = body:%q ok:%v err:%v, want propagated error", body, ok, err)
	}
	if objects.reads != 0 {
		t.Fatalf("object reads after profile failure = %d, want 0", objects.reads)
	}

	store = avatarStore{
		objects: objects,
		profile: func(context.Context, string) (identityapi.Profile, error) {
			return identityapi.Profile{UserID: "u1", AvatarVersion: 0}, nil
		},
	}
	body, ok, err = store.Load(ctx, "u1")
	if err != nil || ok || body != nil {
		t.Fatalf("zero avatar version = body:%q ok:%v err:%v, want nil/false/nil", body, ok, err)
	}
	if objects.reads != 0 {
		t.Fatalf("object reads with zero avatar version = %d, want 0", objects.reads)
	}
}

// Delete removes the versioned avatar object: a stored round-trip deletes the
// blob, and deleting a missing object again is the idempotent already-deleted
// state, not an error.
func TestAvatarStore_DeleteRoundTrip(t *testing.T) {
	ctx := context.Background()
	objects := &memoryObjects{blobs: map[string][]byte{}}
	store := avatarStore{objects: objects}
	if err := store.Put(ctx, "u1", 7, []byte("png-bytes")); err != nil {
		t.Fatalf("put: %v", err)
	}
	if _, ok := objects.blobs["avatars/u1/7.png"]; !ok {
		t.Fatalf("avatar key missing before delete: %v", objects.blobs)
	}
	if err := store.Delete(ctx, "u1", 7); err != nil {
		t.Fatalf("delete stored avatar: %v", err)
	}
	if _, ok := objects.blobs["avatars/u1/7.png"]; ok {
		t.Fatalf("avatar blob survived delete: %v", objects.blobs)
	}
	// A second delete of the already-missing object is idempotent.
	if err := store.Delete(ctx, "u1", 7); err != nil {
		t.Fatalf("delete missing avatar must be idempotent: %v", err)
	}
}

// Delete without an object store is the same unavailable failure as Put, not a
// silent success.
func TestAvatarStore_DeleteWithoutObjectStoreIsUnavailable(t *testing.T) {
	store := avatarStore{}
	if err := store.Delete(context.Background(), "u1", 1); err == nil {
		t.Fatal("delete without an object store succeeded")
	}
}
