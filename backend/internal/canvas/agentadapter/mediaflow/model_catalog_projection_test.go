package mediaflow

import (
	"encoding/json"
	"testing"
)

func TestModelGroupQuotePreservesIntegerPrecisionAndCoverage(t *testing.T) {
	raw := json.RawMessage(`{"models":[{"selectionId":"priced","quote":{"status":"available","amountMicrocredits":9007199254740993,"estimated":true}},{"selectionId":"missing"},{"selectionId":"unavailable","quote":{"status":"unavailable","amountMicrocredits":1}}]}`)
	group, err := GroupQuote(raw, 3)
	if err != nil {
		t.Fatal(err)
	}
	if group == nil || group.Complete || group.RowCount != 3 || len(group.Quotes) != 1 {
		t.Fatalf("unexpected quote coverage: %+v", group)
	}
	quote := group.Quotes[0]
	if quote.AmountMicrocredits != int64(27021597764222979) || !quote.Estimated || quote.SelectionID != "priced" || quote.RowCount != 3 {
		t.Fatalf("integer quote changed: %+v", quote)
	}
}

func TestModelGroupQuoteRejectsInvalidAmounts(t *testing.T) {
	for _, amount := range []string{"9223372036854775807", "-1", "1.5", "9223372036854775808"} {
		t.Run(amount, func(t *testing.T) {
			raw := json.RawMessage(`{"models":[{"quote":{"status":"available","amountMicrocredits":` + amount + `}}]}`)
			group, err := GroupQuote(raw, 2)
			if err == nil || group != nil {
				t.Fatalf("invalid price published: %+v, %v", group, err)
			}
		})
	}
}

func TestModelGroupQuoteEmptyAndComplete(t *testing.T) {
	for _, raw := range []string{"null", `{}`, `{"models":[]}`, `{"models":[{"quote":{"status":"unavailable"}}]}`} {
		group, err := GroupQuote(json.RawMessage(raw), 2)
		if err != nil || group != nil {
			t.Fatalf("empty catalog produced quote: %s, %+v, %v", raw, group, err)
		}
	}
	raw := json.RawMessage(`{"models":[{"quote":{"status":"available","amountMicrocredits":0}},{"quote":{"status":"available","amountMicrocredits":2}}]}`)
	group, err := GroupQuote(raw, 2)
	if err != nil || group == nil || !group.Complete || len(group.Quotes) != 2 || group.Quotes[1].AmountMicrocredits != 4 {
		t.Fatalf("complete group: %+v, %v", group, err)
	}
	for _, count := range []int{0, -1} {
		if group, err := GroupQuote(raw, count); err != nil || group != nil {
			t.Fatalf("invalid row count produced quote: %+v, %v", group, err)
		}
	}
}

func TestModelIntentSpecsUsesSharedNormalization(t *testing.T) {
	generateAudio := false
	raw, err := IntentSpecs(IntentArgs{Size: " 16:9 ", Quality: " high ", ImageResolution: " 2k ", ImageParameters: " {} ", DurationSeconds: 4, VideoGenerateAudio: &generateAudio})
	if err != nil {
		t.Fatal(err)
	}
	var specs map[string]json.RawMessage
	if err := json.Unmarshal(raw, &specs); err != nil {
		t.Fatal(err)
	}
	for key, expected := range map[string]string{"size": `"16:9"`, "quality": `"high"`, "imageResolution": `"2k"`, "imageParameters": `"{}"`, "durationSeconds": "4", "videoGenerateAudio": "false"} {
		if string(specs[key]) != expected {
			t.Fatalf("%s: got %s, want %s", key, specs[key], expected)
		}
	}
	raw, err = IntentSpecs(IntentArgs{DurationSeconds: -1})
	if err != nil || string(raw) != "{}" {
		t.Fatalf("absent specs changed: %s, %v", raw, err)
	}
}
