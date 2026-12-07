// Package ark 承载方舟素材库（真人 / 虚拟 / 版权 IP 素材组）的业务编排。
// 持久化直接使用 repository，进程级能力（设置读取、凭据加解密、资源访问、
// 审计与计费结算）通过 Host 端口注入，避免回环到 internal/app 或 internal/service。
package ark

import (
	"context"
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
	ReadSetting               func() (*model.SystemSetting, Setting, error)
	FeatureEnabled            func(feature string) (bool, error)
	EncryptSecret             func(value string) (string, error)
	DecryptSecret             func(value string) (string, error)
	RequireAdmin              func(user *model.User) error
	AppendAdminAudit          func(actor *model.User, action, targetType, targetID, summary string, metadata any) error
	NormalizePage             func(page, limit int) (int, int)
	CallAPI                   func(ctx context.Context, setting Setting, action string, payload map[string]interface{}) (map[string]interface{}, error)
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
	ValidateAssetQuota        func(usage repository.UserStorageUsage, deltaBytes int64, policy platform.RuntimeResourcePolicy) error
	StoreFetchedResource      func(userID string, existing *model.Resource, uploadKey *string, fileName string, data []byte, width, height int, durationMs int64) (*model.Resource, error)
	ResourceForUploadKey      func(userID string, uploadKey *string) (*model.Resource, error)
	RuntimePolicy             func() (platform.RuntimePolicySetting, error)
	NormalizeUploadKey        func(values []string) *string
	ValidatePublicBaseURL     func(value string) error
}

// Service 是方舟素材库的业务入口。
type Service struct {
	repo *repository.Repository
	host *Host
}

// New 构造方舟素材库服务。
func New(repo *repository.Repository, host *Host) *Service {
	return &Service{repo: repo, host: host}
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
