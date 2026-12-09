package agentadapter

import (
	"encoding/json"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
)

// CharacterReadHost resolves immutable card versions without a write runtime.
type CharacterReadHost struct{}

func (CharacterReadHost) CardVersion(repo *repository.Repository, userID, id string) (CharacterCardSummary, error) {
	if repo == nil {
		return CharacterCardSummary{}, projectapp.ErrUnavailable
	}
	version, err := repo.AssetVersion(id)
	if err != nil {
		return CharacterCardSummary{}, err
	}
	card, err := projectapp.ReadCharacterCardVersion(repo, userID, version, repo.IsMissing)
	if err != nil {
		return CharacterCardSummary{}, err
	}
	raw, err := json.Marshal(card)
	if err != nil {
		return CharacterCardSummary{}, err
	}
	var result CharacterCardSummary
	err = json.Unmarshal(raw, &result)
	return result, err
}
func (CharacterReadHost) Create(*repository.Repository, string, CreateRequest) (Created, error) {
	return Created{}, projectapp.ErrUnavailable
}
func (CharacterReadHost) VoiceSampleSupported(mime string) bool {
	return projectapp.IsSupportedVoiceSampleMimeType(mime)
}
