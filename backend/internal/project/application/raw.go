package application

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"yingce/backend/internal/model"
	projectmod "yingce/backend/internal/project"
)

func decodeJSON(raw []byte, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err != nil {
			return err
		}
		return errors.New("unexpected trailing JSON value")
	}
	return nil
}

func normalizedCharacterDefinition(raw json.RawMessage) (json.RawMessage, error) {
	var value map[string]any
	if len(raw) > 0 {
		if err := decodeJSON(raw, &value); err != nil {
			return nil, err
		}
	}
	return projectmod.NormalizedCharacterDefinition(value)
}

// FinalizeCharacterTurnaroundTask keeps the resource and version transaction in project.
func (s *Runtime) FinalizeCharacterTurnaroundTask(task model.Task, result json.RawMessage) (bool, error) {
	if !strings.Contains(task.InputJSON, "character_turnaround") {
		return false, nil
	}
	var value map[string]any
	if err := decodeJSON(result, &value); err != nil {
		return false, err
	}
	return s.finalizeCharacterTurnaroundTask(task, value)
}

type AssetImageFinalization struct {
	Applied bool
	Result  json.RawMessage
}

// FinalizeProjectAssetImageTask returns the full result, including the binding status.
func (s *Runtime) FinalizeProjectAssetImageTask(task model.Task, result json.RawMessage) (AssetImageFinalization, error) {
	if !strings.Contains(task.InputJSON, "project_asset_image") {
		return AssetImageFinalization{Result: result}, nil
	}
	var value map[string]any
	if err := decodeJSON(result, &value); err != nil {
		return AssetImageFinalization{}, err
	}
	if value == nil && bytes.Contains([]byte(task.InputJSON), []byte("project_asset_image")) {
		return AssetImageFinalization{}, errors.New("asset image task result must be an object")
	}
	applied, err := s.finalizeProjectAssetImageTask(task, value)
	if err != nil {
		return AssetImageFinalization{}, err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return AssetImageFinalization{}, err
	}
	return AssetImageFinalization{Applied: applied, Result: encoded}, nil
}
