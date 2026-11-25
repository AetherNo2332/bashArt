package protocol

import (
	"context"
	"testing"
)

func TestStudioMidjourneyReferencesAndFourResults(t *testing.T) {
	a := officialPackageAdapter(t, "studio-lxmone-midjourney.yingce-plugin", "studio-lxmone-midjourney")
	req := GenerationRequest{Model: "Midjourney-v8.2", Prompt: "portrait", AspectRatio: "1024x1024", ImageCount: 1}
	for _, count := range []int{0, 4} {
		req.Images = nil
		for i := 0; i < count; i++ {
			req.Images = append(req.Images, MediaReference{URL: "https://example.com/ref.png", Order: i})
		}
		spec, err := a.BuildCreate(context.Background(), RequestContext{Request: req})
		if err != nil {
			t.Fatal(err)
		}
		path := "/v1/images/generations"
		if count > 0 {
			path = "/v1/images/edits"
		}
		body := manifestTestBody(t, spec)
		if spec.Path != path || body["n"] != float64(1) || body["model"] != req.Model {
			t.Fatalf("wrong request: %#v %#v", spec, body)
		}
		if count > 0 {
			images := body["images"].([]any)
			if len(images) != 4 || images[0] != "https://example.com/ref.png" {
				t.Fatalf("references lost: %#v", images)
			}
		}
	}
	result, err := a.ParseCreate(context.Background(), []byte(`{"data":[{"url":"https://example.com/1.png"},{"url":"https://example.com/2.png"},{"url":"https://example.com/3.png"},{"url":"https://example.com/4.png"}]}`))
	if err != nil || result.Status != StatusSucceeded || result.Result == nil || len(result.Result.Images) != 4 {
		t.Fatalf("four-image result lost: %#v %v", result, err)
	}
	for _, bad := range []GenerationRequest{
		{Model: "wrong-model", Prompt: "test", ImageCount: 1},
		{Model: "Midjourney-v8.2", Prompt: "test", ImageCount: 2},
		{Model: "Midjourney-v8.2", Prompt: "test", ImageCount: 1, Images: make([]MediaReference, 5)},
	} {
		if _, err := a.BuildCreate(context.Background(), RequestContext{Request: bad}); err == nil {
			t.Fatal("unsupported request accepted")
		}
	}
}
