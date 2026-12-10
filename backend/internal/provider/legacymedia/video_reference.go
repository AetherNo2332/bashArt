package legacymedia

import (
	"errors"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/provider"
)

// SeedanceVideosMediaURL selects a reference accepted by the legacy /videos API.
func SeedanceVideosMediaURL(media generation.Media) (string, error) {
	value := strings.TrimSpace(media.DataURL)
	if strings.HasPrefix(value, "data:") {
		return value, nil
	}
	value = strings.TrimSpace(media.URL)
	if strings.HasPrefix(value, "data:") || provider.IsPublicMediaURL(value) {
		return value, nil
	}
	return "", errors.New("Seedance /videos 参考素材需要公网 URL 或 data URL")
}
