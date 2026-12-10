package application

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/model"
)

func (s *Runtime) ActiveProjectForUser(userID, projectID string) (*model.Project, error) {
	return s.activeProjectForUser(userID, projectID)
}
func (s *Runtime) EnsureTaskProjectActive(userID, canvasOrProjectID string) error {
	return s.ensureTaskProjectActive(userID, canvasOrProjectID)
}
func (s *Runtime) ProjectAssetSummary(userID, projectID string, asset *model.Asset) (ProjectAssetSummary, error) {
	return s.projectAssetSummary(userID, projectID, asset)
}
func (s *Runtime) CharacterCard(userID string, asset *model.Asset) (CharacterCardSummary, error) {
	return s.characterCard(userID, asset)
}
func (s *Runtime) CharacterCardVersion(userID string, version *model.AssetVersion) (CharacterCardSummary, error) {
	return s.characterCardVersion(userID, version)
}
func (s *Runtime) CharacterRepresentationsForInputs(userID string, inputs []CharacterRepresentationInput, taskID string, now time.Time) ([]model.AssetRepresentation, error) {
	return s.characterRepresentationsForInputs(userID, inputs, taskID, now)
}
func VoiceProfileSummaryForOutput(profile model.VoiceProfile) VoiceProfileSummary {
	return voiceProfileSummary(profile)
}
func NormalizeProjectPage(page, pageSize, maximum int) (int, int) {
	return normalizeProjectPage(page, pageSize, maximum)
}
func MediaTitleFallback(resource *model.Resource) string { return mediaTitleFallback(resource) }
func CanvasReferencesCharacterAsset(raw json.RawMessage, assetID string) (bool, error) {
	return canvasReferencesCharacterAsset(string(raw), assetID)
}

func WorkflowGeneratedEntityID(namespace, taskID string) string {
	return workflowGeneratedEntityID(namespace, taskID)
}
func IsSupportedVoiceSampleMimeType(mime string) bool { return isSupportedVoiceSampleMimeType(mime) }
func (s *Runtime) CharacterVoiceForResource(userID, resourceID, voiceName, instructions string, now time.Time) (*model.CharacterVoiceBinding, error) {
	return s.characterVoiceForResource(userID, resourceID, voiceName, instructions, now)
}
func (s *Runtime) RenameSampleVoiceProfile(userID string, profile *model.VoiceProfile, voiceName string) error {
	return s.renameSampleVoiceProfile(userID, profile, voiceName)
}
func (s *Runtime) ResolveVoiceProfile(userID, voiceProfileID, sampleResourceID, voiceName string) (*model.VoiceProfile, error) {
	return s.resolveVoiceProfile(userID, voiceProfileID, sampleResourceID, voiceName)
}
