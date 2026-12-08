package workbench

import "testing"

func TestPlatformParametersRejectsInvalidKind(t *testing.T) {
	if _, err := PlatformParameters("invalid", nil); err == nil {
		t.Fatal("invalid workbench kind must reject parameter conversion")
	}
}

func TestApplyMetadataAndSlotsKeepsWorkbenchAttribution(t *testing.T) {
	entry := map[string]any{"resourceId": " resource ", "role": "first_frame"}
	input := map[string]any{
		"metadata":        map[string]any{"application": "ecommerce", "source": "creation_platform"},
		"referenceImages": []any{entry},
	}
	resolved := &TaskResolution{Input: map[string]any{"metadata": map[string]any{
		"source": "workbench", "workbenchKind": KindVideo,
		"batch": map[string]any{"id": "batch-0001", "index": 0, "count": 1},
	}}}
	ApplyMetadataAndSlots(input, "project", TaskInput{References: []TaskReference{
		{ResourceID: "resource", SlotKey: " first-frame "},
	}}, resolved)
	metadata := input["metadata"].(map[string]any)
	if metadata["source"] != "workbench" || metadata["application"] != "ecommerce" || metadata["ecommerceProjectId"] != "project" || metadata["batch"] == nil {
		t.Fatalf("workbench attribution lost: %+v", metadata)
	}
	if entry["slotKey"] != "first-frame" || entry["role"] != "first_frame" {
		t.Fatalf("reference attribution lost: %+v", entry)
	}
}
