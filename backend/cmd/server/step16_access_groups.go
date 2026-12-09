package main

import (
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

type step16GroupStore struct{ *repository.Repository }

var _ modelaccess.GroupStore = step16GroupStore{}

type step16GroupStoreError struct{ cause, kind error }

func (e step16GroupStoreError) Error() string { return e.cause.Error() }
func (e step16GroupStoreError) Unwrap() error { return e.cause }
func (e step16GroupStoreError) Is(target error) bool {
	return target == e.kind || errors.Is(e.cause, target)
}
func step16GroupError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return step16GroupStoreError{err, modelaccess.ErrGroupNotFound}
	}
	if errors.Is(err, repository.ErrUserGroupInUse) {
		return step16GroupStoreError{err, modelaccess.ErrGroupInUse}
	}
	return err
}
func (s step16GroupStore) User(id string) (*model.User, error) {
	v, e := s.Repository.User(id)
	return v, step16GroupError(e)
}
func (s step16GroupStore) UserGroup(id string) (*model.UserGroup, error) {
	v, e := s.Repository.UserGroup(id)
	return v, step16GroupError(e)
}
func (s step16GroupStore) UserGroupByCode(code string) (*model.UserGroup, error) {
	v, e := s.Repository.UserGroupByCode(code)
	return v, step16GroupError(e)
}
func (s step16GroupStore) DeleteUserGroup(id, code string) error {
	return step16GroupError(s.Repository.DeleteUserGroup(id, code))
}
func (s step16GroupStore) UserGroupCounts() ([]modelaccess.GroupCount, error) {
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
func newStep16GroupRuntime(repo *repository.Repository, svc *service.Service) (*modelaccess.GroupService, error) {
	if repo == nil || svc == nil {
		return nil, modelaccess.ErrGroupsUnavailable
	}
	return modelaccess.NewGroupService(step16GroupStore{repo}, svc)
}
