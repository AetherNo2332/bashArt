// Package ark 承载方舟素材库（真人 / 虚拟 / 版权 IP 素材组）的业务编排。
// 持久化通过本包的 Store 端口访问，进程级能力（设置读取、凭据加解密、资源访问、
// 审计与计费结算）通过 Host 端口注入，避免回环到 internal/app 或 internal/service。
package ark

import (
	"io"
	"strings"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

const (
	// PrivateAssetGroupType 是方舟 AIGC 素材组的 GroupType。
	PrivateAssetGroupType = "AIGC"
	// featureCredits 是积分功能开关的键；值由平台能力统一维护。
	featureCredits = platform.FeatureCredits
)

// Store 是方舟素材库编排依赖的持久化端口：只声明本域实际使用的读写，
// Service 不再持有 *repository.Repository。组合根注入满足该接口的实现；
// 接口签名使用仓库既有 DTO 的别名，保持 wire 形状不变。
type Store interface {
	// 系统设置。
	SystemSetting(key string) (*model.SystemSetting, error)
	SaveSystemSetting(setting *model.SystemSetting) error

	// 素材组。
	ArkPortraitUserGroups(userID string) ([]model.ArkPortraitGroup, error)
	ArkPortraitGrantedGroups(userID string) ([]model.ArkPortraitGroup, error)
	CountArkPortraitUserGroups(userID string, kind string) (int64, error)
	ArkPortraitGroup(id string) (*model.ArkPortraitGroup, error)
	ArkPortraitGroupsByIDs(ids []string) (map[string]model.ArkPortraitGroup, error)
	ArkPortraitUserGroupForUser(userID, id string) (*model.ArkPortraitGroup, error)
	SaveArkPortraitGroup(group *model.ArkPortraitGroup) error
	DeleteArkPortraitGroupCascade(id string) error
	ArkPortraitGroupGranted(groupID string, userID string) (bool, error)
	ArkPortraitGrantedGroupIDs(userID string, groupIDs []string) (map[string]bool, error)
	ArkPortraitGroupGrantUsers(groupIDs []string) (map[string][]string, error)
	ReplaceArkPortraitGroupGrants(groupID string, grantAll bool, userIDs []string, actorID string) error
	AdminArkPortraitGroups(filter AdminArkPortraitGroupFilter) ([]model.ArkPortraitGroup, int64, error)
	ArkPortraitGroupStats(now time.Time) (ArkPortraitGroupStats, error)
	CreateArkPortraitGroupWithCharge(group *model.ArkPortraitGroup, settleNote string) (*model.ArkPortraitGroup, error)

	// 素材。
	ArkPortraitAssetStatusCounts(groupIDs []string) (map[string]map[string]int64, error)
	CreateArkPortraitAsset(asset *model.ArkPortraitAsset) error
	SaveArkPortraitAsset(asset *model.ArkPortraitAsset) error
	ArkPortraitAsset(id string) (*model.ArkPortraitAsset, error)
	ArkPortraitAssetsForGroups(groupIDs []string, statuses []string) ([]model.ArkPortraitAsset, error)
	CountArkPortraitGroupAssets(groupID string) (int64, error)
	DeleteArkPortraitAsset(id string) error
	ArkPortraitSubmissionForLibraryAsset(userID string, libraryAssetID string) (*model.ArkPortraitAsset, error)
	SetArkPortraitAssetLibraryAsset(id string, libraryAssetID string) error
	ProcessingArkPortraitAssets(limit int) ([]model.ArkPortraitAsset, error)
	TouchArkPortraitAsset(id string) error
	ArkPortraitReviewQueue(status string, limit int, offset int) ([]model.ArkPortraitAsset, int64, error)
	CountArkPortraitAssetsByStatus(status string) (int64, error)
	ArkPortraitAssetsByIDs(ids []string) ([]model.ArkPortraitAsset, error)
	ArkPortraitAssetAccessRows(arkAssetIDs []string) ([]ArkPortraitAssetAccess, error)

	// 认证会话。
	ArkPortraitSessionByState(state string) (*model.ArkPortraitSession, error)
	ArkPortraitSessionForUser(userID, id string) (*model.ArkPortraitSession, error)
	CountRecentArkPortraitSessions(userID string, since time.Time) (int64, error)
	CreateArkPortraitSessionWithReservation(session *model.ArkPortraitSession, order *model.BillingOrder) error
	CountActiveArkPortraitUserSessions(userID string, now time.Time) (int64, error)
	ExpiredPendingArkPortraitSessions(now time.Time, limit int) ([]model.ArkPortraitSession, error)
	FinishArkPortraitSession(id, status, resultCode, message, refundNote string) (bool, error)
	PendingArkPortraitSessions(userID string, scope string, now time.Time, limit int) ([]model.ArkPortraitSession, error)
	CompleteArkPortraitSession(sessionID string, group *model.ArkPortraitGroup, settleNote string) (*model.ArkPortraitGroup, error)
	SetArkPortraitSessionToken(id string, cipher string) error

	// 计费。
	ReserveBillingOrder(order *model.BillingOrder) error
	RefundArkGroupBillingOrder(orderID string, note string) error
	StaleArkGroupBillingOrders(before time.Time, limit int) ([]model.BillingOrder, error)
	BillingOrdersByIDs(ids []string) (map[string]model.BillingOrder, error)

	// 素材库与资源。
	AssetForUser(userID string, id string) (*model.Asset, error)
	AssetsForUserIDs(userID string, ids []string) ([]model.Asset, error)
	AssetRefsByIDPrefix(prefix string) ([]model.Asset, error)
	UpsertAsset(asset *model.Asset) error
	UpdateUserAssetPayload(userID string, assetID string, mutate func(asset *model.Asset, payload map[string]any) (bool, error)) (bool, error)
	ResourceForUser(userID string, id string) (*model.Resource, error)
	ResourcesByIDs(resourceIDs []string) ([]model.Resource, error)
	UserStorageUsage(userID string) (UserStorageUsage, error)

	// 方舟私有资产绑定。
	ArkPrivateAssetBinding(resourceID string, projectName string) (*model.ArkPrivateAssetBinding, error)
	CreateArkPrivateAssetBinding(binding *model.ArkPrivateAssetBinding) (bool, error)
	SaveArkPrivateAssetBinding(binding *model.ArkPrivateAssetBinding) error

	// 用户。
	UsersByIDs(ids []string) (map[string]model.User, error)
}

// 仓库 DTO 与错误哨兵的域内别名：其余 ark 文件只引用这些名字，
// 由本文件集中承担与 internal/repository 的兼容映射。
type (
	AdminArkPortraitGroupFilter = repository.AdminArkPortraitGroupFilter
	ArkPortraitGroupStats       = repository.ArkPortraitGroupStats
	ArkPortraitAssetAccess      = repository.ArkPortraitAssetAccess
	UserStorageUsage            = repository.UserStorageUsage
)

var (
	ErrInsufficientCredits      = repository.ErrInsufficientCredits
	ErrArkPortraitGroupTaken    = repository.ErrArkPortraitGroupTaken
	ErrArkPortraitSessionClosed = repository.ErrArkPortraitSessionClosed
)

// Setting 是方舟素材库的管理端配置快照。
type Setting struct {
	Enabled                       bool   `json:"enabled"`
	RealEnabled                   bool   `json:"realEnabled"`
	VirtualEnabled                bool   `json:"virtualEnabled"`
	RealGroupLimit                int    `json:"realGroupLimit"`
	VirtualGroupLimit             int    `json:"virtualGroupLimit"`
	BillingEnabled                bool   `json:"billingEnabled"`
	RealGroupPriceMicrocredits    int64  `json:"realGroupPriceMicrocredits"`
	VirtualGroupPriceMicrocredits int64  `json:"virtualGroupPriceMicrocredits"`
	RealReviewRequired            bool   `json:"realReviewRequired"`
	VirtualReviewRequired         bool   `json:"virtualReviewRequired"`
	RealAuthorizationDays         int    `json:"realAuthorizationDays"`
	Site                          string `json:"site"`
	CallbackBaseURL               string `json:"callbackBaseUrl"`
	Region                        string `json:"region"`
	ProjectName                   string `json:"projectName"`
	AccessKeyID                   string `json:"accessKeyId"`
	AccessKeySecret               string `json:"accessKeySecret"`
	DefaultGroupID                string `json:"defaultGroupId"`
}

// CredentialsReady 表示站点、项目与 IAM 凭据完整，可以调用方舟控制面。
func (value Setting) CredentialsReady() bool {
	return value.Region != "" && value.ProjectName != "" && value.AccessKeyID != "" && value.AccessKeySecret != ""
}

// GroupLimit 返回对应类型的素材组数量上限。
func (value Setting) GroupLimit(kind string) int {
	if kind == GroupKindVirtual {
		return value.VirtualGroupLimit
	}
	return value.RealGroupLimit
}

// GroupPrice 返回对应类型的素材组费用；未开启计费时为 0。
func (value Setting) GroupPrice(kind string) int64 {
	if !value.BillingEnabled {
		return 0
	}
	if kind == GroupKindVirtual {
		return value.VirtualGroupPriceMicrocredits
	}
	if kind == GroupKindReal {
		return value.RealGroupPriceMicrocredits
	}
	return 0
}

// ReviewRequired 表示该类型素材组的上传是否需要平台审核。
func (value Setting) ReviewRequired(kind string) bool {
	if kind == GroupKindVirtual {
		return value.VirtualReviewRequired
	}
	return value.RealReviewRequired
}

// Host 提供方舟编排需要、但不属于本域持久化的进程级能力。用函数字段而不是接口，
// 是为了让组合根注入闭包而不必在 app 里新增一整组导出方法。
type Host struct {
	FeatureEnabled            func(feature string) (bool, error)
	EncryptSecret             func(value string) (string, error)
	DecryptSecret             func(value string) (string, error)
	RequireAdmin              func(user *model.User) error
	AppendAdminAudit          func(actor *model.User, action, targetType, targetID, summary string, metadata any) error
	NormalizePage             func(page, limit int) (int, int)
	NewID                     func() string
	NewRandomToken            func() string
	LockStorage               func()
	UnlockStorage             func()
	Resource                  func(userID, id string) (*model.Resource, error)
	ResourceURL               func(resource *model.Resource, expiresAt time.Time) (string, error)
	OpenResource              func(userID, id string) (*model.Resource, io.ReadCloser, error)
	ImageDimensions           func(data []byte) (int, int)
	ResourceFileURL           func(id string) string
	NormalizeResourceProvider func(provider string) string
	PrepareResourceDelivery   func(userID string, resource *model.Resource, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error)
	ValidateAssetQuota        func(usage UserStorageUsage, deltaBytes int64, policy platform.RuntimeResourcePolicy) error
	StoreFetchedResource      func(userID string, existing *model.Resource, uploadKey *string, fileName string, data []byte, width, height int, durationMs int64) (*model.Resource, error)
	ResourceForUploadKey      func(userID string, uploadKey *string) (*model.Resource, error)
	RuntimePolicy             func() (platform.RuntimePolicySetting, error)
	NormalizeUploadKey        func(values []string) *string
	ValidatePublicBaseURL     func(value string) error
}

// Service 是方舟素材库的业务入口。
type Service struct {
	store Store
	host  *Host
}

// New 构造方舟素材库服务。store 为 nil 时只允许调用不依赖持久化的纯方法；
// 依赖端口的方法会因 nil 接口 panic，组合根必须注入满足 Store 的实现。
func New(store Store, host *Host) *Service {
	return &Service{store: store, host: host}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func defaultString(value string, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

// responseField 从方舟响应里按顺序取第一个非空字段。
func responseField(response map[string]interface{}, keys ...string) string {
	for _, key := range keys {
		if value, ok := response[key]; ok {
			if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	if result, ok := response["Result"].(map[string]interface{}); ok {
		for _, key := range keys {
			if value, ok := result[key]; ok {
				if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}
	return ""
}

func resourceUploadInProgress() *kernel.AppError {
	err := kernel.NewAppError(409, "相同素材正在上传，请稍后重试")
	err.Retryable = true
	return err
}
