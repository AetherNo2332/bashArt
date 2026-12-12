package provider

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func timeFixture() time.Time {
	return time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
}

func TestProtocolRequestAndProgress(t *testing.T) {
	payload := []byte(`{"data":{"progress":"42%"}}`)
	if pct, ok := ProgressFromResponse(payload); !ok || pct != 42 {
		t.Fatalf("ProgressFromResponse() = (%d, %v), want (42, true)", pct, ok)
	}
	if _, ok := ProgressFromResponse([]byte(`not-json`)); ok {
		t.Fatal("invalid progress payload must not be accepted")
	}

	body := SeedanceVideosRequest{Model: "seedance-1", Prompt: "hello", AspectRatio: "16:9", Duration: 5}
	object, err := RequestAsMap(body)
	if err != nil {
		t.Fatalf("RequestAsMap() error = %v", err)
	}
	if object["model"] != "seedance-1" || object["aspect_ratio"] != "16:9" {
		t.Fatalf("unexpected request map: %+v", object)
	}
}

func TestProtocolDTOJSONFieldNames(t *testing.T) {
	data, err := json.Marshal(GeminiImageRequest{
		Contents:         []GeminiImageContent{{Role: "user", Parts: []GeminiImageContentPart{{Text: "hi"}}}},
		GenerationConfig: GeminiImageGenerationConfig{ResponseModalities: []string{"TEXT", "IMAGE"}},
	})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	for _, want := range []string{`"contents"`, `"parts"`, `"generationConfig"`, `"responseModalities"`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("JSON %s missing %s", data, want)
		}
	}
}
