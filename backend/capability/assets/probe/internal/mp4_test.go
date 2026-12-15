package internal

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

func u16(v uint16) []byte {
	b := make([]byte, 2)
	binary.BigEndian.PutUint16(b, v)
	return b
}

func u32(v uint32) []byte {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, v)
	return b
}

func mkBox(typ string, parts ...[]byte) []byte {
	var body []byte
	for _, p := range parts {
		body = append(body, p...)
	}
	out := make([]byte, 8, 8+len(body))
	binary.BigEndian.PutUint32(out[:4], uint32(8+len(body)))
	copy(out[4:8], typ)
	return append(out, body...)
}

func ftyp() []byte {
	return mkBox("ftyp", []byte("isom"), u32(0), []byte("isom"))
}

func mvhd(timescale, duration uint32) []byte {
	body := make([]byte, 100)
	binary.BigEndian.PutUint32(body[12:16], timescale)
	binary.BigEndian.PutUint32(body[16:20], duration)
	return mkBox("mvhd", body)
}

func tkhd(width, height int) []byte {
	body := make([]byte, 84)
	binary.BigEndian.PutUint32(body[76:80], uint32(width)<<16)
	binary.BigEndian.PutUint32(body[80:84], uint32(height)<<16)
	return mkBox("tkhd", body)
}

func hdlr(handler string) []byte {
	body := make([]byte, 12)
	copy(body[8:12], handler)
	return mkBox("hdlr", body)
}

// visualEntry builds a VisualSampleEntry with width/height at the standard
// offsets (24 and 26 of the payload).
func visualEntry(typ string, width, height int) []byte {
	payload := make([]byte, 78)
	copy(payload[24:26], u16(uint16(width)))
	copy(payload[26:28], u16(uint16(height)))
	return mkBox(typ, payload)
}

// audioEntry builds an AudioSampleEntry.
func audioEntry(typ string) []byte {
	return mkBox(typ, make([]byte, 28))
}

func stsd(entries ...[]byte) []byte {
	body := append([]byte{0, 0, 0, 0}, u32(uint32(len(entries)))...)
	for _, e := range entries {
		body = append(body, e...)
	}
	return mkBox("stsd", body)
}

func trak(handler, codec string, width, height int) []byte {
	var entry []byte
	if handler == "vide" {
		entry = visualEntry(codec, width, height)
	} else {
		entry = audioEntry(codec)
	}
	return mkBox("trak",
		tkhd(width, height),
		mkBox("mdia",
			hdlr(handler),
			mkBox("minf", mkBox("stbl", stsd(entry))),
		),
	)
}

func mdat(size int) []byte {
	return mkBox("mdat", make([]byte, size))
}

// build assembles a minimal but structurally valid MP4.
func build(fastStart bool, videoCodec string, width, height int, audioCodec string) []byte {
	moov := mkBox("moov", mvhd(1000, 5000), trak("vide", videoCodec, width, height))
	if audioCodec != "" {
		moov = mkBox("moov", mvhd(1000, 5000), trak("vide", videoCodec, width, height), trak("soun", audioCodec, 0, 0))
	}
	if fastStart {
		return append(append(ftyp(), moov...), mdat(64)...)
	}
	return append(append(ftyp(), mdat(64)...), moov...)
}

func limits() Limits {
	return Limits{Timeout: 20 * time.Second, MaxDimension: 16384, MaxMoovSize: 128 << 20}
}

func TestProbe_TableDriven(t *testing.T) {
	cases := []struct {
		name       string
		data       []byte
		wantVideo  string
		wantAudio  string
		wantFast   bool
		wantTrans  bool
		wantWidth  int
		wantMillis int64
	}{
		{
			name:      "h264_aac_faststart_needs_no_transcode",
			data:      build(true, "avc1", 1920, 1080, "mp4a"),
			wantVideo: "avc1", wantAudio: "mp4a", wantFast: true, wantTrans: false,
			wantWidth: 1920, wantMillis: 5000,
		},
		{
			name:      "hevc_needs_transcode",
			data:      build(true, "hvc1", 3840, 2160, "mp4a"),
			wantVideo: "hvc1", wantAudio: "mp4a", wantFast: true, wantTrans: true,
			wantWidth: 3840, wantMillis: 5000,
		},
		{
			name:      "hev1_needs_transcode",
			data:      build(true, "hev1", 1280, 720, "mp4a"),
			wantVideo: "hev1", wantAudio: "mp4a", wantFast: true, wantTrans: true,
			wantWidth: 1280, wantMillis: 5000,
		},
		{
			name:      "mp4v_needs_transcode",
			data:      build(true, "mp4v", 640, 480, "mp4a"),
			wantVideo: "mp4v", wantAudio: "mp4a", wantFast: true, wantTrans: true,
			wantWidth: 640, wantMillis: 5000,
		},
		{
			name:      "moov_after_mdat_is_reported_but_does_not_request_transcode",
			data:      build(false, "avc1", 1920, 1080, "mp4a"),
			wantVideo: "avc1", wantAudio: "mp4a", wantFast: false, wantTrans: false,
			wantWidth: 1920, wantMillis: 5000,
		},
		{
			name:      "non_aac_audio_is_reported_but_does_not_request_transcode",
			data:      build(true, "avc1", 1920, 1080, "ac-3"),
			wantVideo: "avc1", wantAudio: "ac-3", wantFast: true, wantTrans: false,
			wantWidth: 1920, wantMillis: 5000,
		},
		{
			name:      "av1_needs_no_transcode",
			data:      build(true, "av01", 1280, 720, "mp4a"),
			wantVideo: "av01", wantAudio: "mp4a", wantFast: true, wantTrans: false,
			wantWidth: 1280, wantMillis: 5000,
		},
		{
			name:      "vp9_needs_no_transcode",
			data:      build(true, "vp09", 1280, 720, "mp4a"),
			wantVideo: "vp09", wantAudio: "mp4a", wantFast: true, wantTrans: false,
			wantWidth: 1280, wantMillis: 5000,
		},
		{
			name:      "avc3_needs_no_transcode",
			data:      build(true, "avc3", 1280, 720, "mp4a"),
			wantVideo: "avc3", wantAudio: "mp4a", wantFast: true, wantTrans: false,
			wantWidth: 1280, wantMillis: 5000,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Probe(tc.data, limits(), func() time.Duration { return 0 })
			if err != nil {
				t.Fatalf("probe: %v", err)
			}
			if got.VideoCodec != tc.wantVideo || got.AudioCodec != tc.wantAudio {
				t.Fatalf("codecs = %q/%q", got.VideoCodec, got.AudioCodec)
			}
			if got.FastStart != tc.wantFast || got.NeedsTranscode != tc.wantTrans {
				t.Fatalf("flags = fast:%v transcode:%v", got.FastStart, got.NeedsTranscode)
			}
			if got.Width != tc.wantWidth || got.Height == 0 {
				t.Fatalf("dimensions = %dx%d", got.Width, got.Height)
			}
			if got.DurationMillis != tc.wantMillis {
				t.Fatalf("duration = %d", got.DurationMillis)
			}
		})
	}
}

