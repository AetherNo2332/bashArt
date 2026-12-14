package avatar

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"testing"

	"bashart/backend/capability/identity/api"
)

func samplePNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 10, G: 200, B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode: %v", err)
	}
	return buf.Bytes()
}

func newPolicy(t *testing.T) *T {
	t.Helper()
	policy, err := New(Deps{})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return policy
}

func TestValidate_AcceptsAProfileSizedImage(t *testing.T) {
	policy := newPolicy(t)
	info, err := policy.Validate(samplePNG(t, 800, 600))
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if info.Width != 800 || info.Height != 600 || info.Format != "png" {
		t.Fatalf("info = %+v", info)
	}
}

func TestValidate_RejectsAboveTheFiveMiBByteCap(t *testing.T) {
	policy := newPolicy(t)
	tooBig := make([]byte, MaxProfileAvatarBytes+1)
	if _, err := policy.Validate(tooBig); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("want ErrInvalid, got %v", err)
	}
	if MaxProfileAvatarBytes != 5<<20 {
		t.Fatalf("byte cap = %d", MaxProfileAvatarBytes)
	}
}

func TestValidate_RejectsAboveSixteenMillionPixels(t *testing.T) {
	policy := newPolicy(t)
	// Only the IHDR is needed: the pixel cap is enforced before the full decode,
	// exactly so a bomb never allocates.
	if _, err := policy.Validate(headerPNG(4097, 4096)); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("want ErrInvalid for 16,781,312 pixels, got %v", err)
	}
	if _, err := policy.Validate(headerPNG(4000, 4000)); err != nil {
		t.Fatalf("exactly 16M pixels rejected: %v", err)
	}
	if MaxProfileAvatarPixels != 16_000_000 {
		t.Fatalf("pixel cap = %d", MaxProfileAvatarPixels)
	}
}

// headerPNG is a PNG signature + IHDR claiming width x height and no pixels.
func headerPNG(width, height uint32) []byte {
	var ihdr bytes.Buffer
	_ = binary.Write(&ihdr, binary.BigEndian, width)
	_ = binary.Write(&ihdr, binary.BigEndian, height)
	ihdr.Write([]byte{8, 6, 0, 0, 0})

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

func TestNormalize_ReturnsBoundedPNG(t *testing.T) {
	policy := newPolicy(t)
	out, err := policy.Normalize(samplePNG(t, 1200, 900))
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	decoded, format, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if format != "png" {
		t.Fatalf("format = %q", format)
	}
	if decoded.Bounds().Dx() != MaxProfileAvatarDimension {
		t.Fatalf("width = %d", decoded.Bounds().Dx())
	}
}

func TestNormalize_RejectsGarbage(t *testing.T) {
	policy := newPolicy(t)
	if _, err := policy.Normalize([]byte("garbage")); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("want ErrInvalid, got %v", err)
	}
}
