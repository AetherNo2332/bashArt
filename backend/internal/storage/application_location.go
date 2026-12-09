package storage

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Application) TestAdminOSSSetting(actor *model.User, req SettingsRequest) (*OSSConnectionTestResult, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.Admin.RequireAdmin(actor); err != nil {
		return nil, err
	}
	current, err := s.deps.Settings.ReadPlatformStorageSetting()
	if err != nil {
		return nil, err
	}
	return s.testOSSSetting("platform", "", actor.ID, req, current)
}

func (s *Application) TestUserOSSSetting(actor *model.User, req SettingsRequest) (*OSSConnectionTestResult, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	platform, err := s.deps.Settings.ReadPlatformStorageSetting()
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(strings.TrimSpace(req.Provider), s3Provider) && !platform.AllowUserS3 {
		return nil, kernel.Forbidden("平台管理员尚未允许个人 S3 兼容存储")
	}
	current, err := s.deps.Settings.ReadUserStorageSetting(actor.ID)
	if err != nil {
		return nil, err
	}
	return s.testOSSSetting("user", actor.ID, actor.ID, req, current)
}

func (s *Application) testOSSSetting(scope string, ownerID string, actorID string, req SettingsRequest, current Settings) (*OSSConnectionTestResult, error) {
	req.Enabled = true
	value, err := s.deps.Settings.StorageSettingFromRequest(req, current)
	if err != nil {
		return nil, err
	}
	key := scope + ":" + actorID
	s.connections.mu.Lock()
	if s.connections.active == nil {
		s.connections.active = make(map[string]bool)
	}
	if s.connections.active[key] {
		s.connections.mu.Unlock()
		return nil, kernel.NewAppError(http.StatusConflict, "对象存储连接测试正在进行")
	}
	s.connections.active[key] = true
	s.connections.mu.Unlock()
	defer func() {
		s.connections.mu.Lock()
		delete(s.connections.active, key)
		s.connections.mu.Unlock()
	}()

	testKey := TestObjectKey(value.PathPrefix, scope, kernel.NewID())
	if err := VerifyOSSConnection(s.StorageSettingWithRuntimePolicy(value), testKey); err != nil {
		return nil, err
	}

	location, err := s.UpsertStorageLocation(scope, ownerID, value)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	location.TestedDigest = TestDigest(value)
	location.TestedAt = &now
	if err := s.deps.Locations.SaveStorageLocation(location); err != nil {
		return nil, err
	}
	return &OSSConnectionTestResult{OK: true, Message: "连接测试通过", TestedAt: now, TestedDigest: location.TestedDigest}, nil
}

func (s *Application) UpsertStorageLocation(scope string, ownerID string, value Settings) (*model.StorageLocation, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	digest := LocationDigest(value)
	location, err := s.deps.Locations.StorageLocationByDigest(scope, ownerID, value.Provider, digest)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	stored, err := s.deps.Settings.EncryptStorageSetting(value)
	if err != nil {
		return nil, err
	}
	stored.Enabled = true
	stored.StorageLocationID = ""
	encoded, err := json.Marshal(stored)
	if err != nil {
		return nil, err
	}
	if location == nil {
		location = &model.StorageLocation{ID: kernel.NewID(), Scope: scope, OwnerID: ownerID, Provider: value.Provider, LocationDigest: digest, ValueJSON: string(encoded)}
		if err := s.deps.Locations.CreateStorageLocation(location); err != nil {
			return nil, err
		}
		return location, nil
	}
	location.ValueJSON = string(encoded)
	return location, nil
}

func (s *Application) StorageLocationValue(id string) (*model.StorageLocation, Settings, error) {
	if err := s.ready(); err != nil {
		return nil, Settings{}, err
	}
	location, err := s.deps.Locations.StorageLocation(id)
	if err != nil {
		return nil, Settings{}, err
	}
	var value Settings
	if err := json.Unmarshal([]byte(location.ValueJSON), &value); err != nil {
		return nil, Settings{}, errors.New("对象存储位置配置格式无效")
	}
	if _, err := s.deps.Settings.DecryptStorageSetting(&value); err != nil {
		return nil, Settings{}, err
	}
	value.StorageLocationID = location.ID
	return location, NormalizeSettings(value), nil
}

func (s *Application) RequireTestedS3Location(scope string, ownerID string, value Settings) (*model.StorageLocation, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	location, err := s.deps.Locations.StorageLocationByDigest(scope, ownerID, s3Provider, LocationDigest(value))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, kernel.BadAuthRequest("S3 关键配置尚未通过连接测试")
		}
		return nil, err
	}
	if location.TestedAt == nil || location.TestedDigest != TestDigest(value) {
		return nil, kernel.BadAuthRequest("S3 关键配置或凭据已变化，请重新连接测试")
	}
	return location, nil
}

type LocationPublicInfo struct {
	HistoryCount            int64
	TestedAt                *time.Time
	TestedDigest            string
	ReferencedResourceCount int64
}

func (s *Application) LocationPublicInfo(scope, ownerID, id string) (LocationPublicInfo, error) {
	if err := s.ready(); err != nil {
		return LocationPublicInfo{}, err
	}
	var result LocationPublicInfo
	count, err := s.deps.Locations.StorageLocationHistoryCount(scope, ownerID)
	if err != nil {
		return result, err
	}
	result.HistoryCount = count
	if id == "" {
		return result, nil
	}
	location, err := s.deps.Locations.StorageLocation(id)
	if err != nil {
		return result, err
	}
	result.TestedAt, result.TestedDigest = location.TestedAt, location.TestedDigest
	result.ReferencedResourceCount, err = s.deps.Locations.StorageLocationResourceCount(id)
	return result, err
}