func TestProbe_RejectsBrokenInput(t *testing.T) {
	cases := []struct {
		name string
		data []byte
	}{
		{name: "too_short", data: []byte("ftyp")},
		{name: "no_moov", data: append(ftyp(), mdat(16)...)},
		{name: "truncated_box", data: append(ftyp(), []byte{0, 0, 0, 99, 'm', 'o', 'o', 'v'}...)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Probe(tc.data, limits(), func() time.Duration { return 0 }); !errors.Is(err, api.ErrInvalidInput) {
				t.Fatalf("want ErrInvalidInput, got %v", err)
			}
		})
	}
}

func TestProbe_EnforcesDimensionAndMoovLimits(t *testing.T) {
	big := build(true, "avc1", 20000, 1000, "mp4a")
	if _, err := Probe(big, limits(), func() time.Duration { return 0 }); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("oversized dimension accepted: %v", err)
	}
	tight := Limits{Timeout: 20 * time.Second, MaxDimension: 16384, MaxMoovSize: 8}
	if _, err := Probe(build(true, "avc1", 640, 480, "mp4a"), tight, func() time.Duration { return 0 }); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("oversized moov accepted: %v", err)
	}
}

func TestProbe_EnforcesTheTimeBudget(t *testing.T) {
	_, err := Probe(build(true, "avc1", 640, 480, "mp4a"), limits(), func() time.Duration { return 21 * time.Second })
	if !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestProbe_DefaultsLimitsWhenUnset(t *testing.T) {
	if _, err := Probe(build(true, "avc1", 640, 480, "mp4a"), Limits{}, func() time.Duration { return 0 }); err != nil {
		t.Fatalf("zero limits rejected a valid file: %v", err)
	}
}

func buildWithMdatMega(fastStart bool, mdatSize int) []byte {
	moov := mkBox("moov", mvhd(1000, 5000), trak("vide", "avc1", 1920, 1080))
	if fastStart {
		return append(append(ftyp(), moov...), mdat(mdatSize)...)
	}
	return append(append(ftyp(), mdat(mdatSize)...), moov...)
}

func TestProbe_ImageDimensionsAndSizeCeiling(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	got, err := Probe(buf.Bytes(), limits(), func() time.Duration { return 0 })
	if err != nil {
		t.Fatalf("probe image: %v", err)
	}
	if got.Container != "image:png" || got.Width != 64 || got.Height != 48 || got.NeedsTranscode {
		t.Fatalf("image info = %+v", got)
	}
	tight := limits()
	tight.MaxImageBytes = int64(buf.Len()) - 1
	if _, err := Probe(buf.Bytes(), tight, func() time.Duration { return 0 }); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("oversized image accepted: %v", err)
	}
}

func TestHeadForProbe_KeepsCompleteBoxesAndDropsTheCutBox(t *testing.T) {
	// A faststart video whose mdat is larger than the head: the head keeps ftyp
	// and the complete moov, drops the cut mdat, and still probes.
	fast := buildWithMdatMega(true, 1<<20)
	head := HeadForProbe(fast, 64<<10)
	if len(head) >= len(fast) || len(head) == 0 {
		t.Fatalf("head length = %d, source = %d", len(head), len(fast))
	}
	info, err := Probe(head, limits(), func() time.Duration { return 0 })
	if err != nil {
		t.Fatalf("probe faststart head: %v", err)
	}
	if info.Width != 1920 || info.Height != 1080 || !info.FastStart {
		t.Fatalf("head info = %+v", info)
	}
	// A video whose moov sits after a large mdat has no moov inside the head.
	tail := buildWithMdatMega(false, 1<<20)
	if _, err := Probe(HeadForProbe(tail, 64<<10), limits(), func() time.Duration { return 0 }); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("moov-after-mdat head unexpectedly probed: %v", err)
	}
	// A limit that covers the whole payload returns it unchanged.
	if got := HeadForProbe(fast, int64(len(fast))); !bytes.Equal(got, fast) {
		t.Fatal("full payload was truncated")
	}
}
