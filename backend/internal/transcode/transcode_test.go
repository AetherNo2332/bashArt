package transcode

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func stsdBoxWithFourcc(fourcc string) []byte {
	b := make([]byte, 24)
	binary.BigEndian.PutUint32(b[0:4], 24)
	copy(b[4:8], "stsd")
	// body: version/flags(4) + entry_count(4)=1 + entry_size(4) + fourcc(4)
	binary.BigEndian.PutUint32(b[12:16], 1)
	binary.BigEndian.PutUint32(b[16:20], 8)
	copy(b[20:24], fourcc)
	return b
}

func minimalMP4WithMoov(fourcc string) []byte {
	stsd := stsdBoxWithFourcc(fourcc)
	moov := make([]byte, 8+len(stsd))
	binary.BigEndian.PutUint32(moov[0:4], uint32(len(moov)))
	copy(moov[4:8], "moov")
	copy(moov[8:], stsd)
	ftyp := make([]byte, 16)
	binary.BigEndian.PutUint32(ftyp[0:4], 16)
	copy(ftyp[4:8], "ftyp")
	copy(ftyp[8:12], "isom")
	return append(append([]byte{}, ftyp...), moov...)
}

func TestCodecFromMoov(t *testing.T) {
	cases := []struct {
		fourcc string
		want   Codec
	}{
		{"hvc1", CodecH265},
		{"hev1", CodecH265},
		{"avc1", CodecH264},
		{"av01", CodecAV1},
		{"vp09", CodecVP9},
		{"mp4v", CodecMPEG4},
	}
	for _, c := range cases {
		if got := CodecFromMoov(stsdBoxWithFourcc(c.fourcc)); got != c.want {
			t.Errorf("CodecFromMoov(%s) = %q, want %q", c.fourcc, got, c.want)
		}
	}
	if got := CodecFromMoov([]byte{0, 1, 2, 3}); got != "" {
		t.Errorf("garbage moov codec = %q, want empty", got)
	}
}

func TestProbeCodecReadsRealFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clip.mp4")
	if err := os.WriteFile(path, minimalMP4WithMoov("hvc1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ProbeCodec(path); got != CodecH265 {
		t.Errorf("ProbeCodec = %q, want h265", got)
	}
	if info := InspectCodec(path); info.Codec != CodecH265 || info.BrowserCompatible {
		t.Errorf("InspectCodec = %+v", info)
	}
}

func TestProbeCodecMissingOrInvalidFile(t *testing.T) {
	if got := ProbeCodec(filepath.Join(t.TempDir(), "missing.mp4")); got != "" {
		t.Fatalf("missing file codec = %q", got)
	}
	path := filepath.Join(t.TempDir(), "garbage.mp4")
	if err := os.WriteFile(path, []byte("not mp4"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ProbeCodec(path); got != "" {
		t.Fatalf("garbage file codec = %q", got)
	}
}

func TestNeedsPlaybackTranscode(t *testing.T) {
	cases := map[Codec]bool{
		CodecH264:  false,
		CodecH265:  true,
		CodecAV1:   false,
		CodecVP9:   false,
		CodecMPEG4: true,
		"":         false,
		"unknown":  false,
	}
	for codec, want := range cases {
		if got := NeedsPlaybackTranscode(codec); got != want {
			t.Errorf("NeedsPlaybackTranscode(%q) = %v, want %v", codec, got, want)
		}
	}
}

func TestBrowserCompatibleCodec(t *testing.T) {
	for _, codec := range []Codec{CodecH264, CodecAV1, CodecVP9} {
		if !BrowserCompatibleCodec(codec) {
			t.Errorf("%q should be browser compatible", codec)
		}
	}
	for _, codec := range []Codec{CodecH265, CodecMPEG4, "", "unknown"} {
		if BrowserCompatibleCodec(codec) {
			t.Errorf("%q should not be browser compatible", codec)
		}
	}
}

func TestPlaybackReady(t *testing.T) {
	ready := PlaybackState{Local: true, ResourceReady: true, ArtifactReady: true, ObjectKey: "res.mp4"}
	if !PlaybackReady(ready) {
		t.Fatal("ready playback rejected")
	}
	cases := []PlaybackState{
		{Local: false, ResourceReady: true, ArtifactReady: true, ObjectKey: "res.mp4"},
		{Local: true, ResourceReady: false, ArtifactReady: true, ObjectKey: "res.mp4"},
		{Local: true, ResourceReady: true, ArtifactReady: false, ObjectKey: "res.mp4"},
		{Local: true, ResourceReady: true, ArtifactReady: true, ObjectKey: ""},
	}
	for _, state := range cases {
		if PlaybackReady(state) {
			t.Errorf("incomplete playback accepted: %+v", state)
		}
	}
}

func TestPlaybackPathAndObjectKey(t *testing.T) {
	if got := PlaybackObjectKey("res-1"); got != "res-1.mp4" {
		t.Fatalf("object key = %q", got)
	}
	got := PlaybackPath(filepath.Join("data"), "res-1.mp4")
	want := filepath.Join("data", PlaybackDirName, "res-1.mp4")
	if got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}
}

func TestEnsurePlaybackCopyRejectsEmptyPaths(t *testing.T) {
	if _, err := EnsurePlaybackCopy(context.Background(), TranscodeRequest{}); !errors.Is(err, ErrTranscodeFailed) {
		t.Fatalf("err = %v, want ErrTranscodeFailed", err)
	}
}
