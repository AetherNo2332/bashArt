package application

import (
	"encoding/json"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
)

// SystemSelectionStore is the complete read contract for channel selection.
// Transaction callers supply their own store and capability normalization.
type SystemSelectionStore interface {
	SystemChannel(string) (*model.ModelChannel, error)
	ChannelModelState(string, string) (json.RawMessage, error)
}

type SystemSelection struct {
	store     SystemSelectionStore
	normalize func(json.RawMessage) (json.RawMessage, error)
}

func NewSystemSelection(store SystemSelectionStore, normalize func(json.RawMessage) (json.RawMessage, error)) (*SystemSelection, error) {
	if replayNil(store) || normalize == nil {
		return nil, ErrUnavailable
	}
	return &SystemSelection{store: store, normalize: normalize}, nil
}

func (s *SystemSelection) ResolveRaw(access *logicalmodel.Access, raw json.RawMessage, kind, operation string) (json.RawMessage, error) {
	if s == nil {
		return nil, ErrUnavailable
	}
	input, err := decodeObject(raw)
	if err != nil {
		return nil, err
	}
	next, err := s.resolveSystemChannelModelSelection(access, input, kind, operation)
	encoded, encodeErr := json.Marshal(next)
	if encodeErr != nil {
		return nil, encodeErr
	}
	return encoded, err
}

func (r *Runtime) resolveSystemChannelModelSelection(access *logicalmodel.Access, input map[string]any, kind, operation string, prep ...*Preparation) (map[string]any, error) {
	selection, err := NewSystemSelection(r.store, r.models.NormalizedChannelModelCapabilityRaw)
	if err != nil {
		return input, err
	}
	return selection.resolveSystemChannelModelSelection(access, input, kind, operation, prep...)
}
