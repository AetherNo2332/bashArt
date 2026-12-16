package internal

import (
	"fmt"
	"strings"

	"bashart/backend/capability/generation/api"
)

// Deps is the empty dependency statement.
type Deps struct{}

// T derives video operations.
type T struct{}

// New builds the pure operation rule.
func New(deps Deps) (*T, error) { return &T{}, nil }

// DeriveVideoOperation applies GEN-01 role semantics and checks the profile's
// allowed operation list.
func (t *T) DeriveVideoOperation(refs []api.ReferenceInput, allowed []string) (string, error) {
	hasFrame, hasAudio := false, false
	derived := ""
	for _, ref := range refs {
		kind := strings.ToLower(strings.TrimSpace(ref.Kind))
		role := normalizeRole(ref.Role)
		switch kind {
		case "video":
			derived = "reference_to_video"
		case "image":
			if role != "first_frame" && role != "last_frame" {
				derived = "reference_to_video"
			} else {
				hasFrame = true
			}
		case "audio":
			hasAudio = true
		}
		if derived == "reference_to_video" {
			break
		}
	}
	if derived == "" {
		switch {
		case hasFrame:
			derived = "image_to_video"
		case hasAudio:
			derived = "audio_to_video"
		default:
			derived = "text_to_video"
		}
	}
	if allowed == nil {
		return derived, nil
	}
	for _, raw := range allowed {
		if strings.TrimSpace(raw) == derived {
			return derived, nil
		}
	}
	return "", fmt.Errorf("%w: derived %q is not in the allowed operation list", api.ErrOperationUnsupported, derived)
}

func normalizeRole(role string) string {
	trimmed := strings.TrimSpace(role)
	switch strings.ToLower(trimmed) {
	case "first-frame", "first_frame":
		return "first_frame"
	case "last-frame", "last_frame":
		return "last_frame"
	default:
		return trimmed
	}
}
