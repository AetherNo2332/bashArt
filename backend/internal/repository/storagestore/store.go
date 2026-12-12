// Package storagestore adapts repository persistence to the legacy storage
// migration store port. It owns the canvas identity projection so the assets
// capability never imports repository.
package storagestore

import (
	"encoding/json"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Store implements assets.LegacyMigrationStore on top of one repository handle.
// The handle may be root or transaction scoped; callers own that choice.
type Store struct{ *repository.Repository }

var _ assets.LegacyMigrationStore = (*Store)(nil)

// New returns a store over repo, which must be non-nil.
func New(repo *repository.Repository) *Store { return &Store{Repository: repo} }

func (s *Store) SaveLegacyTask(v *model.Task) error   { return s.Repository.Save(v) }
func (s *Store) SaveLegacyAsset(v *model.Asset) error { return s.Repository.Save(v) }

// LegacyCanvases exposes only the owner identity the migration needs; no canvas
// document crosses the port.
func (s *Store) LegacyCanvases() ([]assets.LegacyCanvas, error) {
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

func (s *Store) LegacyCanvasDocument(v assets.LegacyCanvas) (json.RawMessage, error) {
	row, err := s.Repository.CanvasProjectForUser(v.UserID, v.ID)
	if err != nil {
		return nil, err
	}
	return s.Repository.CanvasDocumentJSON(row)
}
