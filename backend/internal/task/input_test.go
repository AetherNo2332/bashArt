package task

import (
	"encoding/json"
	"errors"
	"math"
	"testing"
)

func TestNormalizeInputPreservesLargeIntegersThroughSerialization(t *testing.T) {
	for _, raw := range []string{"9007199254740993", "-9007199254740993", "9223372036854775807", "18446744073709551615", "9.007199254740993e15"} {
		t.Run(raw, func(t *testing.T) {
			input := map[string]any{"referenceImages": []any{map[string]any{"bytes": json.Number(raw)}}}
			normalized, err := NormalizeInput(input)
			if err != nil {
				t.Fatal(err)
			}
			value := normalized["referenceImages"].([]any)[0].(map[string]any)["bytes"]
			if number, ok := value.(json.Number); !ok || number.String() != raw {
				t.Fatalf("large integer = %#v (%T), want json.Number(%q)", value, value, raw)
			}
			encoded, err := json.Marshal(normalized)
			if err != nil {
				t.Fatal(err)
			}
			var persisted struct {
				References []struct {
					Bytes json.Number `json:"bytes"`
				} `json:"referenceImages"`
			}
			if err := json.Unmarshal(encoded, &persisted); err != nil || persisted.References[0].Bytes.String() != raw {
				t.Fatalf("persisted integer = %s, error = %v", encoded, err)
			}
		})
	}
	// The production host restores resource sizes as int64 before normalization.
	normalized, err := NormalizeInput(map[string]any{
		"referenceImages": []any{map[string]any{"bytes": int64(9007199254740993)}},
		"metadata":        map[string]any{"assetId": 7},
		"textOptions":     map[string]any{"maxOutputTokens": 8192},
	})
	if err != nil {
		t.Fatal(err)
	}
	if normalized["referenceImages"].([]any)[0].(map[string]any)["bytes"] != json.Number("9007199254740993") {
		t.Fatalf("typed resource size = %#v, error = %v", normalized, err)
	}
	if normalized["metadata"].(map[string]any)["assetId"] != float64(7) || normalized["textOptions"].(map[string]any)["maxOutputTokens"] != float64(8192) {
		t.Fatalf("small domain integers changed type: %#v", normalized)
	}
}

func TestNormalizeInputKeepsLegacySmallNumberTypes(t *testing.T) {
	for _, raw := range []string{"0", "42", "-42", "9007199254740992", "-9007199254740992", "0.125", "-1.25", "1e3", "1e-3", "9007199254740993.5"} {
		t.Run(raw, func(t *testing.T) {
			normalized, err := NormalizeInput(map[string]any{"number": json.Number(raw)})
			if err != nil {
				t.Fatal(err)
			}
			var expected float64
			if err := json.Unmarshal([]byte(raw), &expected); err != nil {
				t.Fatal(err)
			}
			if value, ok := normalized["number"].(float64); !ok || value != expected {
				t.Fatalf("number = %#v (%T), want float64(%v)", normalized["number"], normalized["number"], expected)
			}
		})
	}
	for _, value := range []any{math.NaN(), json.Number("1e400")} {
		if _, err := NormalizeInput(map[string]any{"number": value}); err == nil {
			t.Fatalf("invalid legacy number accepted: %v", value)
		}
	}
}

func TestValidateTypeAllowsKnownAndVideoSuffixes(t *testing.T) {
	for _, taskType := range []string{"text", "canvas_text", "canvas_image", "canvas_video", "canvas_audio", "video_t2v"} {
		if err := ValidateType(taskType); err != nil {
			t.Fatalf("known type %q rejected: %v", taskType, err)
		}
	}
	for _, taskType := range []string{"", "video_", "unknown"} {
		if err := ValidateType(taskType); err == nil {
			t.Fatalf("invalid type %q accepted", taskType)
		}
	}
}

func TestNormalizeInputCompactAndImageParameters(t *testing.T) {
	input := map[string]any{
		"config":         map[string]any{"imageParameters": `{"size":"1024x1024","count":2}`},
		"canvasSnapshot": map[string]any{"image": "data:image/png;base64,AAAA", "title": "keep"},
		"nonJSONChannel": "private",
	}
	normalized, err := NormalizeInput(input)
	if err != nil {
		t.Fatal(err)
	}
	config := normalized["config"].(map[string]any)
	if parameters, ok := config["imageParameters"].(map[string]any); !ok || parameters["size"] != "1024x1024" || parameters["count"] != float64(2) {
		t.Fatalf("image parameters not decoded: %+v", config)
	}
	snapshot := normalized["canvasSnapshot"].(map[string]any)
	if snapshot["image"] != "" || snapshot["title"] != "keep" {
		t.Fatalf("data URL not compacted: %+v", snapshot)
	}
	if normalized["nonJSONChannel"] == nil {
		t.Fatalf("normalization dropped a key: %+v", normalized)
	}
}

func TestNormalizeInputRejectsBrokenImageParameters(t *testing.T) {
	_, err := NormalizeInput(map[string]any{"config": map[string]any{"imageParameters": "not-json"}})
	var invalid *InvalidInputError
	if !errors.As(err, &invalid) || invalid.Message == "" {
		t.Fatalf("expected InvalidInputError, got %v", err)
	}
}

func TestWorkbenchKindRequiresTrustedMetadata(t *testing.T) {
	input := map[string]any{"mode": "image", "metadata": map[string]any{"source": "workbench", "workbenchKind": "image"}}
	if got := WorkbenchKind(input, "canvas_image"); got != "image" {
		t.Fatalf("workbench kind = %q", got)
	}
	if got := WorkbenchKind(input, "canvas_video"); got != "" {
		t.Fatalf("mismatched task type archived: %q", got)
	}
	input["mode"] = "video"
	if got := WorkbenchKind(input, "canvas_image"); got != "" {
		t.Fatalf("mode mismatch archived: %q", got)
	}
}
