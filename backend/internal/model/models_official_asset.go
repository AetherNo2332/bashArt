package model

import (
	"encoding/json"
	"strings"
	"time"
)

// 官方素材库与素材推荐来自上游 v1.8.6，落在独立的 yingce_schema_migrations 账本里，
// 不占用主账本版本号。官方素材只存元数据 + Resource 引用，文件继续走现有 Resource
// 与对象存储体系，不复制媒体、不给 assets 加 scope。
//
// 软删除约定：OfficialAsset.DeletedAt 是普通 *time.Time，不是 gorm.DeletedAt。
// GORM 不会自动过滤它；用户侧查询必须显式写 `deleted_at IS NULL`，管理侧按状态显式处理，
// 这样管理端不会因为框架行为丢掉草稿与已下架素材。

// OfficialAssetStatus 是官方素材的发布状态。
type OfficialAssetStatus string

const (
	OfficialAssetStatusDraft       OfficialAssetStatus = "draft"
	OfficialAssetStatusPublished   OfficialAssetStatus = "published"
	OfficialAssetStatusUnpublished OfficialAssetStatus = "unpublished"
)

// IsValid 报告该状态是否为三个合法值之一。
func (s OfficialAssetStatus) IsValid() bool {
	switch s {
	case OfficialAssetStatusDraft, OfficialAssetStatusPublished, OfficialAssetStatusUnpublished:
		return true
	default:
		return false
	}
}

// 官方素材的媒体类型；非法值由 service 层直接拒绝，不静默改默认值。
const (
	OfficialAssetMediaTypeImage  = "image"
	OfficialAssetMediaTypeVideo  = "video"
	OfficialAssetMediaTypeAudio  = "audio"
	OfficialAssetMediaTypeEntity = "entity"
)

// 标签入库上限（校验在 service 层，超限拒绝，不截断）。
const (
	OfficialAssetTagMaxCount = 20
	OfficialAssetTagMaxRunes = 40
)

// 导入记录的作用域。
const (
	OfficialAssetImportScopeLibrary = "library"
	OfficialAssetImportScopeProject = "project"
)

type OfficialAssetRecommendationStatus string

const (
	OfficialAssetRecommendationPending          OfficialAssetRecommendationStatus = "pending"
	OfficialAssetRecommendationApproved         OfficialAssetRecommendationStatus = "approved"
	OfficialAssetRecommendationRejected         OfficialAssetRecommendationStatus = "rejected"
	OfficialAssetRecommendationChangesRequested OfficialAssetRecommendationStatus = "changes_requested"
)

type OfficialAsset struct {
	ID                    string `json:"id" gorm:"primaryKey;size:36"`
	CharacterSnapshotJSON string `json:"-" gorm:"type:text"`
	// ResourceID 只存 Resource ID；封面与播放地址由前端按 resource: 存储键换取，
	// 不落临时签名地址、PublicURL 或 ObjectKey 副本。
	ResourceID  string        `json:"resourceId" gorm:"index;size:36;index:idx_official_assets_resource,priority:1"`
	Title       string        `json:"title" gorm:"size:240"`
	Description string        `json:"description" gorm:"type:text"`
	MediaType   string        `json:"mediaType" gorm:"index;size:24"`
	Category    AssetCategory `json:"category" gorm:"index;size:32"`
	// TagsJSON 存 JSON 数组（如 `["a","b"]`），对外以 tags: string[] 呈现。
	TagsJSON    string              `json:"-" gorm:"type:text"`
	SourceName  string              `json:"sourceName" gorm:"size:240"`
	SourceURL   string              `json:"sourceUrl" gorm:"size:500"`
	LicenseNote string              `json:"licenseNote" gorm:"type:text"`
	UsageNote   string              `json:"usageNote" gorm:"type:text"`
	Status      OfficialAssetStatus `json:"status" gorm:"index;size:24;index:idx_official_assets_status_sort,priority:1"`
	SortOrder   int                 `json:"sortOrder" gorm:"index:idx_official_assets_status_sort,priority:2"`
	CreatedBy   string              `json:"createdBy" gorm:"index;size:36"`
	CreatedAt   time.Time           `json:"createdAt"`
	UpdatedAt   time.Time           `json:"updatedAt" gorm:"index:idx_official_assets_status_sort,priority:3"`
	// PublishedAt 只在首次发布时写入，之后再发布或下架都不改。
	PublishedAt *time.Time `json:"publishedAt,omitempty"`
	DeletedAt   *time.Time `json:"deletedAt,omitempty" gorm:"index"`
}

