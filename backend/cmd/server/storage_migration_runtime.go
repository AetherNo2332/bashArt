package main

import (
	"encoding/json"
	"yingce/backend/internal/assets"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/storage"
	taskmod "yingce/backend/internal/task"
)

type legacyMigrationStore struct{ *repository.Repository }

var _ assets.LegacyMigrationStore = (*legacyMigrationStore)(nil)

func (s *legacyMigrationStore) SaveLegacyTask(v *model.Task) error   { return s.Repository.Save(v) }
func (s *legacyMigrationStore) SaveLegacyAsset(v *model.Asset) error { return s.Repository.Save(v) }
func (s *legacyMigrationStore) LegacyCanvases() ([]assets.LegacyCanvas, error) {
	rows, err := s.Repository.AllCanvasProjects()
	if err != nil {
		return nil, err
	}
	out := make([]assets.LegacyCanvas, len(rows))
	for i, row := range rows {
		out[i] = assets.LegacyCanvas{ID: row.ID, UserID: row.UserID}
	}
	return out, nil
}
func (s *legacyMigrationStore) LegacyCanvasDocument(v assets.LegacyCanvas) (json.RawMessage, error) {
	row, err := s.Repository.CanvasProjectForUser(v.UserID, v.ID)
	if err != nil {
		return nil, err
	}
	return s.Repository.CanvasDocumentJSON(row)
}

type legacyMigrationHost struct{ svc *service.Service }

func (h legacyMigrationHost) PersistLegacyGeneratedMediaRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	return h.svc.ResourceService.PersistGeneratedMediaResultRaw(userID, raw, true)
}
func (h legacyMigrationHost) ProtectTaskSecretsRaw(raw json.RawMessage) (json.RawMessage, error) {
	return h.svc.ProtectTaskSecretsRaw(raw)
}
func (h legacyMigrationHost) PublicTaskInputJSON(raw string) string {
	return taskmod.PublicTaskInputJSON(raw)
}
func (h legacyMigrationHost) SaveLegacyCanvasDocument(userID, id string, before, after json.RawMessage) error {
	if h.svc == nil || h.svc.AgentCanvasDocuments == nil {
		return canvasapp.ErrUnavailable
	}
	return h.svc.AgentCanvasDocuments.SaveLegacyCanvasDocument(userID, id, before, after)
}
func newLegacyStorageMigrator(repo *repository.Repository, svc *service.Service, dataDir string) (*assets.LegacyStorageMigrator, error) {
	if repo == nil || svc == nil || svc.ResourceService == nil {
		return nil, storage.ErrUnavailable
	}
	return assets.NewLegacyStorageMigrator(&legacyMigrationStore{Repository: repo}, legacyMigrationHost{svc: svc}, dataDir)
}
