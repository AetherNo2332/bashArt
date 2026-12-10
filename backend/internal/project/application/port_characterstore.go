package application

import (
	"yingce/backend/internal/model"
)

// CharacterStore limits persistence to the operations consumed by project orchestration.
type CharacterStore interface {
	ProjectCharacterAsset(userID string, projectID string, assetID string) (*model.Asset, error)
	UserCharacterAsset(userID string, assetID string) (*model.Asset, error)
	UserCharacterAssetsPage(userID string, query string, page int, pageSize int) ([]model.Asset, int64, error)
	UserCharacterAssetsByIDs(userID string, ids []string) ([]model.Asset, error)
	AssetVersion(id string) (*model.AssetVersion, error)
	AssetRepresentations(assetVersionID string) ([]model.AssetRepresentation, error)
	AssetRepresentationsForTask(taskID string) ([]model.AssetRepresentation, error)
	UnboundCharacterTurnaroundTasks(userID string, projectID string) ([]model.Task, error)
	CharacterVoiceBinding(assetVersionID string) (*model.CharacterVoiceBinding, error)
	VoiceProfileForUser(userID string, id string) (*model.VoiceProfile, error)
	VoiceProfiles(userID string) ([]model.VoiceProfile, error)
	EnsureVoiceProfiles(profiles []model.VoiceProfile) error
	CreateVoiceProfile(profile *model.VoiceProfile) error
	RenameVoiceProfile(userID, id, name string) error
	VoiceProfileBySampleResource(userID string, resourceID string) (*model.VoiceProfile, error)
	CreateUserCharacter(asset *model.Asset, version *model.AssetVersion, representations []model.AssetRepresentation, voice *model.CharacterVoiceBinding) error
	CreateProjectCharacter(projectID string, asset *model.Asset, version *model.AssetVersion, link *model.ProjectAssetLink) error
	SaveCharacterVersion(projectID string, asset *model.Asset, version *model.AssetVersion, representations []model.AssetRepresentation, voice *model.CharacterVoiceBinding) error
	ConfirmProjectCharacterCandidate(candidate *model.ProjectAssetCandidate, asset *model.Asset, version *model.AssetVersion, representations []model.AssetRepresentation, voice *model.CharacterVoiceBinding) error
}
