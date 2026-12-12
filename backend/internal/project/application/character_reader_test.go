package application

import (
	"errors"
	"testing"
	"yingce/backend/internal/model"
)

type cardReadStore struct{ bindingError error }

func (s cardReadStore) AssetRepresentations(string) ([]model.AssetRepresentation, error) {
	return []model.AssetRepresentation{}, nil
}
func (s cardReadStore) CharacterVoiceBinding(string) (*model.CharacterVoiceBinding, error) {
	return nil, s.bindingError
}
func (s cardReadStore) VoiceProfileForUser(string, string) (*model.VoiceProfile, error) {
	return nil, errors.New("unexpected voice lookup")
}

func TestCardReaderUsesHostMissingClassifierAndPreservesOtherErrors(t *testing.T) {
	missing := errors.New("legacy missing binding")
	version := &model.AssetVersion{ID: "version", DefinitionJSON: `{"counter":9007199254740993}`}
	card, err := ReadCharacterCardVersion(cardReadStore{missing}, "user", version, func(err error) bool { return errors.Is(err, missing) })
	if err != nil || card.VoiceStatus != "missing" || card.Representations == nil {
		t.Fatalf("card = %+v, %v", card, err)
	}
	failure := errors.New("storage unavailable")
	_, err = ReadCharacterCardVersion(cardReadStore{failure}, "user", version, func(err error) bool { return errors.Is(err, missing) })
	if err != failure {
		t.Fatalf("storage cause lost: %v", err)
	}
	if _, err := ReadCharacterCardVersion(nil, "user", version); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil store: %v", err)
	}
	if _, err := ReadCharacterCardVersion(cardReadStore{}, "user", nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil version: %v", err)
	}
}
