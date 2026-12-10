package application

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"strings"
	"testing"
	"yingce/backend/internal/generation"
)

func TestEcommerceVisionImagesFollowRecognitionModelLimit(t *testing.T) {
	// Seeded noisy pixels keep the existing oversized-image fixture deterministic.
	random := rand.New(rand.NewSource(20261104))
	img := image.NewRGBA(image.Rect(0, 0, 1400, 1000))
	for y := 0; y < 1000; y++ {
		for x := 0; x < 1400; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(random.Intn(256)), G: uint8(random.Intn(256)), B: uint8(random.Intn(256)), A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(encoded.Bytes())
	provider := generation.Config{CapabilityConfig: &generation.ModelCapabilityConfig{Text: &generation.TextCapabilityConfig{References: generation.TextReferenceConfig{MaxImageBytes: 800 * 1024}}}}
	cfg := ecommerceProviderConfig{TextProvider: &provider}
	prepared := ecommerceVisionImages(cfg, []string{dataURL})
	if len(prepared) != 1 || !strings.HasPrefix(prepared[0], "data:image/jpeg;base64,") {
		t.Fatalf("vision copy was not compressed: %q", prepared[0][:min(len(prepared[0]), 48)])
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(prepared[0], "data:image/jpeg;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(decoded)) > 800*1024 {
		t.Fatalf("vision copy is %d bytes", len(decoded))
	}
	roomy := generation.Config{CapabilityConfig: &generation.ModelCapabilityConfig{Text: &generation.TextCapabilityConfig{References: generation.TextReferenceConfig{MaxImageBytes: 30 << 20}}}}
	if got := ecommerceVisionImages(ecommerceProviderConfig{TextProvider: &roomy}, []string{dataURL}); got[0] != dataURL {
		t.Fatal("an image inside the recognition model limit must be forwarded byte for byte")
	}
	if got := ecommerceVisionImages(ecommerceProviderConfig{}, []string{dataURL}); got[0] != dataURL {
		t.Fatal("a provider without a capability profile must keep the original data URL")
	}
}
