package bootstrap

import (
	"encoding/json"

	"yingce/backend/internal/assets"
	resourceadapters "yingce/backend/internal/assets/resource/adapters"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/repository"
	storagestore "yingce/backend/internal/repository/storagestore"
	"yingce/backend/internal/storage"
	taskmod "yingce/backend/internal/task"
)

func newLegacyStorageMigrator(repo *repository.Repository, svc *Host, dataDir string) (*assets.LegacyStorageMigrator, error) {
	if repo == nil || svc == nil || svc.ResourceService == nil {
		return nil, storage.ErrUnavailable
	}
	media, err := resourceadapters.NewLegacyMedia(resourceadapters.LegacyMediaDependencies{
		PersistGeneratedMedia: func(userID string, raw json.RawMessage) (json.RawMessage, error) {
			return svc.ResourceService.PersistGeneratedMediaResultRaw(userID, raw, true)
		},
		ProtectTaskSecrets: func(raw json.RawMessage) (json.RawMessage, error) { return svc.ProtectTaskSecretsRaw(raw) },
		PublicTaskInput:    func(raw string) string { return taskmod.PublicTaskInputJSON(raw) },
		SaveCanvasDocument: func(userID, id string, before, after json.RawMessage) error {
			if svc.AgentCanvasDocuments == nil {
				return canvasapp.ErrUnavailable
			}
			return svc.AgentCanvasDocuments.SaveLegacyCanvasDocument(userID, id, before, after)
		},
	})
	if err != nil {
		return nil, err
	}
	return assets.NewLegacyStorageMigrator(storagestore.New(repo), media, dataDir)
}
