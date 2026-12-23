package assembly

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	assetsapi "bashart/backend/capability/assets/api"
	"bashart/backend/foundation/credential"
)

type fakeObjects struct{}

func (f *fakeObjects) Put(context.Context, string, []byte) error  { return nil }
func (f *fakeObjects) Delete(context.Context, string) error     { return nil }
func (f *fakeObjects) Join(context.Context, string, []string) error { return nil }
func (f *fakeObjects) Read(context.Context, string) ([]byte, error) { return nil, nil }
func (f *fakeObjects) ReadHead(context.Context, string, int64) ([]byte, error) { return nil, nil }
func (f *fakeObjects) Verify(context.Context, string, []byte) (bool, string, int64, error) {
	return true, "digest", 1, nil
}

func testCodec() *storageCodec {
	return newStorageCodec(bytes.Repeat([]byte("k"), credential.KeySize))
}

func TestLocationBackendResolver_BuildsDriverFromSealedSnapshot(t *testing.T) {
	codec := testCodec()
	sealed, err := codec.Seal(associationLocation("loc-1"), `{"access_key_id":"ak-1","access_key_secret":"sk-1","session_token":"tok-1"}`)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	var got PlacementDriverConfig
	resolver := newLocationBackendResolver(codec, func(cfg PlacementDriverConfig) (Objects, error) {
		got = cfg
		return &fakeObjects{}, nil
	})

	backend, err := resolver.Backend(context.Background(), assetsapi.LocationSnapshot{
		LocationID:    "loc-1",
		Provider:      "s3",
		Bucket:        "bucket-1",
		Endpoint:      "https://s3.example.com",
		PublicBaseURL: "https://cdn.example.com",
		Credentials:   sealed,
	})
	if err != nil {
		t.Fatalf("backend: %v", err)
	}
	if backend.Objects == nil {
		t.Fatal("backend.Objects is nil")
	}
	if got.AccessKeyID != "ak-1" || got.AccessKeySecret != "sk-1" || got.SessionToken != "tok-1" {
		t.Fatalf("builder received credentials = %+v", got)
	}
	if got.Bucket != "bucket-1" || got.Endpoint != "https://s3.example.com" {
		t.Fatalf("builder received facts = %+v", got)
	}
}

func TestLocationBackendResolver_RejectsRemoteSnapshotWithoutCredential(t *testing.T) {
	resolver := newLocationBackendResolver(testCodec(), func(PlacementDriverConfig) (Objects, error) {
		return &fakeObjects{}, nil
	})
	_, err := resolver.Backend(context.Background(), assetsapi.LocationSnapshot{
		LocationID: "loc-2", Provider: "aliyun", Bucket: "b", Endpoint: "https://oss.example.com",
	})
	if !errors.Is(err, assetsapi.ErrCredentialsUnavailable) {
		t.Fatalf("error = %v, want ErrCredentialsUnavailable", err)
	}
}

func TestLocationBackendResolver_RejectsUnknownProvider(t *testing.T) {
	resolver := newLocationBackendResolver(testCodec(), func(PlacementDriverConfig) (Objects, error) {
		return &fakeObjects{}, nil
	})
	_, err := resolver.Backend(context.Background(), assetsapi.LocationSnapshot{
		LocationID: "loc-3", Provider: "nimbus",
	})
	if !errors.Is(err, assetsapi.ErrLocationUnavailable) {
		t.Fatalf("error = %v, want ErrLocationUnavailable", err)
	}
}

func TestLocationBackendResolver_NilBuilderFailsClosed(t *testing.T) {
	resolver := newLocationBackendResolver(testCodec(), nil)
	_, err := resolver.Backend(context.Background(), assetsapi.LocationSnapshot{
		LocationID: "loc-4", Provider: "local",
	})
	if !errors.Is(err, assetsapi.ErrLocationUnavailable) {
		t.Fatalf("error = %v, want ErrLocationUnavailable", err)
	}
}

func TestLocationBackendResolver_LocalSnapshotNeedsNoCredential(t *testing.T) {
	var got PlacementDriverConfig
	resolver := newLocationBackendResolver(testCodec(), func(cfg PlacementDriverConfig) (Objects, error) {
		got = cfg
		return &fakeObjects{}, nil
	})
	backend, err := resolver.Backend(context.Background(), assetsapi.LocationSnapshot{
		LocationID:    "loc-5",
		Provider:      "local",
		PublicBaseURL: "https://files.example.com",
	})
	if err != nil {
		t.Fatalf("backend: %v", err)
	}
	if backend.Objects == nil || !strings.HasPrefix(backend.CDNBaseURL, "https://files.example.com") {
		t.Fatalf("backend = %+v", backend)
	}
	if got.AccessKeyID != "" || got.AccessKeySecret != "" {
		t.Fatalf("local snapshot carried credentials = %+v", got)
	}
}
