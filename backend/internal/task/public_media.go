package task

import (
	"encoding/json"
	"strings"
)

var mediaResultFields = []string{"images", "image", "video", "videos", "audio", "audios", "attachments", "posterUrl", "posterURL", "thumbnailUrl", "thumbnailURL", "coverUrl", "coverURL", "dataUrl", "url", "resultUrl", "outputUrl", "content", "poster", "thumbnail", "cover"}

func publicTaskMediaJSON(raw string) string {
	var result map[string]any
	if json.Unmarshal([]byte(raw), &result) != nil {
		return raw
	}
	switch result["mode"] {
	case "image", "video", "audio":
	default:
		return raw
	}
	if !stripUnmanagedMediaLinks(result) {
		return raw
	}
	if encoded, err := json.Marshal(result); err == nil {
		return string(encoded)
	}
	return ""
}

func stripUnmanagedMediaLinks(result map[string]any) bool {
	changed := false
	for _, key := range mediaResultFields {
		if value, exists := result[key]; exists {
			if redacted, strip := redactMediaOutputValue(value); strip {
				changed = true
				if redacted == nil {
					delete(result, key)
				} else {
					result[key] = redacted
				}
			}
		}
	}
	return changed
}

func redactMediaOutputValue(value any) (any, bool) {
	switch item := value.(type) {
	case string:
		lower := strings.ToLower(strings.TrimSpace(item))
		for _, prefix := range []string{"https:", "http:", "//", "data:", "file:", "blob:"} {
			if strings.HasPrefix(lower, prefix) {
				return nil, true
			}
		}
	case map[string]any:
		return item, stripUnmanagedMediaLinks(item)
	case []any:
		changed := false
		for i, child := range item {
			redacted, strip := redactMediaOutputValue(child)
			item[i], changed = redacted, changed || strip
		}
		return item, changed
	}
	return value, false
}
