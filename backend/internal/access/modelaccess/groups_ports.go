package modelaccess

import (
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"time"
	"yingce/backend/internal/model"
)

var ErrGroupsUnavailable = errors.New("group access runtime unavailable")
var ErrGroupNotFound = errors.New("group account or record not found")
var ErrGroupInUse = errors.New("user group in use")

type GroupCount struct {
	Code  string
	Count int64
}
type GroupStore interface {
	User(string) (*model.User, error)
	UserGroups() ([]model.UserGroup, error)
	UserGroup(string) (*model.UserGroup, error)
	UserGroupByCode(string) (*model.UserGroup, error)
	UserGroupChannels() ([]model.UserGroupChannel, error)
	UserGroupCounts() ([]GroupCount, error)
	SystemChannelsByIDs([]string, bool) ([]model.ModelChannel, error)
	SaveUserGroupWithChannels(*model.UserGroup, []string, bool) error
	DeleteUserGroup(string, string) error
}
type GroupHost interface {
	RequireAdmin(*model.User) error
	AppendAdminAuditRaw(*model.User, string, string, string, string, json.RawMessage) error
}
type GroupService struct {
	store GroupStore
	host  GroupHost
	state userGroupState
}

func groupMissing(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return v.IsNil()
	}
	return false
}
func NewGroupService(store GroupStore, host GroupHost) (*GroupService, error) {
	if groupMissing(store) || groupMissing(host) {
		return nil, ErrGroupsUnavailable
	}
	return &GroupService{store: store, host: host}, nil
}
func (s *GroupService) ready() error {
	if s == nil || groupMissing(s.store) || groupMissing(s.host) {
		return ErrGroupsUnavailable
	}
	return nil
}
func (s *GroupService) requireAdmin(actor *model.User) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.host.RequireAdmin(actor)
}
func (s *GroupService) appendAudit(actor *model.User, action, kind, id, message string, metadata json.RawMessage) error {
	return s.host.AppendAdminAuditRaw(actor, action, kind, id, message, metadata)
}

type userGroupState struct {
	mu       sync.RWMutex
	snapshot *userGroupSnapshot
	at       time.Time
}
type userGroupSnapshot struct{ byCode map[string]*resolvedUserGroup }
type resolvedUserGroup struct {
	model.UserGroup
	channels  map[string]bool
	overrides map[string]model.UserGroupModelOverride
}
type GroupAccess struct {
	userID           string
	group            *resolvedUserGroup
	bypassVisibility bool
}

// NewGroupAccess projects an already-authorized immutable group snapshot.
// Authentication and group lookup belong to GroupService, not caller input.
func NewGroupAccess(userID string, group model.UserGroup, channels []string, overrides []model.UserGroupModelOverride, bypass bool) *GroupAccess {
	resolved := &resolvedUserGroup{UserGroup: group, channels: map[string]bool{}, overrides: map[string]model.UserGroupModelOverride{}}
	for _, id := range channels {
		resolved.channels[id] = true
	}
	for _, item := range overrides {
		resolved.overrides[item.ModelKey] = item
	}
	return &GroupAccess{userID: userID, group: resolved, bypassVisibility: bypass}
}
func (a *GroupAccess) UserID() string {
	if a == nil {
		return ""
	}
	return a.userID
}

// SelectionSnapshotAccess uses the caller's authorized transaction snapshot.
// Legacy selection admission intentionally has no per-model price overrides.
func SelectionSnapshotAccess(userID string, group model.UserGroup, admin bool, channelIDs []string) *GroupAccess {
	return NewGroupAccess(userID, group, channelIDs, nil, admin)
}
