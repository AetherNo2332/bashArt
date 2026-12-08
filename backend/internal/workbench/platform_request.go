package workbench

import (
	"strings"

	"yingce/backend/internal/kernel"
)

func PlatformParameters(kind string, parameters map[string]any) (map[string]any, error) {
	if !validKind(kind) {
		return nil, kernel.BadAuthRequest("工作台类型无效")
	}
	out := map[string]any{}
	if kind == KindImage {
		for _, key := range []string{"size", "quality", "imageResolution", "count"} {
			if value, exists := parameters[key]; exists {
				out[key] = value
			}
		}
		return out, nil
	}
	aliases := map[string]string{
		"seconds": "videoSeconds", "ratio": "size", "resolution": "vquality",
		"generateAudio": "videoGenerateAudio", "watermark": "videoWatermark",
	}
	for inputKey, targetKey := range aliases {
		if value, exists := parameters[inputKey]; exists {
			out[targetKey] = value
		}
	}
	return out, nil
}

func ApplyMetadataAndSlots(input map[string]any, projectID string, req TaskInput, resolved *TaskResolution) {
	if input == nil {
		return
	}
	metadata, _ := input["metadata"].(map[string]any)
	if metadata == nil {
		metadata = map[string]any{}
		input["metadata"] = metadata
	}
	if resolved != nil && resolved.Input != nil {
		if resolvedMeta, ok := resolved.Input["metadata"].(map[string]any); ok {
			for key, value := range resolvedMeta {
				metadata[key] = value
			}
		}
	}
	if projectID != "" {
		metadata["ecommerceProjectId"] = projectID
	}
	slotByResource := map[string]string{}
	for _, ref := range req.References {
		if key := strings.TrimSpace(ref.SlotKey); key != "" {
			slotByResource[strings.TrimSpace(ref.ResourceID)] = key
		}
	}
	if len(slotByResource) == 0 {
		return
	}
	for _, field := range []string{"referenceImages", "referenceVideos", "referenceAudios"} {
		list, _ := input[field].([]any)
		for _, raw := range list {
			entry, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if slot := slotByResource[strings.TrimSpace(kernel.StringValue(entry["resourceId"]))]; slot != "" {
				entry["slotKey"] = slot
			}
		}
	}
}
