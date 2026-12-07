package storage

import (
	"fmt"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const (
	// StorageOverLimitGracePeriod 是超出容量后允许继续写入的宽限期，结束后账号进入只读。
	StorageOverLimitGracePeriod = 7 * 24 * time.Hour
	// MaxUserStoredFileBytes 是单账号有效容量上限，防止扩容记录累加溢出或误配置。
	MaxUserStoredFileBytes = int64(1) << 50
	MaxStorageGrantBytes   = int64(100_000) << 30
	MaxStorageGrantDays    = 3650
	StorageStatusCacheTTL  = 15 * time.Second
	StorageStatusCacheSize = 4096
)

// AccountFileStorageUsage 是账号文件容量的只读视图，避免调用方重复拼装同名字段。
type AccountFileStorageUsage struct {
	UsedBytes      int64      `json:"usedBytes"`
	TotalBytes     int64      `json:"totalBytes"`
	BaseBytes      int64      `json:"baseBytes"`
	PurchasedBytes int64      `json:"purchasedBytes"`
	NextExpiresAt  *time.Time `json:"nextExpiresAt,omitempty"`
	OverLimit      bool       `json:"overLimit"`
	OverLimitSince *time.Time `json:"overLimitSince,omitempty"`
	ReadOnlyAt     *time.Time `json:"readOnlyAt,omitempty"`
	ReadOnly       bool       `json:"readOnly"`
}

// AdminStorageGrantRequest 是管理员赠送容量的唯一入参形状。
type AdminStorageGrantRequest struct {
	Bytes        int64  `json:"bytes"`
	DurationDays int    `json:"durationDays"`
	Note         string `json:"note"`
}

type RevokeStorageGrantRequest struct {
	Reason string `json:"reason"`
}

// AdminUserStorage 汇总管理端查看的账号用量与赠送记录。
type AdminUserStorage struct {
	Usage  AccountFileStorageUsage  `json:"usage"`
	Grants []model.UserStorageGrant `json:"grants"`
}

// AccountStorageSnapshot 是纯计算的输入：调用方负责读取数据库并注入策略值。
type AccountStorageSnapshot struct {
	UsedBytes      int64
	BaseBytes      int64
	PurchasedBytes int64
	NextExpiresAt  *time.Time
	OverLimitSince *time.Time
	Now            time.Time
}

// ComputeAccountStorageUsage 仅根据快照推导超额与只读状态；不观察、不写库。
// 宽限期起点为空时不推断只读，由调用方决定是否记录观察起点。
func ComputeAccountStorageUsage(snapshot AccountStorageSnapshot) AccountFileStorageUsage {
	usage := AccountFileStorageUsage{
		UsedBytes:      snapshot.UsedBytes,
		BaseBytes:      snapshot.BaseBytes,
		PurchasedBytes: snapshot.PurchasedBytes,
		TotalBytes:     CapStoredFileLimit(snapshot.BaseBytes + snapshot.PurchasedBytes),
		NextExpiresAt:  snapshot.NextExpiresAt,
	}
	usage.OverLimit = usage.UsedBytes > usage.TotalBytes
	if !usage.OverLimit || snapshot.OverLimitSince == nil {
		return usage
	}
	since := *snapshot.OverLimitSince
	readOnlyAt := since.Add(StorageOverLimitGracePeriod)
	usage.OverLimitSince = &since
	usage.ReadOnlyAt = &readOnlyAt
	// 零值 Now 视为已到期：缺少时钟时必须 fail closed，不能把只读账号放行。
	usage.ReadOnly = snapshot.Now.IsZero() || !snapshot.Now.Before(readOnlyAt)
	return usage
}

// CapStoredFileLimit 收敛有效容量，非法或不合理的累加值一律回落到上限。
func CapStoredFileLimit(value int64) int64 {
	if value < 0 || value > MaxUserStoredFileBytes {
		return MaxUserStoredFileBytes
	}
	return value
}

func ValidStorageGrantSize(bytes int64, days int) error {
	if bytes <= 0 || bytes > MaxStorageGrantBytes || bytes%(int64(1)<<30) != 0 {
		return kernel.BadAuthRequest("扩容容量必须是 1-100000 GB 的整数")
	}
	if days < 0 || days > MaxStorageGrantDays {
		return kernel.BadAuthRequest(fmt.Sprintf("扩容有效期必须是 0-%d 天（0 表示永久）", MaxStorageGrantDays))
	}
	return nil
}

// StorageReadOnlyError 只在只读态返回错误；容量格式化仍由调用方注入，避免复制展示规则。
func StorageReadOnlyError(usage AccountFileStorageUsage, formattedLimit string) *kernel.AppError {
	if !usage.ReadOnly {
		return nil
	}
	details := map[string]any{"usedBytes": usage.UsedBytes, "totalBytes": usage.TotalBytes}
	if usage.ReadOnlyAt != nil {
		details["readOnlyAt"] = usage.ReadOnlyAt.UTC().Format(time.RFC3339)
	}
	return kernel.StorageReadOnly(fmt.Sprintf("账号文件已超出 %s 容量且宽限期已结束，当前为只读状态。请删除素材腾出空间或购买存储空间", formattedLimit), details)
}

// AccountStorageState 是持久化的超额观察起点，避免 storage 依赖 repository/model 的写入细节。
type AccountStorageState struct {
	OverLimitSince *time.Time
}

// QuotaStore 是容量判定需要的最小读取面；返回的 nil 状态表示尚未记录超额。
type QuotaStore interface {
	UserStoredFileBytes(userID string) (int64, error)
	UserStorageGrantSummary(userID string, now time.Time) (purchased int64, nextExpiry *time.Time, err error)
	UserStorageState(userID string) (*AccountStorageState, error)
	MarkStorageOverLimit(userID string, now time.Time) (*AccountStorageState, error)
	ClearStorageOverLimit(userID string, now time.Time) error
}

// ActiveTaskUsageProbe 暴露账号当前任务占用，使配额判定无需 import task 控制面。
type ActiveTaskUsageProbe interface {
	ActiveTaskCount(userID string) (int64, error)
	ActiveTaskBytes(userID string) (int64, error)
}
