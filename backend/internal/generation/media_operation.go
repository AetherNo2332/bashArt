// Media selection rules that do not depend on the Agent runtime: choosing a
// video operation from the attached reference kinds, and filling omitted
// media arguments from a model catalog's default options.
package generation

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"yingce/backend/internal/kernel"
)

// SelectVideoOperation picks the operation a video model should be asked for
// given the reference media attached. Plain reference images and first/last
// frames play different roles: plain images prefer reference_to_video and fall
// back to the legacy image_to_video semantics. operations empty means the model
// does not restrict the operation. "" means no declared operation fits.
func SelectVideoOperation(operations []string, defaultOperation string, images, videos, audios int) string {
	var candidates []string
	switch {
	case videos > 0:
		candidates = []string{"reference_to_video"}
	case images > 0:
		candidates = []string{"reference_to_video", "image_to_video"}
	case audios > 0:
		candidates = []string{"audio_to_video", "reference_to_video"}
	default:
		candidates = []string{"text_to_video"}
	}
	if len(operations) == 0 {
		return candidates[0]
	}
	if ContainsCapabilityString(candidates, defaultOperation) && ContainsCapabilityString(operations, defaultOperation) {
		return defaultOperation
	}
	for _, operation := range candidates {
		if ContainsCapabilityString(operations, operation) {
			return operation
		}
	}
	return ""
}

// MediaDefaults is the generation-argument subset a model catalog can supply.
type MediaDefaults struct {
	Mode               string
	Size               string
	Quality            string
	DurationSeconds    int
	VideoGenerateAudio *bool
}

// ApplyMediaCatalogDefaults fills only the fields the caller left empty. A
// malformed video duration is an error rather than a silent fallback: an
// invalid catalog must not turn into a different generation request.
func ApplyMediaCatalogDefaults(current MediaDefaults, defaults map[string]any) (MediaDefaults, error) {
	if defaults == nil {
		return current, nil
	}
	if strings.TrimSpace(current.Size) == "" {
		current.Size = catalogString(defaults["size"])
	}
	if strings.TrimSpace(current.Quality) == "" {
		key := "quality"
		if current.Mode == "video" {
			key = "vquality"
		}
		current.Quality = catalogString(defaults[key])
	}
	if current.Mode != "video" {
		return current, nil
	}
	if current.DurationSeconds == 0 {
		seconds, err := catalogSeconds(defaults["videoSeconds"])
		if err != nil {
			return current, err
		}
		current.DurationSeconds = seconds
	}
	if current.VideoGenerateAudio == nil {
		if value, ok := defaults["videoGenerateAudio"].(bool); ok {
			current.VideoGenerateAudio = &value
		}
	}
	return current, nil
}

func catalogString(value any) string {
	if value == nil {
		return ""
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

// catalogSeconds accepts the JSON-decoded number shapes a catalog can use.
// Non-integral floats are rejected because a fractional duration is not a
// valid request value.
func catalogSeconds(value any) (int, error) {
	switch typed := value.(type) {
	case nil:
		return 0, nil
	case int:
		return typed, nil
	case int32:
		return int(typed), nil
	case int64:
		return int(typed), nil
	case float64:
		if typed != float64(int(typed)) {
			return 0, kernel.BadAuthRequest("模型目录返回的默认视频时长无效")
		}
		return int(typed), nil
	case json.Number:
		seconds, err := typed.Int64()
		if err != nil {
			return 0, kernel.BadAuthRequest("模型目录返回的默认视频时长无效")
		}
		return int(seconds), nil
	case string:
		seconds, err := strconv.Atoi(strings.TrimSpace(typed))
		if err != nil {
			return 0, kernel.BadAuthRequest("模型目录返回的默认视频时长无效")
		}
		return seconds, nil
	default:
		return 0, nil
	}
}
