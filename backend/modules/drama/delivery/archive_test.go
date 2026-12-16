package delivery

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"bashart/backend/modules/drama/api"
)

func TestArchiveRoundTripAndDeterminism(t *testing.T) {
	m := ArchiveManifest{WorkID: "w1", Title: "短剧", EpisodeIDs: []string{"e1"}, AssetIDs: []string{"a1", "a2"}, CoverBytes: 1024}
	files := []ArchiveFile{
		{Name: "episodes/e1.final.mp4", Data: []byte("video-bytes")},
		{Name: "cover.jpg", Data: []byte{0xff, 0xd8, 0xff}},
	}
	archive, err := BuildArchive(m, files)
	if err != nil {
		t.Fatal(err)
	}
	second, err := BuildArchive(m, files)
	if err != nil || !bytes.Equal(archive, second) {
		t.Fatalf("archive build must be deterministic: %v", err)
	}
	gotManifest, gotFiles, err := ReadArchive(archive)
	if err != nil {
		t.Fatal(err)
	}
	if gotManifest.Format != ArchiveFormat || gotManifest.WorkID != "w1" || gotManifest.Title != "短剧" ||
		len(gotManifest.AssetIDs) != 2 || gotManifest.CoverBytes != 1024 {
		t.Fatalf("manifest roundtrip failed: %+v", gotManifest)
	}
	if len(gotFiles) != 2 || gotFiles[0].Name != "episodes/e1.final.mp4" || string(gotFiles[0].Data) != "video-bytes" {
		t.Fatalf("files roundtrip failed: %+v", gotFiles)
	}
}

func TestArchiveRejectsUnsafeNamesAndDuplicates(t *testing.T) {
	for _, name := range []string{"../evil.txt", "/abs.txt", "a\\b.txt", "a/../b", "a//b", ".", "c:drive"} {
		if _, err := BuildArchive(ArchiveManifest{WorkID: "w1"}, []ArchiveFile{{Name: name, Data: []byte("x")}}); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("unsafe name %q must be rejected, got %v", name, err)
		}
	}
	dup := []ArchiveFile{{Name: "a.txt", Data: []byte("1")}, {Name: "a.txt", Data: []byte("2")}}
	if _, err := BuildArchive(ArchiveManifest{WorkID: "w1"}, dup); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("duplicate entry must be rejected, got %v", err)
	}
	if _, err := BuildArchive(ArchiveManifest{WorkID: "w1"}, []ArchiveFile{{Name: archiveManifestName, Data: []byte("x")}}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("reserved manifest name must be rejected, got %v", err)
	}
}

func TestArchiveRejectsMalformedAndOversizeManifest(t *testing.T) {
	if _, _, err := ReadArchive([]byte("not a zip")); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("non-zip bytes must be rejected, got %v", err)
	}
	if _, err := BuildArchive(ArchiveManifest{WorkID: "w1", CoverBytes: api.MaxCoverBytes + 1}, nil); !errors.Is(err, api.ErrLimitExceeded) {
		t.Fatalf("oversize cover must be rejected, got %v", err)
	}
	if _, err := BuildArchive(ArchiveManifest{WorkID: "w1", Format: "other/v9"}, nil); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unknown format must be rejected, got %v", err)
	}
	// A crafted zip with a traversal entry, bypassing BuildArchive validation.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("../evil.txt")
	_, _ = w.Write([]byte("x"))
	mw, _ := zw.Create(archiveManifestName)
	body, _ := json.Marshal(ArchiveManifest{Format: ArchiveFormat, WorkID: "w1"})
	_, _ = mw.Write(body)
	_ = zw.Close()
	if _, _, err := ReadArchive(buf.Bytes()); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("crafted traversal archive must be rejected, got %v", err)
	}
	// A zip without a manifest is refused.
	buf.Reset()
	zw = zip.NewWriter(&buf)
	w, _ = zw.Create("a.txt")
	_, _ = w.Write([]byte("x"))
	_ = zw.Close()
	if _, _, err := ReadArchive(buf.Bytes()); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("archive without manifest must be rejected, got %v", err)
	}
}
