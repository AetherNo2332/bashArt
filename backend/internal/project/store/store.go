package store

import (
	"errors"
	"strings"

	"gorm.io/gorm"
	projectmod "yingce/backend/internal/project"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
)

// Store binds the project application ports to the repository. Host-only
// authorities stay in the composition root; this package owns persistence
// mapping and the domain errors it exposes.
type Store struct{ repo *repository.Repository }

var _ projectapp.Store = Store{}

// New binds the project store to the repository it reads and writes through.
func New(repo *repository.Repository) Store { return Store{repo: repo} }

type storeFailure struct{ cause, domain error }

func (e storeFailure) Error() string        { return e.cause.Error() }
func (e storeFailure) Unwrap() error        { return e.cause }
func (e storeFailure) Is(target error) bool { return target == e.domain }

func Error(err error) error {
	var domain error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		domain = projectapp.ErrNotFound
	case errors.Is(err, repository.ErrProjectNameConflict):
		domain = projectapp.ErrProjectNameConflict
	case errors.Is(err, repository.ErrProjectHasActiveTasks):
		domain = projectapp.ErrProjectHasActiveTasks
	case errors.Is(err, repository.ErrProjectAssetVersionChanged):
		domain = projectapp.ErrProjectAssetVersionChanged
	default:
		return err
	}
	return storeFailure{cause: err, domain: domain}
}

func folderError(err error) error {
	if err == nil {
		return nil
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "idx_project_asset_folders_sibling_name") || strings.Contains(message, "unique constraint") || strings.Contains(message, "duplicate key") {
		return storeFailure{err, projectmod.ErrAssetFolderNameConflict}
	}
	return Error(err)
}
