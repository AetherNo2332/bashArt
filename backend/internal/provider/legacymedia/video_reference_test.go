package legacymedia

import (
	"testing"

	"yingce/backend/internal/generation"
)

func TestSeedanceVideosMediaURL(t *testing.T) {
	cases := []struct {
		name    string
		media   generation.Media
		want    string
		invalid bool
	}{
		{"data takes precedence", generation.Media{DataURL: " data:video/mp4;base64,eA== ", URL: "https://example.com/video"}, "data:video/mp4;base64,eA==", false},
		{"nondata fallback", generation.Media{DataURL: "ignored", URL: " https://example.com/video "}, "https://example.com/video", false},
		{"URL data", generation.Media{URL: "data:audio/mp3;base64,eA=="}, "data:audio/mp3;base64,eA==", false},
		{"HTTP case", generation.Media{URL: "HTTP://example.com/video"}, "HTTP://example.com/video", false},
		{"asset rejected", generation.Media{URL: "asset://video"}, "", true},
		{"empty rejected", generation.Media{}, "", true},
		{"data prefix stays case sensitive", generation.Media{DataURL: "DATA:video/mp4;base64,eA=="}, "", true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, err := SeedanceVideosMediaURL(test.media)
			if got != test.want || (err != nil) != test.invalid {
				t.Fatalf("got (%q, %v), want (%q, invalid=%v)", got, err, test.want, test.invalid)
			}
			if err != nil && err.Error() != "Seedance /videos 参考素材需要公网 URL 或 data URL" {
				t.Fatalf("error text changed: %v", err)
			}
		})
	}
}
