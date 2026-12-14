package internal

import (
	"errors"
	"testing"

	"bashart/backend/capability/assets/api"
)

func TestNormalizeCreate_TableDriven(t *testing.T) {
	cases := []struct {
		name     string
		owner    string
		input    string
		kind     string
		wantName string
		wantKind string
		wantErr  error
	}{
		{name: "trims_and_defaults_kind", owner: "u1", input: "  hero  ", kind: "", wantName: "hero", wantKind: "image"},
		{name: "keeps_explicit_kind", owner: "u1", input: "clip", kind: "video", wantName: "clip", wantKind: "video"},
		{name: "missing_owner", owner: "", input: "x", kind: "image", wantErr: api.ErrInvalidInput},
		{name: "missing_name", owner: "u1", input: "   ", kind: "image", wantErr: api.ErrInvalidInput},
		{name: "unknown_kind", owner: "u1", input: "x", kind: "hologram", wantErr: api.ErrInvalidInput},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			name, kind, err := NormalizeCreate(tc.owner, tc.input, tc.kind)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("want %v, got %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected: %v", err)
			}
			if name != tc.wantName || kind != tc.wantKind {
				t.Fatalf("got %q/%q", name, kind)
			}
		})
	}
	long := make([]byte, 256)
	for i := range long {
		long[i] = 'a'
	}
	if _, _, err := NormalizeCreate("u1", string(long), "image"); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("overlong name accepted: %v", err)
	}
}

func TestCheckFolder_AndCheckPinnedVersion(t *testing.T) {
	if err := CheckFolder(api.AssetFolder{}, "u1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing folder accepted: %v", err)
	}
	if err := CheckFolder(api.AssetFolder{ID: "f", OwnerUserID: "other"}, "u1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign folder accepted: %v", err)
	}
	if err := CheckFolder(api.AssetFolder{ID: "f", OwnerUserID: "u1"}, "u1"); err != nil {
		t.Fatalf("own folder rejected: %v", err)
	}

	if err := CheckPinnedVersion(api.AssetVersion{}, "a1", 1); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("empty version accepted: %v", err)
	}
	if err := CheckPinnedVersion(api.AssetVersion{ID: "v", AssetID: "a1", Version: 2, ResourceID: "r"}, "a1", 1); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("wrong version accepted: %v", err)
	}
	if err := CheckPinnedVersion(api.AssetVersion{ID: "v", AssetID: "a1", Version: 1}, "a1", 1); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("version without resource accepted: %v", err)
	}
	if err := CheckPinnedVersion(api.AssetVersion{ID: "v", AssetID: "a1", Version: 1, ResourceID: "r"}, "a1", 1); err != nil {
		t.Fatalf("valid version rejected: %v", err)
	}
}

func TestKindAllowed(t *testing.T) {
	for _, kind := range []string{"image", "video", "audio", "file"} {
		if !KindAllowed(kind) {
			t.Fatalf("%q rejected", kind)
		}
	}
	if KindAllowed("") || KindAllowed("magic") {
		t.Fatal("unknown kind accepted")
	}
}

func TestStoreError_WrapsOnce(t *testing.T) {
	if StoreError(nil) != nil {
		t.Fatal("nil wrapped")
	}
	wrapped := StoreError(errors.New("boom"))
	if !errors.Is(wrapped, api.ErrStoreUnavailable) {
		t.Fatalf("wrapped = %v", wrapped)
	}
}
