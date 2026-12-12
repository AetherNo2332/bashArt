package adapters

import (
	"encoding/json"

	libraryapp "yingce/backend/internal/assets/library/application"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/model"
	projectapp "yingce/backend/internal/project/application"
)

// CharacterCardOwner supplies the project character card merged into library
// list payloads. Composition passes the process-wide project runtime; nil keeps
// the asset payload unchanged instead of inventing card fields.
type CharacterCardOwner interface {
	CharacterCard(string, *model.Asset) (projectapp.CharacterCardSummary, error)
}

// LibraryProjection implements libraryapp.Projection for asset library lists.
type LibraryProjection struct{ owner CharacterCardOwner }

var _ libraryapp.Projection = LibraryProjection{}

// NewLibraryProjection binds the list projection to the project character owner.
func NewLibraryProjection(owner CharacterCardOwner) LibraryProjection {
	return LibraryProjection{owner: owner}
}

func (p LibraryProjection) ListPayload(asset model.Asset) json.RawMessage {
	return canvas.ClientAssetListPayload(asset)
}

func (p LibraryProjection) CharacterPayload(userID string, asset model.Asset, raw json.RawMessage) json.RawMessage {
	if nilOwner(p.owner) {
		return raw
	}
	card, err := p.owner.CharacterCard(userID, &asset)
	if err != nil {
		return raw
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil || payload == nil {
		return raw
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(payload["data"], &data); err != nil || data == nil {
		data = make(map[string]json.RawMessage)
	}
	fields := struct {
		Definition            json.RawMessage `json:"definition"`
		Version               int             `json:"version"`
		VisualStatus          string          `json:"visualStatus"`
		VoiceStatus           string          `json:"voiceStatus"`
		CoverStorageKey       string          `json:"coverStorageKey,omitempty"`
		VoiceName             *string         `json:"voiceName,omitempty"`
		VoiceSampleStorageKey string          `json:"voiceSampleStorageKey,omitempty"`
	}{Definition: card.Definition, Version: card.Version, VisualStatus: card.VisualStatus, VoiceStatus: card.VoiceStatus}
	if cover := characterCoverResourceID(card); cover != "" {
		fields.CoverStorageKey = "resource:" + cover
	}
	if card.Voice != nil {
		fields.VoiceName = &card.Voice.Profile.Name
		if card.Voice.Profile.SampleResourceID != "" {
			fields.VoiceSampleStorageKey = "resource:" + card.Voice.Profile.SampleResourceID
		}
	}
	patch, err := json.Marshal(fields)
	if err != nil {
		return raw
	}
	var updates map[string]json.RawMessage
	if err := json.Unmarshal(patch, &updates); err != nil {
		return raw
	}
	for key, value := range updates {
		data[key] = value
	}
	payload["data"], err = json.Marshal(data)
	if err != nil {
		return raw
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return raw
	}
	return encoded
}

func characterCoverResourceID(card projectapp.CharacterCardSummary) string {
	for _, role := range []string{"turnaround_sheet", "primary", "front"} {
		for _, representation := range card.Representations {
			if representation.Role == role && representation.ResourceID != "" {
				return representation.ResourceID
			}
		}
	}
	return ""
}
