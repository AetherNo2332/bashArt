package storage

import (
	"errors"
	"reflect"
	"sync"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var (
	ErrUnavailable              = kernel.NewAppError(503, "存储服务未配置")
	ErrNotFound                 = errors.New("storage record not found")
	ErrStorageGrantNotFound     = errors.New("storage grant not found")
	ErrUploadSessionLimit       = errors.New("upload session limit")
	ErrUploadStorageLimit       = errors.New("upload storage limit")
	ErrDailyUploadLimitExceeded = errors.New("daily upload limit exceeded")
	ErrUploadReservationExpired = errors.New("upload reservation expired")
)

// Policy contains only limits consumed by storage; runtime policy ownership remains in the host.
type Policy struct {
	ResourceUploadMB int64
	GeneratedFileMB  int64
	DailyUploadMB    int64
	StoredFileGB     int64
	Runtime          RuntimePolicy
}

type PolicyPort interface{ StoragePolicy() (Policy, error) }
type SharedQuotaState interface {
	Lock()
	Unlock()
	PendingStorageBytes(string) int64
	AddPendingStorageBytes(string, int64)
	DecreasePendingStorageBytes(string, int64)
}
type GrantStore interface {
	User(string) (*model.User, error)
	UserStorageGrants(string, int) ([]model.UserStorageGrant, error)
	CreateUserStorageGrant(*model.UserStorageGrant) error
	RevokeUserStorageGrant(string, string, string, time.Time) (*model.UserStorageGrant, error)
}
type UploadStore interface {
	UserStoredFileBytes(string) (int64, error)
	ReserveDailyUpload(string, string, int64, int64) error
	ReleaseDailyUpload(string, string, int64) error
	ReserveUploadSession(*model.UploadReservation, int64, int64, int) error
	ReleaseUploadSession(string, string) error
	SaveResourceWithinStorageLimit(*model.Resource, int64, int64, string) error
}
type LocationStore interface {
	StorageLocation(string) (*model.StorageLocation, error)
	StorageLocationByDigest(string, string, string, string) (*model.StorageLocation, error)
	StorageLocationHistoryCount(string, string) (int64, error)
	StorageLocationResourceCount(string) (int64, error)
	CreateStorageLocation(*model.StorageLocation) error
	SaveStorageLocation(*model.StorageLocation) error
}
type SettingsPort interface {
	ReadPlatformStorageSetting() (Settings, error)
	ReadUserStorageSetting(string) (Settings, error)
	StorageSettingFromRequest(SettingsRequest, Settings) (Settings, error)
	EncryptStorageSetting(Settings) (Settings, error)
	DecryptStorageSetting(*Settings) (bool, error)
}
type AuditPort interface {
	AppendAdminAudit(*model.User, string, string, string, string, any) error
}
type AdminPort interface{ RequireAdmin(*model.User) error }
type ApplicationDeps struct {
	Quota     QuotaStore
	Grants    GrantStore
	Uploads   UploadStore
	Locations LocationStore
	Policy    PolicyPort
	Shared    SharedQuotaState
	Settings  SettingsPort
	Audit     AuditPort
	Admin     AdminPort
}
type Application struct {
	deps        ApplicationDeps
	capacity    capacityState
	connections connectionState
}
type capacityState struct {
	mu    sync.Mutex
	cache map[string]storageStatusEntry
}
type connectionState struct {
	mu     sync.Mutex
	active map[string]bool
}

func NilPort(value any) bool {
	if value == nil {
		return true
	}
	switch reflect.ValueOf(value).Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflect.ValueOf(value).IsNil()
	}
	return false
}
func NewApplication(deps ApplicationDeps) (*Application, error) {
	s := &Application{deps: deps}
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s, nil
}
func (s *Application) ready() error {
	if s == nil {
		return ErrUnavailable
	}
	for _, value := range []any{s.deps.Quota, s.deps.Grants, s.deps.Uploads, s.deps.Locations, s.deps.Policy, s.deps.Shared, s.deps.Settings, s.deps.Audit, s.deps.Admin} {
		if NilPort(value) {
			return ErrUnavailable
		}
	}
	return nil
}

type SettingsRequest struct {
	Enabled           bool   `json:"enabled"`
	Provider          string `json:"provider"`
	Region            string `json:"region"`
	Endpoint          string `json:"endpoint"`
	CDNBaseURL        string `json:"cdnBaseUrl"`
	Bucket            string `json:"bucket"`
	AccessKeyID       string `json:"accessKeyId"`
	AccessKeySecret   string `json:"accessKeySecret"`
	PublicBaseURL     string `json:"publicBaseUrl"`
	PathPrefix        string `json:"pathPrefix"`
	S3Preset          string `json:"s3Preset"`
	PathStyle         bool   `json:"pathStyle"`
	SessionToken      string `json:"sessionToken"`
	AllowUserS3       bool   `json:"allowUserS3"`
	CDNAuthMode       string `json:"cdnAuthMode"`
	RequireCDN        bool   `json:"requireCDN"`
	AllowPrivateProxy bool   `json:"allowPrivateProxy"`
}
