package drama

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"yingce/backend/internal/repository"
)

type runtimeFixtureStore struct{ repo *repository.Repository }

var _ StoreTxPort = (*runtimeFixtureStore)(nil)
var _ FilterPort = (*runtimeFixtureStore)(nil)

type dramaRepositoryError struct{ cause, semantic error }

func (e *dramaRepositoryError) Error() string        { return e.cause.Error() }
func (e *dramaRepositoryError) Unwrap() error        { return e.cause }
func (e *dramaRepositoryError) Is(target error) bool { return target == e.semantic }

func runtimeFixtureStoreError(err error) error {
	if err == nil {
		return nil
	}
	pairs := []struct{ source, target error }{
		{gorm.ErrRecordNotFound, ErrRecordNotFound},
		{repository.ErrDramaJobChanged, ErrDramaJobChanged},
		{repository.ErrProjectNameConflict, ErrProjectNameConflict},
		{repository.ErrDramaDraftStarted, ErrDramaDraftStarted},
		{repository.ErrDramaPlanPending, ErrDramaPlanPending},
		{repository.ErrDramaLastEpisode, ErrDramaLastEpisode},
		{repository.ErrDramaEpisodeBusy, ErrDramaEpisodeBusy},
		{repository.ErrDramaEpisodeConfirmRequired, ErrDramaEpisodeConfirmRequired},
		{repository.ErrDramaChaptersChanged, ErrDramaChaptersChanged},
	}
	for _, pair := range pairs {
		if errors.Is(err, pair.source) {
			return &dramaRepositoryError{cause: err, semantic: pair.target}
		}
	}
	return err
}

func decodeFixturePatch(raw json.RawMessage) (map[string]any, error) {
	var fields map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&fields); err != nil {
		return nil, err
	}
	for key, value := range fields {
		switch value := value.(type) {
		case json.Number:
			integer, err := value.Int64()
			if err != nil {
				return nil, fmt.Errorf("drama patch %s: %w", key, err)
			}
			fields[key] = integer
		case map[string]any:
			increment, ok := value["$increment"].(json.Number)
			if !ok || len(value) != 1 || key != "image_version" {
				return nil, fmt.Errorf("invalid drama patch operation: %s", key)
			}
			amount, err := increment.Int64()
			if err != nil {
				return nil, err
			}
			fields[key] = gorm.Expr("image_version + ?", amount)
		}
	}
	return fields, nil
}