func (OfficialAsset) TableName() string { return "official_assets" }

// OfficialAssetImport 是官方素材的导入去重记录。
//
// 唯一索引是 (scope, owner_id, official_asset_id)：同一用户或同一项目重复导入同一官方素材时
// 数据库直接冲突，service 把它翻译成「已存在」。AssetID 不进唯一索引——第二次导入会产生新的
// AssetID，若把它算进去唯一索引永远冲突不上，去重就失效了。
type OfficialAssetImport struct {
	ID              string `json:"id" gorm:"primaryKey;size:36"`
	OfficialAssetID string `json:"officialAssetId" gorm:"index;size:36;uniqueIndex:idx_official_asset_imports_unique,priority:3"`
	Scope           string `json:"scope" gorm:"size:16;uniqueIndex:idx_official_asset_imports_unique,priority:1"`
	OwnerID         string `json:"ownerId" gorm:"size:36;uniqueIndex:idx_official_asset_imports_unique,priority:2"`
	// AssetID 指向导入后创建的 assets.id；官方素材下架或删除后这行保留，已导入资产照常可用。
	AssetID   string    `json:"assetId" gorm:"index;size:80"`
	CreatedAt time.Time `json:"createdAt"`
}

func (OfficialAssetImport) TableName() string { return "official_asset_imports" }

type OfficialAssetRecommendation struct {
	ID              string                            `json:"id" gorm:"primaryKey;size:36"`
	AssetID         string                            `json:"assetId" gorm:"index;size:80"`
	SubmitterID     string                            `json:"submitterId" gorm:"index;size:36"`
	Title           string                            `json:"title" gorm:"size:240"`
	Note            string                            `json:"note" gorm:"type:text"`
	SnapshotJSON    string                            `json:"-" gorm:"type:text"`
	ConsentVersion  string                            `json:"consentVersion,omitempty" gorm:"size:40"`
	ConsentAt       *time.Time                        `json:"consentAt,omitempty"`
	Status          OfficialAssetRecommendationStatus `json:"status" gorm:"index;size:32"`
	ReviewerID      string                            `json:"reviewerId,omitempty" gorm:"index;size:36"`
	ReviewerNote    string                            `json:"reviewerNote,omitempty" gorm:"type:text"`
	OfficialAssetID string                            `json:"officialAssetId,omitempty" gorm:"index;size:36"`
	ReviewedAt      *time.Time                        `json:"reviewedAt,omitempty"`
	CreatedAt       time.Time                         `json:"createdAt"`
	UpdatedAt       time.Time                         `json:"updatedAt"`
}

func (OfficialAssetRecommendation) TableName() string { return "official_asset_recommendations" }

// NormalizeOfficialAssetTags 去空格、去空、按首次出现顺序去重，不做长度截断。
func NormalizeOfficialAssetTags(tags []string) []string {
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if _, exists := seen[tag]; exists {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	return out
}

// EncodeOfficialAssetTags 空标签存 "[]" 而不是 ""，保证 Decode 与查询行为一致。
func EncodeOfficialAssetTags(tags []string) (string, error) {
	normalized := NormalizeOfficialAssetTags(tags)
	if len(normalized) == 0 {
		return "[]", nil
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// DecodeOfficialAssetTags 空字符串按历史空值容忍为 nil，"[]" 解码为空切片；
// 非法 JSON 返回错误，调用方不得静默当成无标签。
func DecodeOfficialAssetTags(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var tags []string
	if err := json.Unmarshal([]byte(raw), &tags); err != nil {
		return nil, err
	}
	return tags, nil
}
