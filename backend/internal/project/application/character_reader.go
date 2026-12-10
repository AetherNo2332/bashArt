package application

import (
	"encoding/json"
	"errors"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// CharacterCardStore is the complete read surface for a version-pinned card.
type CharacterCardStore interface {
	AssetRepresentations(string) ([]model.AssetRepresentation, error)
	CharacterVoiceBinding(string) (*model.CharacterVoiceBinding, error)
	VoiceProfileForUser(string, string) (*model.VoiceProfile, error)
}

// ReadCharacterCardVersion accepts an optional host classifier for legacy stores.
// Stores mapped to ErrNotFound need no classifier; no storage errors are rewritten.
func ReadCharacterCardVersion(store CharacterCardStore, userID string, version *model.AssetVersion, missing ...func(error) bool) (CharacterCardSummary, error) {
	if isNil(store) || version == nil {
		return CharacterCardSummary{}, ErrUnavailable
	}
	isMissing := func(err error) bool { return errors.Is(err, ErrNotFound) }
	if len(missing) > 0 {
		if missing[0] == nil {
			return CharacterCardSummary{}, ErrUnavailable
		}
		isMissing = missing[0]
	}

	definition := map[string]any{}
	if err := decodeJSON([]byte(version.DefinitionJSON), &definition); err != nil {
		return CharacterCardSummary{}, err
	}
	stored, err := store.AssetRepresentations(version.ID)
	if err != nil {
		return CharacterCardSummary{}, err
	}
	representations := make([]CharacterRepresentationSummary, 0, len(stored))
	roles := make(map[string]bool, len(stored))
	for _, representation := range stored {
		origin := map[string]any{}
		_ = decodeJSON([]byte(representation.MetadataJSON), &origin)
		representations = append(representations, CharacterRepresentationSummary{ID: representation.ID, ResourceID: representation.ResourceID, MediaType: representation.MediaType, Role: representation.Role,
			SourceNodeID: kernel.TruncateRunes(kernel.StringValue(origin["sourceNodeId"]), 120), SourceCanvasID: kernel.TruncateRunes(kernel.StringValue(origin["sourceCanvasId"]), 128), ReusedFromRole: kernel.TruncateRunes(kernel.StringValue(origin["reusedFromRole"]), 40)})
		roles[representation.Role] = true
	}
	visualStatus := "missing"
	// 新角色只需要一张完整的三视图设定图；旧版本的三张视图仍按原规则兼容读取。
	if roles["turnaround_sheet"] || (roles["front"] && roles["side"] && roles["back"]) {
		visualStatus = "ready"
	} else if len(representations) > 0 {
		visualStatus = "partial"
	}
	var voice *CharacterVoiceSummary
	voiceStatus := "missing"
	binding, bindingErr := store.CharacterVoiceBinding(version.ID)
	if bindingErr == nil && binding != nil {
		profile, profileErr := store.VoiceProfileForUser(userID, binding.VoiceProfileID)
		if profileErr == nil && profile != nil && profile.Status == "active" {
			voice = &CharacterVoiceSummary{Profile: voiceProfileSummary(*profile), Instructions: binding.Instructions}
			voiceStatus = "ready"
		} else {
			voiceStatus = "unavailable"
		}
	} else if !isMissing(bindingErr) {
		return CharacterCardSummary{}, bindingErr
	}
	return CharacterCardSummary{VersionID: version.ID, Version: version.Version, Definition: json.RawMessage(version.DefinitionJSON), Representations: representations, Voice: voice, VisualStatus: visualStatus, VoiceStatus: voiceStatus}, nil
}
