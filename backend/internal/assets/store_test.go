package assets

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"
)

func pngBytes(t *testing.T, width, height int) []byte {
	t.Helper()
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatalf("png.Encode() error = %v", err)
	}
	return buffer.Bytes()
}

func TestNormalizeResourceKind(t *testing.T) {
	cases := []struct {
		kind, mimeType, want string
	}{
		{"IMAGE", "", "image"},
		{"", "video/mp4", "video"},
		{"", "audio/mpeg", "audio"},
		{"file", "image/png", "file"},
		{"", "application/pdf", "file"},
	}
	for _, testCase := range cases {
		if got := NormalizeResourceKind(testCase.kind, testCase.mimeType); got != testCase.want {
			t.Fatalf("NormalizeResourceKind(%q, %q) = %q, want %q", testCase.kind, testCase.mimeType, got, testCase.want)
		}
	}
	if got := UploadedResourceKind("image/svg+xml"); got != "file" {
		t.Fatalf("UploadedResourceKind(svg) = %q, want file", got)
	}
}

func TestResourceFileExtension(t *testing.T) {
	if got := ResourceFileExtension("clip.MP4", "video/mp4", "video"); got != ".mp4" {
		t.Fatalf("ResourceFileExtension(file name) = %q", got)
	}
	if got := ResourceFileExtension("", "application/x-unknown", "video"); got != ".mp4" {
		t.Fatalf("ResourceFileExtension(kind fallback) = %q", got)
	}
	if got := ResourceFileExtension("", "application/x-unknown", "file"); got != ".bin" {
		t.Fatalf("ResourceFileExtension(unknown) = %q", got)
	}
	for mimeType, want := range map[string]string{
		"image/png": "png", "image/jpeg": "jpg", "video/mp4": "mp4", "audio/mpeg": "mp3", "application/octet-stream": "bin",
	} {
		if got := ExtensionFromMimeType(mimeType); got != want {
			t.Fatalf("ExtensionFromMimeType(%q) = %q, want %q", mimeType, got, want)
		}
	}
}

func TestObjectKeyBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	key := OSSObjectKey("", "user/../1", "image", "pic.png", "image/png", now, "id1")
	if strings.Contains(key, "..") || strings.Contains(key, "/../") {
		t.Fatalf("OSSObjectKey() = %q, want path traversal removed", key)
	}
	if !strings.HasPrefix(key, "users/") || !strings.Contains(key, "/image/2026/12/07/id1") {
		t.Fatalf("OSSObjectKey() = %q, want tenant scoped key", key)
	}
	prefixed := OSSObjectKey("canvas/", "u", "file", "a.bin", "application/octet-stream", now, "id2")
	if !strings.HasPrefix(prefixed, "canvas/users/u/file/") {
		t.Fatalf("OSSObjectKey(prefix) = %q", prefixed)
	}
	local := LocalObjectKey("u", "image", "a.png", "image/png", now, "id3")
	if !strings.HasPrefix(local, "users/u/image/2026/12/07/id3") {
		t.Fatalf("LocalObjectKey() = %q", local)
	}
	if got := SafeObjectSegment("a 张b"); got != "a--b" {
		t.Fatalf("SafeObjectSegment() = %q, want sanitized segment", got)
	}
	if got := SafeObjectSegment("张三"); got != "" {
		t.Fatalf("SafeObjectSegment(no allowed chars) = %q, want empty", got)
	}
}

func TestPlanGeneratedMediaBoundaries(t *testing.T) {
	data := pngBytes(t, 4, 3)
	plan := PlanGeneratedMedia("image/png", data, 0, 0)
	if plan.Kind != "image" || plan.Width != 4 || plan.Height != 3 {
		t.Fatalf("PlanGeneratedMedia(image) = %#v, want decoded 4x3", plan)
	}
	if plan.FileName != "generated.png" || plan.Bytes != int64(len(data)) {
		t.Fatalf("PlanGeneratedMedia(image) = %#v", plan)
	}
	explicit := PlanGeneratedMedia("image/png", data, 9, 8)
	if explicit.Width != 9 || explicit.Height != 8 {
		t.Fatalf("PlanGeneratedMedia(explicit size) = %#v, want caller values", explicit)
	}
	video := PlanGeneratedMedia("video/mp4", []byte("bytes"), 0, 0)
	if video.Kind != "video" || video.Width != 0 || video.FileName != "generated.mp4" {
		t.Fatalf("PlanGeneratedMedia(video) = %#v", video)
	}
}

func TestDecodeDataURLFailsClosed(t *testing.T) {
	payload := base64.StdEncoding.EncodeToString([]byte("hello"))
	limit := func() (int64, error) { return 64, nil }
	mimeType, data, err := DecodeDataURL("data:image/png;base64,"+payload, limit)
	if err != nil || mimeType != "image/png" || string(data) != "hello" {
		t.Fatalf("DecodeDataURL() = %q, %q, %v", mimeType, data, err)
	}
	if _, _, err := DecodeDataURL("data:image/png,not-base64", limit); !errors.Is(err, ErrInvalidGeneratedDataURL) {
		t.Fatalf("DecodeDataURL(no base64) = %v, want ErrInvalidGeneratedDataURL", err)
	}
	tinyLimit := func() (int64, error) { return 4, nil }
	if _, _, err := DecodeDataURL("data:image/png;base64,"+payload, tinyLimit); err == nil {
		t.Fatal("DecodeDataURL(over limit) error = nil")
	}
	invalidCalls := 0
	countingLimit := func() (int64, error) { invalidCalls++; return 64, nil }
	if _, _, err := DecodeDataURL("data:image/png,not-base64", countingLimit); err == nil || invalidCalls != 0 {
		t.Fatalf("DecodeDataURL(invalid) calls limit %d times, want 0", invalidCalls)
	}
}

func TestUploadIdentityAndKey(t *testing.T) {
	key := NormalizedUploadKey([]string{" image:user:1 "})
	if key == nil || len(*key) != 64 {
		t.Fatalf("NormalizedUploadKey() = %v, want sha256 hex", key)
	}
	if other := NormalizedUploadKey([]string{" image:user:2 "}); other == nil || *other == *key {
		t.Fatal("NormalizedUploadKey() produced equal keys for different identities")
	}
	if NormalizedUploadKey([]string{"  "}) != nil {
		t.Fatal("NormalizedUploadKey(blank) != nil")
	}
	if err := ValidateUploadIdentity(nil, "image", "image/png", 1); err == nil {
		t.Fatal("ValidateUploadIdentity(nil resource) error = nil")
	}
}

func TestInlineMediaValue(t *testing.T) {
	if got := InlineMediaValue(map[string]interface{}{"url": "data:video/mp4;base64,AAAA"}); got == "" {
		t.Fatal("InlineMediaValue(video data URL) = empty")
	}
	if got := InlineMediaValue(map[string]interface{}{"url": "https://example.com/a.png"}); got != "" {
		t.Fatalf("InlineMediaValue(remote url) = %q, want empty", got)
	}
}
