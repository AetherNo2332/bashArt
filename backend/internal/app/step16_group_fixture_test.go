package app

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"testing"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

type UserGroupRequest = modelaccess.UserGroupRequest
type UserGroupView = modelaccess.UserGroupView
type PublicUserGroup = modelaccess.PublicUserGroup

const defaultPointsPerUSDSeed = modelaccess.DefaultPointsPerUSDSeed
const defaultPointsPerCNYSeed = modelaccess.DefaultPointsPerCNYSeed

type groupPricing = billing.Pricing

var combineMultiplierBPS = billing.CombineMultiplierBPS
var normalizeUserGroupCode = modelaccess.NormalizeUserGroupCode

type groupFixtureStore struct{ *repository.Repository }
type groupFixtureError struct{ cause, kind error }

func (e groupFixtureError) Error() string        { return e.cause.Error() }
func (e groupFixtureError) Unwrap() error        { return e.cause }
func (e groupFixtureError) Is(target error) bool { return target == e.kind }
func groupFixtureMapError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return groupFixtureError{err, modelaccess.ErrGroupNotFound}
	}
	if errors.Is(err, repository.ErrUserGroupInUse) {
		return groupFixtureError{err, modelaccess.ErrGroupInUse}
	}
	return err
}
func (s groupFixtureStore) User(id string) (*model.User, error) {
	v, e := s.Repository.User(id)
	return v, groupFixtureMapError(e)
}
func (s groupFixtureStore) UserGroup(id string) (*model.UserGroup, error) {
	v, e := s.Repository.UserGroup(id)
	return v, groupFixtureMapError(e)
}
func (s groupFixtureStore) UserGroupByCode(code string) (*model.UserGroup, error) {
	v, e := s.Repository.UserGroupByCode(code)
	return v, groupFixtureMapError(e)
}
func (s groupFixtureStore) DeleteUserGroup(id, code string) error {
	return groupFixtureMapError(s.Repository.DeleteUserGroup(id, code))
}
func (s groupFixtureStore) UserGroupCounts() ([]modelaccess.GroupCount, error) {
	values, err := s.Repository.UserGroupUserCounts()
	if err != nil {
		return nil, err
	}
	rows := make([]modelaccess.GroupCount, 0, len(values))
	for code, n := range values {
		rows = append(rows, modelaccess.GroupCount{Code: code, Count: n})
	}
	return rows, nil
}

var _ modelaccess.GroupStore = groupFixtureStore{}

type groupFixtureAccess struct {
	svc    *Service
	groups *modelaccess.GroupService
}

func (p groupFixtureAccess) access(snapshot *modelaccess.GroupAccess) *logicalmodel.Access {
	access := &logicalmodel.Access{UserID: snapshot.UserID(), AllowsChannel: snapshot.AllowsChannel, Pricing: snapshot.Pricing}
	access.ResolveSelection = func(raw json.RawMessage, kind, op string) (json.RawMessage, error) {
		if p.svc.TaskApplication == nil {
			return nil, taskapp.ErrUnavailable
		}
		return p.svc.TaskApplication.SystemChannelSelectionRaw(access, raw, kind, op)
	}
	return access
}
func (p groupFixtureAccess) ModelUserAccess(user string) (*logicalmodel.Access, error) {
	v, e := p.groups.UserAccess(user)
	if e != nil {
		return nil, e
	}
	return p.access(v), nil
}
func (p groupFixtureAccess) ModelSystemAccess() (*logicalmodel.Access, error) {
	v, e := p.groups.SystemAccess()
	if e != nil {
		return nil, e
	}
	return p.access(v), nil
}

func injectGroupTestRuntime(t *testing.T, s *Service) {
	t.Helper()
	if s == nil || s.repo == nil {
		t.Fatal("group fixture requires repository")
	}
	if s.GroupService == nil {
		v, e := modelaccess.NewGroupService(groupFixtureStore{s.repo}, s)
		if e != nil {
			t.Fatal(e)
		}
		s.GroupService = v
	}
	if s.ModelAccessPort == nil {
		s.ModelAccessPort = groupFixtureAccess{s, s.GroupService}
	}
}

// Old fixture names delegate to the real owner and share its single cache.
func (s *Service) invalidateUserGroups() { s.GroupService.Invalidate() }
func (s *Service) requireExistingUserGroup(code string) (string, error) {
	return s.GroupService.RequireExistingUserGroup(code)
}
