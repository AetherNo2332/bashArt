package application

import (
	"encoding/json"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/generation"
)

// CommandModelProfile is a transaction catalog projection without dynamic maps.
type CommandModelProfile struct {
	Capability     string
	Available      bool
	CapabilityJSON json.RawMessage
}

type CommandReferenceLimit struct {
	Mode                string
	Image, Video, Audio int
}

// CommandReferenceLimits aggregates maxima, independently of user model grants.
// Task admission and billing still perform authorization for the chosen model.
func CommandReferenceLimits(models []CommandModelProfile) ([]CommandReferenceLimit, error) {
	limits := map[string]CommandReferenceLimit{}
	for _, item := range models {
		mode := analytics.NormalizeCapability(item.Capability)
		if !item.Available || (mode != "image" && mode != "video") {
			continue
		}
		var profile generation.ModelCapabilityConfig
		if err := json.Unmarshal(item.CapabilityJSON, &profile); err != nil {
			return nil, err
		}
		v := limits[mode]
		v.Mode = mode
		if mode == "image" && profile.Image != nil {
			v.Image = max(v.Image, profile.Image.References.MaxImages)
		}
		if mode == "video" && profile.Video != nil {
			v.Image = max(v.Image, profile.Video.References.MaxImages)
			v.Video = max(v.Video, profile.Video.References.MaxVideos)
			v.Audio = max(v.Audio, profile.Video.References.MaxAudios)
		}
		limits[mode] = v
	}
	out := make([]CommandReferenceLimit, 0, len(limits))
	for _, mode := range []string{"image", "video"} {
		if v, ok := limits[mode]; ok {
			out = append(out, v)
		}
	}
	return out, nil
}
