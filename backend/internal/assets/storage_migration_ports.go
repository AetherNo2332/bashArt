package assets

import (
	"encoding/json"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

// LegacyCanvas is only the owner identity needed by migration; no canvas document maps cross the port.
type LegacyCanvas struct {
	ID     string
	UserID string
}
type LegacyMigrationStore interface {
	Dialect() string
	BackupSQLite(string) error
	AllTasks() ([]model.Task, error)
	SaveLegacyTask(*model.Task) error
	AllAssets() ([]model.Asset, error)
	SaveLegacyAsset(*model.Asset) error
	LegacyCanvases() ([]LegacyCanvas, error)
	LegacyCanvasDocument(LegacyCanvas) (json.RawMessage, error)
	CleanupDuplicateTaskPayloads() error
	Vacuum() error
}
type LegacyMediaPort interface {
	PersistLegacyGeneratedMediaRaw(string, json.RawMessage) (json.RawMessage, error)
	ProtectTaskSecretsRaw(json.RawMessage) (json.RawMessage, error)
	PublicTaskInputJSON(string) string
	SaveLegacyCanvasDocument(userID, id string, before, after json.RawMessage) error
}
type LegacyStorageMigrator struct {
	store   LegacyMigrationStore
	media   LegacyMediaPort
	dataDir string
}

func NewLegacyStorageMigrator(store LegacyMigrationStore, media LegacyMediaPort, dataDir string) (*LegacyStorageMigrator, error) {
	if storage.NilPort(store) || storage.NilPort(media) {
		return nil, storage.ErrUnavailable
	}
	return &LegacyStorageMigrator{store: store, media: media, dataDir: dataDir}, nil
}
