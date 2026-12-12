package adapters

import (
	"encoding/json"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/storage"
)

// LegacyMediaDependencies names the resource, secret, task and canvas ports the
// legacy storage migration reads. Composition supplies each owner explicitly;
// no Host is captured.
type LegacyMediaDependencies struct {
	PersistGeneratedMedia func(string, json.RawMessage) (json.RawMessage, error)
	ProtectTaskSecrets    func(json.RawMessage) (json.RawMessage, error)
	PublicTaskInput       func(string) string
	SaveCanvasDocument    func(string, string, json.RawMessage, json.RawMessage) error
}

// LegacyMedia implements assets.LegacyMediaPort from those ports.
type LegacyMedia struct{ deps LegacyMediaDependencies }

var _ assets.LegacyMediaPort = LegacyMedia{}

// NewLegacyMedia binds the migration media port; every owner function must be
// present or the migrator fails closed during composition.
func NewLegacyMedia(deps LegacyMediaDependencies) (LegacyMedia, error) {
	if deps.PersistGeneratedMedia == nil || deps.ProtectTaskSecrets == nil || deps.PublicTaskInput == nil || deps.SaveCanvasDocument == nil {
		return LegacyMedia{}, storage.ErrUnavailable
	}
	return LegacyMedia{deps: deps}, nil
}

func (m LegacyMedia) PersistLegacyGeneratedMediaRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	return m.deps.PersistGeneratedMedia(userID, raw)
}

func (m LegacyMedia) ProtectTaskSecretsRaw(raw json.RawMessage) (json.RawMessage, error) {
	return m.deps.ProtectTaskSecrets(raw)
}

func (m LegacyMedia) PublicTaskInputJSON(raw string) string {
	return m.deps.PublicTaskInput(raw)
}

func (m LegacyMedia) SaveLegacyCanvasDocument(userID, id string, before, after json.RawMessage) error {
	return m.deps.SaveCanvasDocument(userID, id, before, after)
}
