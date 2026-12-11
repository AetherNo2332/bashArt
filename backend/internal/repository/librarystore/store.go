// Package librarystore adapts repository asset library persistence to the
// asset library store port. It owns the page filter conversion and the
// record-not-found mapping so the capability package never imports repository
// or gorm.
package librarystore

import (
	"errors"

	"gorm.io/gorm"

	"yingce/backend/internal/assets"
	libraryapp "yingce/backend/internal/assets/library/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Store implements libraryapp.Store on top of one repository handle. The
// handle may be root or transaction scoped; callers own that choice.
type Store struct{ *repository.Repository }

var _ libraryapp.Store = Store{}

// New returns a store over repo, which must be non-nil.
func New(repo *repository.Repository) Store { return Store{Repository: repo} }

type mappedError struct{ cause error }

func (e mappedError) Error() string        { return e.cause.Error() }
func (e mappedError) Unwrap() error        { return e.cause }
func (e mappedError) Is(target error) bool { return target == libraryapp.ErrNotFound }

func libraryError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return mappedError{cause: err}
	}
	return err
}

func (s Store) UserAssetsPage(user string, page, size int, f assets.UserAssetPageFilter) ([]model.Asset, int64, error) {
	return s.Repository.UserAssetsPage(user, page, size, repository.UserAssetPageFilter{Kind: f.Kind, Category: f.Category, FolderID: f.FolderID, Uncategorized: f.Uncategorized, Status: f.Status, Query: f.Query})
}

func (s Store) UserAssetFacets(user, status string) ([]libraryapp.Facet, []libraryapp.Facet, []libraryapp.Facet, error) {
	a, b, c, e := s.Repository.UserAssetFacets(user, status)
	return facets(a), facets(b), facets(c), e
}

func facets(rows []repository.UserAssetFacetRow) []libraryapp.Facet {
	out := make([]libraryapp.Facet, 0, len(rows))
	for _, r := range rows {
		out = append(out, libraryapp.Facet{Key: r.Key, Count: r.Count})
	}
	return out
}

func (s Store) AssetFolders(user string) ([]model.AssetFolder, error) {
	return s.Repository.AssetFolders(user)
}

func (s Store) AssetFolderForUser(user, id string) (*model.AssetFolder, error) {
	v, e := s.Repository.AssetFolderForUser(user, id)
	return v, libraryError(e)
}

func (s Store) AssetFolderNameExists(user, key, exclude string) (bool, error) {
	return s.Repository.AssetFolderNameExists(user, key, exclude)
}

func (s Store) NextAssetFolderPosition(user string) (int, error) {
	return s.Repository.NextAssetFolderPosition(user)
}

func (s Store) CreateAssetFolder(v *model.AssetFolder) error {
	return s.Repository.CreateAssetFolder(v)
}

func (s Store) UpdateAssetFolder(v *model.AssetFolder) error {
	return s.Repository.UpdateAssetFolder(v)
}

func (s Store) DeleteAssetFolder(user, id string) error {
	return libraryError(s.Repository.DeleteAssetFolder(user, id))
}

func (s Store) MoveUserAssetsToFolder(user string, ids []string, folder string) error {
	return libraryError(s.Repository.MoveUserAssetsToFolder(user, ids, folder))
}
