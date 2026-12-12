// Package accessstore adapts repository user-group persistence to the
// modelaccess group store port. It owns the persistence error mapping so the
// capability package never imports repository or gorm.
package accessstore

import (
	"errors"

	"gorm.io/gorm"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Store implements modelaccess.GroupStore on top of one repository handle.
// The handle may be root or transaction scoped; callers own that choice.
type Store struct{ *repository.Repository }

var _ modelaccess.GroupStore = Store{}

// New returns a store over repo, which must be non-nil and may be root or
// transaction scoped.
func New(repo *repository.Repository) Store {
	return Store{Repository: repo}
}

type groupStoreError struct{ cause, kind error }

func (e groupStoreError) Error() string { return e.cause.Error() }
func (e groupStoreError) Unwrap() error { return e.cause }
func (e groupStoreError) Is(target error) bool {
	return target == e.kind || errors.Is(e.cause, target)
}

func groupError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return groupStoreError{err, modelaccess.ErrGroupNotFound}
	}
	if errors.Is(err, repository.ErrUserGroupInUse) {
		return groupStoreError{err, modelaccess.ErrGroupInUse}
	}
	return err
}

func (s Store) User(id string) (*model.User, error) {
	v, e := s.Repository.User(id)
	return v, groupError(e)
}

func (s Store) UserGroup(id string) (*model.UserGroup, error) {
	v, e := s.Repository.UserGroup(id)
	return v, groupError(e)
}

func (s Store) UserGroupByCode(code string) (*model.UserGroup, error) {
	v, e := s.Repository.UserGroupByCode(code)
	return v, groupError(e)
}

func (s Store) DeleteUserGroup(id, code string) error {
	return groupError(s.Repository.DeleteUserGroup(id, code))
}

func (s Store) UserGroupCounts() ([]modelaccess.GroupCount, error) {
	counts, err := s.Repository.UserGroupUserCounts()
	if err != nil {
		return nil, err
	}
	rows := make([]modelaccess.GroupCount, 0, len(counts))
	for code, count := range counts {
		rows = append(rows, modelaccess.GroupCount{Code: code, Count: count})
	}
	return rows, nil
}
