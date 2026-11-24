package model

import "time"

// Studio 二开业务模型。字段与 Studio 交付一一对应，只去掉指向不存在表的依赖；
// 迁移落在 database 包的 v111–v115，接在 fork v110 之后，不挪用历史版本。

const (
	UserPricingTierStandard       = "standard"
	UserPricingTierSpecialInvited = "special_invited"
)

// NormalizeUserPricingTier 把未知或空档位归一为标准档；计费只认这两个值。
func NormalizeUserPricingTier(tier string) string {
	if tier == UserPricingTierSpecialInvited {
		return UserPricingTierSpecialInvited
	}
	return UserPricingTierStandard
}

// MembershipRank 给出会员等级序，未知等级为 0。
func MembershipRank(tier string) int {
	switch tier {
	case "creator":
		return 1
	case "pro":
		return 2
	}
	return 0
}

type MembershipGrant struct {
	ID             string    `json:"id" gorm:"primaryKey;size:36"`
	UserID         string    `json:"userId" gorm:"size:36;index"`
	PaymentOrderID string    `json:"paymentOrderId" gorm:"size:36;uniqueIndex"`
	ProductName    string    `json:"productName" gorm:"size:120"`
	Tier           string    `json:"tier" gorm:"size:24"`
	StartsAt       time.Time `json:"startsAt" gorm:"index"`
	ExpiresAt      time.Time `json:"expiresAt" gorm:"index"`
	CreatedAt      time.Time `json:"createdAt"`
}

