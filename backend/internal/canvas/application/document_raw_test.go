package application

import (
	"encoding/json"
	"testing"
	"yingce/backend/internal/canvas/contract"
)

func TestBindingRawPreservesNumbersAndAppliesBothOutputs(t *testing.T) {
	meta, refs, err := ApplyStoryboardBindingMetadataRaw(
		json.RawMessage(`{"charge":9007199254740993}`),
		json.RawMessage(`{"referenceImages":[{"id":"image","bytes":9007199254740993}]}`),
		[]contract.ReferenceBinding{{Role: "first-frame", NodeID: "image"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	var metadata struct {
		Charge json.Number `json:"charge"`
		Start  string      `json:"videoStartFrameNodeId"`
	}
	var references struct {
		Images []struct {
			Role  string      `json:"role"`
			Bytes json.Number `json:"bytes"`
		} `json:"referenceImages"`
	}
	if err := json.Unmarshal(meta, &metadata); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(refs, &references); err != nil {
		t.Fatal(err)
	}
	if metadata.Charge.String() != "9007199254740993" || metadata.Start != "image" {
		t.Fatalf("metadata changed: %s", meta)
	}
	if len(references.Images) != 1 || references.Images[0].Role != "first_frame" || references.Images[0].Bytes.String() != "9007199254740993" {
		t.Fatalf("references changed: %s", refs)
	}
}
func TestBindingRawRejectsTrailingValues(t *testing.T) {
	for _, pair := range [][2]string{{`{} {}`, `{}`}, {`{}`, `{} []`}} {
		if _, _, err := ApplyStoryboardBindingMetadataRaw(json.RawMessage(pair[0]), json.RawMessage(pair[1]), nil); err == nil {
			t.Fatal("trailing JSON accepted")
		}
	}
}
