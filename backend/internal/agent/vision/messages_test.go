package vision

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestProjectionPreservesEmptyMessages(t *testing.T) {
	for _, input := range []json.RawMessage{nil, json.RawMessage(`null`), json.RawMessage(`[]`)} {
		projected, err := ProjectMessages(input, Budget{})
		if err != nil || !bytes.Equal(input, projected.Messages) {
			t.Fatalf("projection of %s: %s, %v", input, projected.Messages, err)
		}
		tail, err := AppendDeliveryMessages(input, nil, nil)
		if err != nil || !bytes.Equal(input, tail.Messages) {
			t.Fatalf("tail of %s: %s, %v", input, tail.Messages, err)
		}
	}
}

func TestHistoricalProjectionRespectsAuthorizationAndPreservesUnknownFields(t *testing.T) {
	caption := `receipt {"nodeId":"n"}`
	content, _ := json.Marshal([]any{
		map[string]string{"type": "text", "text": caption},
		map[string]any{"type": "image_url", "image_url": map[string]string{"url": "resource:r"}},
	})
	input := json.RawMessage(`[{"role":"user","unknown":{"big":9007199254740993,"empty":[]},"content":` + string(content) + `}]`)
	history := map[HistoricalImage]bool{{Key: "resource:r", Caption: caption}: true}
	allowed, err := ProjectHistoricalMessages(input, history, map[string]bool{"resource:r": true})
	if err != nil || !bytes.Equal(allowed.Messages, input) {
		t.Fatalf("authorized image changed: %s, %v", allowed.Messages, err)
	}
	denied, err := ProjectHistoricalMessages(input, history, nil)
	if err != nil {
		t.Fatal(err)
	}
	var messages []map[string]json.RawMessage
	if err := json.Unmarshal(denied.Messages, &messages); err != nil {
		t.Fatal(err)
	}
	if string(messages[0]["unknown"]) != `{"big":9007199254740993,"empty":[]}` || bytes.Contains(messages[0]["content"], []byte(`"image_url"`)) {
		t.Fatalf("incorrect redaction: %s", denied.Messages)
	}
	if len(denied.Replacements) != 1 || denied.Replacements[0].MessageIndex != 0 || denied.Replacements[0].PartIndex != 1 || len(denied.AppendMessages) != 0 {
		t.Fatalf("incorrect localized historical edits: %+v", denied)
	}
}

func TestDeliveryReceiptIsCloned(t *testing.T) {
	inspections := json.RawMessage(`[{"Receipt":{"nodeId":"n","imagePending":true,"extra":9007199254740993},"ResourceSHA":"sha","ImageURL":"resource:r"}]`)
	original := bytes.Clone(inspections)
	result, err := AppendDeliveryMessages(json.RawMessage(`[]`), inspections, []string{"note"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(inspections, original) || len(result.Deliveries) != 1 || result.Deliveries[0].SHA256 != "sha" {
		t.Fatalf("receipt mutated or delivery lost: %+v", result)
	}
	if !bytes.Contains(result.Messages, []byte(`imageAttached`)) || bytes.Contains(result.Messages, []byte(`imagePending`)) || !bytes.Contains(result.Messages, []byte(`9007199254740993`)) {
		t.Fatalf("incorrect attached receipt: %s", result.Messages)
	}
	if len(result.AppendMessages) != 2 || !bytes.Contains(result.AppendMessages[1], []byte(`imageAttached`)) {
		t.Fatalf("missing localized tail messages: %+v", result)
	}
}

func TestProjectMessagesAppliesImageReplacement(t *testing.T) {
	caption := `receipt {"nodeId":"n","sha256":"sha"}`
	content, _ := json.Marshal([]any{
		map[string]string{"type": "text", "text": caption},
		map[string]any{"type": "image_url", "image_url": map[string]string{"url": "resource:r"}},
	})
	input := json.RawMessage(`[{"role":"user","extra":[],"content":` + string(content) + `}]`)
	result, err := ProjectMessages(input, Budget{MaxImages: 1, MaxCost: 1}, map[string]string{"n": "sha"})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(result.Messages, []byte(`"image_url"`)) || !bytes.Contains(result.Messages, []byte(`"extra":[]`)) || string(result.Inspections) != "null" {
		t.Fatalf("incorrect projection: %+v", result)
	}
	if len(result.Replacements) != 1 || result.Replacements[0].MessageIndex != 0 || result.Replacements[0].PartIndex != 1 {
		t.Fatalf("incorrect localized image edit: %+v", result)
	}
}

func TestHistoricalProjectionPreservesJSONNumbersAndEmptyContent(t *testing.T) {
	input := json.RawMessage(`[{"role":"user","content":[{"type":"text","text":"receipt {\"nodeId\":\"n\"}"},{"type":"image_url","image_url":{"url":"resource:r"}}],"integer":9007199254740993,"decimal":1.25,"zero":0},{"role":"user","content":[]},{"role":"user","content":null}]`)
	result, err := ProjectHistoricalMessages(input, map[HistoricalImage]bool{
		{Key: "resource:r", Caption: `receipt {"nodeId":"n"}`}: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var messages []map[string]json.RawMessage
	if err := json.Unmarshal(result.Messages, &messages); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"integer": "9007199254740993", "decimal": "1.25", "zero": "0"} {
		if string(messages[0][key]) != want {
			t.Fatalf("%s changed: %s", key, messages[0][key])
		}
	}
	if string(messages[1]["content"]) != "[]" || string(messages[2]["content"]) != "null" {
		t.Fatalf("empty content changed: %s", result.Messages)
	}
	// The host's UseNumber decoder preserves precision, but JSON cannot retain
	// whether the original in-memory integer was an int, int64, or json.Number.
	decoder := json.NewDecoder(bytes.NewReader(result.Messages))
	decoder.UseNumber()
	var decoded []map[string]any
	if err := decoder.Decode(&decoded); err != nil {
		t.Fatal(err)
	}
	if number, ok := decoded[0]["integer"].(json.Number); !ok || string(number) != "9007199254740993" {
		t.Fatalf("host decode lost integer precision: %#v", decoded[0]["integer"])
	}
}