// MembershipContent 的正文不对任何目录接口序列化，管理员接口也一样。
type MembershipContent struct {
	ID        string    `json:"id" gorm:"primaryKey;size:36"`
	Title     string    `json:"title" gorm:"size:120"`
	Summary   string    `json:"summary" gorm:"size:500"`
	Tier      string    `json:"tier" gorm:"size:24"`
	Body      string    `json:"-" gorm:"type:text"`
	Enabled   bool      `json:"enabled" gorm:"index"`
	CreatedBy string    `json:"-" gorm:"size:36"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Invitation 只保存摘要，原文只在创建时返回一次。
type Invitation struct {
	ID          string     `gorm:"primaryKey;size:64" json:"id"`
	CodeHash    string     `gorm:"size:64;not null;uniqueIndex" json:"-"`
	Label       string     `gorm:"size:120;not null" json:"label"`
	PricingTier string     `gorm:"size:32;not null;default:standard" json:"pricingTier"`
	MaxUses     int        `gorm:"not null" json:"maxUses"`
	UsedCount   int        `gorm:"not null;default:0" json:"usedCount"`
	ExpiresAt   time.Time  `gorm:"not null;index" json:"expiresAt"`
	RevokedAt   *time.Time `json:"revokedAt,omitempty"`
	CreatedBy   string     `gorm:"size:64;not null" json:"createdBy"`
	CreatedAt   time.Time  `json:"createdAt"`
}

type InvitationUse struct {
	ID           string    `gorm:"primaryKey;size:64" json:"id"`
	InvitationID string    `gorm:"size:64;not null;index" json:"invitationId"`
	UserID       string    `gorm:"size:64;not null;uniqueIndex" json:"userId"`
	PricingTier  string    `gorm:"size:32;not null;default:standard" json:"pricingTier"`
	CreatedAt    time.Time `json:"createdAt"`
}

// ModerationCase 保留原始举报，处置是只追加的事件。
type ModerationCase struct {
	ID               string    `json:"id" gorm:"primaryKey;size:36"`
	ReporterID       string    `json:"reporterId" gorm:"size:36;index"`
	Category         string    `json:"category" gorm:"size:32;index"`
	Source           string    `json:"source" gorm:"size:16"`
	Description      string    `json:"description" gorm:"type:text"`
	Location         string    `json:"location" gorm:"size:1000"`
	Contact          string    `json:"contact" gorm:"size:200"`
	Status           string    `json:"status" gorm:"size:20;index"`
	ResourceID       string    `json:"resourceId" gorm:"size:36;index"`
	Quarantined      bool      `json:"quarantined" gorm:"not null;default:false"`
	ResourceSnapshot string    `json:"resourceSnapshot" gorm:"type:text"`
	EvidenceJSON     string    `json:"evidenceJson" gorm:"type:text"`
	PublicReply      string    `json:"publicReply" gorm:"size:2000"`
	Version          int       `json:"version" gorm:"not null;default:1"`
	CreatedAt        time.Time `json:"createdAt" gorm:"index"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

type ModerationEvent struct {
	ID          string    `json:"id" gorm:"primaryKey;size:36"`
	CaseID      string    `json:"caseId" gorm:"size:36;index"`
	ActorID     string    `json:"actorId" gorm:"size:36"`
	ActorName   string    `json:"actorName" gorm:"size:120"`
	Action      string    `json:"action" gorm:"size:32;index"`
	Note        string    `json:"note" gorm:"type:text"`
	Destination string    `json:"destination" gorm:"size:200"`
	Reference   string    `json:"reference" gorm:"size:200"`
	CreatedAt   time.Time `json:"createdAt" gorm:"index"`
}

// SupplierBillReconciliation 是独立于用户钱包的人工对账记录，历史不可覆盖。
type SupplierBillReconciliation struct {
	ID                  string    `json:"id" gorm:"primaryKey;size:36"`
	APICallLogID        string    `json:"apiCallLogId" gorm:"size:36;index"`
	ChannelID           string    `json:"channelId" gorm:"size:36;uniqueIndex:idx_supplier_bill_identity,priority:1"`
	ProviderRequestID   string    `json:"providerRequestId" gorm:"size:160;uniqueIndex:idx_supplier_bill_identity,priority:2"`
	BillReference       string    `json:"billReference" gorm:"size:120;uniqueIndex:idx_supplier_bill_identity,priority:3"`
	EvidenceSHA256      string    `json:"evidenceSha256" gorm:"size:64"`
	Currency            string    `json:"currency" gorm:"size:12"`
	ActualCostMicros    int64     `json:"actualCostMicros"`
	EstimatedCostMicros int64     `json:"estimatedCostMicros"`
	EstimateAvailable   bool      `json:"estimateAvailable"`
	Note                string    `json:"note" gorm:"size:500"`
	ActorID             string    `json:"actorId" gorm:"size:36"`
	CreatedAt           time.Time `json:"createdAt"`
}

// StudioMigrationRun 是一次旧 Studio 数据导入的运行记录，用来判定目标库是否已被
// 某次导入占用，以及是否允许同一运行续跑。它不属于业务数据，只由 migrate-studio 维护。
type StudioMigrationRun struct {
	ImportID string `json:"importId" gorm:"primaryKey;size:64"`
	// SourceKind/SourceSchema 记录来源形态，防止换一份来源续跑同一个 importId。
	SourceKind   string    `json:"sourceKind" gorm:"size:32;not null"`
	SourceSchema int64     `json:"sourceSchema;not null"`
	TargetSchema int64     `json:"targetSchema;not null"`
	Status       string    `json:"status" gorm:"size:24;not null;index"`
	RowsImported int64     `json:"rowsImported;not null;default:0"`
	StartedAt    time.Time `json:"startedAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
	LastError    string    `json:"lastError,omitempty" gorm:"type:text"`
}

func (StudioMigrationRun) TableName() string { return "studio_migration_runs" }

// 运行状态取值。
const (
	StudioMigrationRunning   = "running"
	StudioMigrationCompleted = "completed"
	StudioMigrationFailed    = "failed"
)

// StudioMigrationBatch 是按表记录的导入进度。每批数据与它的进度记录在同一事务提交，
// 因此中断后可以从这张表判断哪些表已导入完、哪些要重跑。
type StudioMigrationBatch struct {
	// ID 是「导入 ID + 表名」拼出来的自然键；表名可达 96 字符、导入 ID 可达 64，
	// 所以必须留够长度——PostgreSQL 会真的按 varchar 长度拒绝（SQLite 不校验）。
	ID           string    `json:"id" gorm:"primaryKey;size:200"`
	ImportID     string    `json:"importId" gorm:"size:64;not null;uniqueIndex:idx_studio_migration_batch,priority:1"`
	SourceTable  string    `json:"tableName" gorm:"column:table_name;size:96;not null;uniqueIndex:idx_studio_migration_batch,priority:2"`
	RowsImported int64     `json:"rowsImported;not null;default:0"`
	Status       string    `json:"status" gorm:"size:24;not null"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

func (StudioMigrationBatch) TableName() string { return "studio_migration_batches" }
