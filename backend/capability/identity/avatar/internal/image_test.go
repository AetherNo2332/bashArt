package internal

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func solidPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode: %v", err)
	}
	return buf.Bytes()
}

// headerOnlyPNG builds a valid PNG signature + IHDR that claims the given size
// without shipping any pixel data: image.DecodeConfig only needs the header.
func headerOnlyPNG(width, height uint32) []byte {
	var ihdr bytes.Buffer
	_ = binary.Write(&ihdr, binary.BigEndian, width)
	_ = binary.Write(&ihdr, binary.BigEndian, height)
	ihdr.Write([]byte{8, 6, 0, 0, 0}) // bit depth 8, RGBA, no interlace

	var out bytes.Buffer
	out.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	var chunk bytes.Buffer
	_ = binary.Write(&chunk, binary.BigEndian, uint32(ihdr.Len()))
	chunk.WriteString("IHDR")
	chunk.Write(ihdr.Bytes())
	_ = binary.Write(&chunk, binary.BigEndian, crc32.ChecksumIEEE(append([]byte("IHDR"), ihdr.Bytes()...)))
	out.Write(chunk.Bytes())
	return out.Bytes()
}

func TestInspect_RejectsOversizedAndBombImages(t *testing.T) {
	big := make([]byte, MaxBytes+1)
	if _, err := Inspect(big); err == nil {
		t.Fatal("payload above the byte cap accepted")
	}
	if _, err := Inspect(nil); err == nil {
		t.Fatal("empty payload accepted")
	}
	if _, err := Inspect([]byte("not an image")); err == nil {
		t.Fatal("garbage accepted")
	}
	bomb := headerOnlyPNG(4001, 4001) // 16,008,001 pixels
	if _, err := Inspect(bomb); err == nil {
		t.Fatal("image above the pixel cap accepted")
	}
	atCap := headerOnlyPNG(4000, 4000) // exactly 16,000,000 pixels
	info, err := Inspect(atCap)
	if err != nil {
		t.Fatalf("image at the pixel cap rejected: %v", err)
	}
	if info.Width != 4000 || info.Height != 4000 || info.Format != "png" {
		t.Fatalf("info = %+v", info)
	}
}

func TestNormalize_DownscalesToBoundAndReencodesPNG(t *testing.T) {
	source := solidPNG(t, 1024, 512)
	out, err := Normalize(source)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	decoded, format, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode normalized: %v", err)
	}
	if format != "png" {
		t.Fatalf("normalized format = %q", format)
	}
	if got := decoded.Bounds().Dx(); got != MaxDimension {
		t.Fatalf("width = %d, want %d", got, MaxDimension)
	}
	if got := decoded.Bounds().Dy(); got != 256 {
		t.Fatalf("height = %d, want 256 (aspect preserved)", got)
	}
	if len(out) > MaxBytes {
		t.Fatalf("normalized image is %d bytes", len(out))
	}
}

func TestNormalize_DoesNotUpscaleSmallImages(t *testing.T) {
	source := solidPNG(t, 32, 16)
	out, err := Normalize(source)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	decoded, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.Bounds().Dx() != 32 || decoded.Bounds().Dy() != 16 {
		t.Fatalf("small image resized to %v", decoded.Bounds())
	}
}

func TestFit_ClampsOnlyTheLongestSide(t *testing.T) {
	cases := []struct {
		w, h, wantW, wantH int
	}{
		{512, 512, 512, 512},
		{1024, 256, 512, 128},
		{256, 1024, 128, 512},
		{8000, 1, 512, 1},
	}
	for _, tc := range cases {
		w, h := fit(tc.w, tc.h)
		if w != tc.wantW || h != tc.wantH {
			t.Fatalf("fit(%d,%d) = %d,%d want %d,%d", tc.w, tc.h, w, h, tc.wantW, tc.wantH)
		}
	}
}
