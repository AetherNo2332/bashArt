package internal

import (
	"strings"
	"testing"
)

func TestSanitizeDownloadFilename(t *testing.T) {
	cases := []struct {
		key  string
		want string
	}{
		{"objects/u1/photo.png", "photo.png"},
		{"a/b\\c.png", "c.png"},
		{"objects/u1/photo with space.png", "photo with space.png"},
		{"", "download"},
		{"///", "download"},
		{"objects/u1/\x00bad\x01.png", "bad.png"},
		{"中文/海报.png", "海报.png"},
	}
	for _, tc := range cases {
		if got := SanitizeDownloadFilename(tc.key); got != tc.want {
			t.Errorf("SanitizeDownloadFilename(%q) = %q, want %q", tc.key, got, tc.want)
		}
	}
}

func TestContentDisposition(t *testing.T) {
	att := ContentDisposition("attachment", "objects/u1/海报.png")
	if !strings.HasPrefix(att, "attachment;") {
		t.Fatalf("disposition = %q", att)
	}
	if !strings.Contains(att, `filename="download"`) {
		t.Fatalf("missing ASCII fallback: %q", att)
	}
	if !strings.Contains(att, "filename*=UTF-8''") {
		t.Fatalf("missing RFC 5987 encoded name: %q", att)
	}
	if inline := ContentDisposition("inline", "objects/u1/photo.png"); !strings.HasPrefix(inline, "inline;") {
		t.Fatalf("inline disposition = %q", inline)
	}
}
