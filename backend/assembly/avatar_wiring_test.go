package assembly

import (
	"context"
	"testing"

	identityapi "bashart/backend/capability/identity/api"
)

// memoryObjects is the assets Objects port in memory (Put only is needed here).
type memoryObjects struct {
	blobs map[string][]byte
}

func (m *memoryObjects) Put(_ context.Context, key string, data []byte) error {
	m.blobs[key] = append([]byte(nil), data...)
	return nil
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

// memoryLocal is the assets Local port in memory (Read only is needed here).
type memoryLocal struct{ blobs map[string][]byte }

func (m *memoryLocal) FreeBytes(context.Context, string) (int64, error) { return 1 << 40, nil }

func (m *memoryLocal) Read(_ context.Context, path string) ([]byte, error) {
	body, ok := m.blobs[path]
	if !ok {
		return nil, context.Canceled
	}
	return body, nil
}

func (m *memoryLocal) ReadHead(_ context.Context, path string, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, context.Canceled
	}
	body, ok := m.blobs[path]
	if !ok {
		return nil, context.Canceled
	}
	if int64(len(body)) > limit {
		body = body[:limit]
	}
	return body, nil
}

func (m *memoryLocal) Remove(_ context.Context, path string) error {
	delete(m.blobs, path)
	return nil
}

// TestAvatarStore_WiresTheIdentitySurfaceToTheObjectStore is the wiring the
// reviewer asked for: the identity HTTP surface gets a real Avatars port built
// from the assets object store plus identity's own profile projection, and the
// versioned key is what keeps stale avatars unreachable.
func TestAvatarStore_WiresTheIdentitySurfaceToTheObjectStore(t *testing.T) {
	objects := &memoryObjects{blobs: map[string][]byte{}}
	local := &memoryLocal{blobs: objects.blobs}
	version := int64(7)
	store := avatarStore{
		objects: objects,
		local:   local,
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
