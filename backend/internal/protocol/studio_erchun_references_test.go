package protocol

import (
	"context"
	"testing"
)

func TestStudioErchunOfficialReferences(t *testing.T) {
	for _, tc := range []struct {
		id, model                              string
		images, videos, audios, total, seconds int
	}{
		{"erchun-sd-2d2378ebac94", "火山2.0 Fast官转", 9, 3, 3, 15, 15},
		{"erchun-sd-a4a2f05b9531", "火山2.0 Mini官转", 6, 3, 1, 6, 15},
		{"erchun-sd-de8d689cf29d", "火山2.0 满血官转", 9, 3, 3, 15, 15},
		{"erchun-sd-94b846d410c8", "火山2.5官转", 30, 10, 10, 50, 30},
	} {
		t.Run(tc.model, func(t *testing.T) {
			a := officialPackageAdapter(t, "studio-erchun-seedance-series.yingce-plugin", tc.id)
			media := func(n int, kind string, duration int64) []MediaReference {
				items := make([]MediaReference, n)
				for i := range items {
					items[i] = MediaReference{Kind: kind, URL: "https://example.com/private", Metadata: map[string]any{MediaUploadIDKey: "private-id", "durationMs": duration}}
				}
				return items
			}
			base := GenerationRequest{Model: tc.model, Duration: 5, AspectRatio: "16:9", Resolution: "720p", Prompt: "Reference contract test"}
			build := func(r GenerationRequest, valid bool) map[string]any {
				t.Helper()
				spec, err := a.BuildCreate(context.Background(), RequestContext{Request: r})
				if !valid {
					if err == nil {
						t.Fatal("out-of-contract references accepted")
					}
					return nil
				}
				if err != nil {
					t.Fatal(err)
				}
				body := manifestTestBody(t, spec)
				if _, exists := body["generate_audio"]; exists {
					t.Fatal("unsupported generation flag leaked")
				}
				return body
			}
			if _, exists := build(base, true)["input_audios"]; exists {
				t.Fatal("empty audio array must be omitted")
			}
			// All three media types independently reach the advertised maximum.
			for _, kind := range []string{"image", "video", "audio"} {
				for _, extra := range []int{0, 1} {
					r := base
					switch kind {
					case "image":
						r.Images = media(tc.images+extra, kind, 0)
					case "video":
						r.Videos = media(tc.videos+extra, kind, 1000)
					case "audio":
						r.Audios = media(tc.audios+extra, kind, 1000)
					}
					body := build(r, extra == 0)
					if kind == "audio" && extra == 0 {
						items := body["input_audios"].([]any)
						if len(items) != tc.audios || len(items[0].(map[string]any)) != 1 || items[0].(map[string]any)["media_id"] != "private-id" {
							t.Fatal("audio private media mapping lost")
						}
					}
				}
			}
			r := base
			r.Images, r.Videos, r.Audios = media(tc.total-tc.videos-tc.audios, "image", 0), media(tc.videos, "video", 1000), media(tc.audios, "audio", 1000)
			build(r, true)
			r.Images = append(r.Images, media(1, "image", 0)...)
			build(r, false)
			for _, kind := range []string{"video", "audio"} {
				r = base
				maximum := tc.videos
				if kind == "audio" {
					maximum = tc.audios
				}
				n := min(maximum, 2)
				items := media(n, kind, int64(tc.seconds*1000/n))
				if kind == "audio" {
					r.Audios = items
				} else {
					r.Videos = items
				}
				build(r, true)
				items[n-1].Metadata["durationMs"] = int64(tc.seconds*1000/n + 1)
				build(r, false)
			}
		})
	}
}
