package bootstrap

import (
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type groupStore struct{ *repository.Repository }

var _ modelaccess.GroupStore = groupStore{}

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
func (s groupStore) User(id string) (*model.User, error) {
	v, e := s.Repository.User(id)
	return v, groupError(e)
}
func (s groupStore) UserGroup(id string) (*model.UserGroup, error) {
	v, e := s.Repository.UserGroup(id)
	return v, groupError(e)
}
func (s groupStore) UserGroupByCode(code string) (*model.UserGroup, error) {
	v, e := s.Repository.UserGroupByCode(code)
	return v, groupError(e)
}
func (s groupStore) DeleteUserGroup(id, code string) error {
	return groupError(s.Repository.DeleteUserGroup(id, code))
}
func (s groupStore) UserGroupCounts() ([]modelaccess.GroupCount, error) {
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
func newGroupRuntime(repo *repository.Repository, svc *Host) (*modelaccess.GroupService, error) {
	if repo == nil || svc == nil {
		return nil, modelaccess.ErrGroupsUnavailable
	}
	return modelaccess.NewGroupService(groupStore{repo}, svc)
}
