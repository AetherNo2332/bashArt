package settingsapp

import (
	"errors"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

var ErrNotFound = errors.New("storage setting not found")
var ErrUnavailable = kernel.NewAppError(503, "存储配置服务未配置")

type Store interface {
	SystemSetting(string) (*model.SystemSetting, error)
	SaveSystemSetting(*model.SystemSetting) error
	LatestUserOSSSetting(string) (*model.UserOSSSetting, error)
	UserOSSSettingForUser(string, string) (*model.UserOSSSetting, error)
	CreateUserOSSSetting(*model.UserOSSSetting) error
	ActivateStorageLocation(string, string, string, bool) error
}
type SecretPort interface {
	EncryptSettingSecret(string) (string, error)
	DecryptSettingSecret(string) (string, error)
}
type LocationPort interface {
	RequireTestedS3Location(string, string, storage.Settings) (*model.StorageLocation, error)
	LocationPublicInfo(string, string, string) (storage.LocationPublicInfo, error)
}
type Deps struct {
	Secrets      SecretPort
	Locations    LocationPort
	RequireAdmin func(*model.User) error
	NewID        func() string
}
type Service struct {
	store Store
	deps  Deps
}

func New(store Store, deps Deps) (*Service, error) {
	s := &Service{store: store, deps: deps}
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s, nil
}
func (s *Service) ready() error {
	if s == nil {
		return ErrUnavailable
	}
	for _, value := range []any{s.store, s.deps.Secrets, s.deps.Locations, s.deps.RequireAdmin, s.deps.NewID} {
		if storage.NilPort(value) {
			return ErrUnavailable
		}
	}
	return nil
}

const ossSettingKey = "oss"
const defaultOSSPathPrefix = "open-ai-canvas"

const (
	aliyunOSSProvider     = "aliyun"
	tencentCOSProvider    = "tencent"
	qiniuKodoProvider     = "qiniu"
	volcengineTOSProvider = "volcengine"
	s3Provider            = "s3"
)

const unsupportedOSSProviderMessage = "仅支持阿里云 OSS、腾讯云 COS、七牛云 Kodo、火山引擎 TOS 和通用 S3"

type OSSSettingRequest = storage.SettingsRequest

type PublicOSSSetting struct {
	Enabled                 bool       `json:"enabled"`
	Provider                string     `json:"provider"`
	Region                  string     `json:"region"`
	Endpoint                string     `json:"endpoint"`
	CDNBaseURL              string     `json:"cdnBaseUrl"`
	Bucket                  string     `json:"bucket"`
	AccessKeyID             string     `json:"accessKeyId"`
	HasAccessKeySecret      bool       `json:"hasAccessKeySecret"`
	PublicBaseURL           string     `json:"publicBaseUrl"`
	PathPrefix              string     `json:"pathPrefix"`
	S3Preset                string     `json:"s3Preset"`
	PathStyle               bool       `json:"pathStyle"`
	HasSessionToken         bool       `json:"hasSessionToken"`
	StorageLocationID       string     `json:"storageLocationId"`
	TestedAt                *time.Time `json:"testedAt,omitempty"`
	TestedDigest            string     `json:"testedDigest,omitempty"`
	HistoryCount            int64      `json:"historyCount"`
	ReferencedResourceCount int64      `json:"referencedResourceCount"`
	AllowUserS3             bool       `json:"allowUserS3"`
	CDNAuthMode             string     `json:"cdnAuthMode"`
	RequireCDN              bool       `json:"requireCDN"`
	AllowPrivateProxy       bool       `json:"allowPrivateProxy"`
	UpdatedBy               string     `json:"updatedBy"`
	CreatedAt               time.Time  `json:"createdAt"`
	UpdatedAt               time.Time  `json:"updatedAt"`
}
