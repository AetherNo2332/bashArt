package application

import (
	"context"
	"encoding/json"
	"testing"
	"time"
	"yingce/backend/internal/generation"
)

func TestConfiguredVisionOnlyForwardsValidatedInlineBytes(t *testing.T) {
	const inline = "data:image/png;base64,aGVsbG8="
	calls := 0
	runtime := &Runtime{deps: Dependencies{RunTextJSON: func(_ context.Context, raw json.RawMessage) (json.RawMessage, error) {
		calls++
		var input generation.Input
		if err := decodeJSONUseNumber(raw, &input); err != nil {
			return nil, err
		}
		if len(input.ReferenceImages) != 1 {
			t.Fatalf("references = %+v", input.ReferenceImages)
		}
		media := input.ReferenceImages[0]
		if media.DataURL != inline || media.URL != "" || media.MimeType != "image/png" || media.Bytes != 5 {
			t.Fatalf("inline reference changed or remote locator leaked: %+v", media)
		}
		return json.RawMessage(`{"text":"{\"id\":9007199254740993}"}`), nil
	}}}
	cfg := ecommerceProviderConfig{TextTimeout: time.Second, TextProvider: &generation.Config{Model: "fixture"}}
	var result json.RawMessage
	if err := runtime.ecommerceChatJSON(context.Background(), cfg, "task", "system", "prompt", []string{inline}, &result); err != nil {
		t.Fatal(err)
	}
	if string(result) != `{"id":9007199254740993}` {
		t.Fatalf("model JSON changed: %s", result)
	}
	for _, reference := range []string{"https://example.test/reference.png", "/api/resources/r/file", "blob:reference", "data:image/png;base64,invalid!"} {
		if err := runtime.ecommerceChatJSON(context.Background(), cfg, "task", "system", "prompt", []string{inline, reference}, &result); err == nil {
			t.Fatalf("unadmitted reference reached provider: %q", reference)
		}
	}
	if calls != 1 {
		t.Fatalf("invalid references triggered %d provider calls", calls-1)
	}
}
