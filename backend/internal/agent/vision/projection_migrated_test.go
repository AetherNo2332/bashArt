package vision

import (
	"bytes"
	"encoding/json"
	"testing"

	"yingce/backend/internal/provider"
)

// Ported from bootstrap/legacy_cloud_agent_vision_batch_test.go.
func TestVisionProjectionBoundsEntireRequestAndPreservesSource(t *testing.T) {
	var parts []any
	for index, id := range []string{"a", "b", "c", "d", "e"} {
		parts = append(parts, projectionTestParts(index, id, id, nil)...)
	}
	canonical := []map[string]any{{"role": "user", "content": parts}}
	before, _ := json.Marshal(canonical)
	projected, err := ProjectMessages(before, Budget{MaxImages: 2, MaxCost: 16})
	if err != nil {
		t.Fatal(err)
	}
	var batch []struct{ ImageURL string }
	if err := json.Unmarshal(projected.Inspections, &batch); err != nil {
		t.Fatal(err)
	}
	if len(batch) != 2 || projectionTestImageCount(t, projected.Messages) != 2 {
		t.Fatalf("whole request not bounded: %+v", projected)
	}
	if len(projected.Replacements) != 3 || len(projected.AppendMessages) != 1 {
		t.Fatalf("missing positional batching edits: %+v", projected)
	}
	after, _ := json.Marshal(canonical)
	if string(before) != string(after) {
		t.Fatal("durable source changed")
	}
	var projectedMessages []map[string]json.RawMessage
	if err := json.Unmarshal(projected.Messages, &projectedMessages); err != nil {
		t.Fatal(err)
	}
	projectedMessages = append(projectedMessages, map[string]json.RawMessage{
		"role":    json.RawMessage(`"tool"`),
		"content": json.RawMessage(`"{\"nodeId\":\"a\",\"sha256\":\"a\",\"imageAttached\":false,\"visionCache\":{\"short\":\"cat\"}}"`),
	})
	next, err := ProjectMessages(before, Budget{MaxImages: 2, MaxCost: 16}, map[string]string{"a": "a", "b": "b"})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(next.Inspections, &batch); err != nil {
		t.Fatal(err)
	}
	if len(batch) != 2 || projectionTestImageCount(t, next.Messages) != 2 {
		t.Fatalf("summarized image was resent: %+v", batch)
	}
	if !bytes.Equal(before, rawCanonicalForProjectionTest(t, canonical)) {
		t.Fatal("durable source changed")
	}
}

func rawCanonicalForProjectionTest(t *testing.T, canonical []map[string]any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(canonical)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Ported from bootstrap/legacy_cloud_agent_vision_reinspection_test.go.
func TestVisionProjectionAdmitsSingleImageRefreshAfterSavedSummary(t *testing.T) {
	sha := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	canonical := []map[string]any{
		{"role": "tool", "content": `{"nodeId":"cat","sha256":"` + sha + `","imageAttached":false,"visionCache":{"short":"old observation"}}`},
		{"role": "user", "content": projectionTestParts(0, "cat", sha, map[string]any{
			"purpose": "inspect", "forceImage": true, "comparisonId": "step:refresh", "repeat": true, "imageAttached": true,
		})},
	}
	raw, _ := json.Marshal(canonical)
	projected, err := ProjectMessages(raw, Budget{MaxImages: 1, MaxCost: 16}, map[string]string{"cat": sha}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var batch []struct{ ImageURL string }
	if err := json.Unmarshal(projected.Inspections, &batch); err != nil {
		t.Fatal(err)
	}
	if len(batch) != 1 || batch[0].ImageURL != "resource:cat" {
		t.Fatalf("inspect refresh must bypass saved summary and old SHA delivery: %+v", batch)
	}
}

func projectionTestParts(index int, id, sha string, receipt map[string]any) []any {
	if receipt == nil {
		receipt = map[string]any{}
	}
	receipt["nodeId"], receipt["sha256"] = id, sha
	raw, _ := json.Marshal(receipt)
	return []any{
		map[string]any{"type": "text", "text": provider.VisionImageCaption(index) + string(raw)},
		map[string]any{"type": "image_url", "image_url": map[string]string{"url": "resource:" + id}},
	}
}

func projectionTestImageCount(t *testing.T, raw json.RawMessage) int {
	t.Helper()
	var messages []struct{ Content json.RawMessage }
	if err := json.Unmarshal(raw, &messages); err != nil {
		t.Fatal(err)
	}
	var parts []struct{ Type string }
	if err := json.Unmarshal(messages[0].Content, &parts); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, part := range parts {
		if part.Type == "image_url" {
			count++
		}
	}
	return count
}
