package storage

import (
	"errors"
	"log/slog"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type storageStatusEntry struct {
	value   AccountFileStorageUsage
	expires time.Time
}

// StoredFileLimit 是所有账号文件容量判断的唯一入口。
func (s *Application) StoredFileLimit(userID string, baseGB int64) (int64, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	base := kernel.Gigabytes(baseGB)
	purchased, _, err := s.deps.Quota.UserStorageGrantSummary(userID, time.Now())
	if err != nil {
		return 0, err
	}
	return CapStoredFileLimit(base + purchased), nil
}

// AccountFileStorageUsage 总是实时计算并刷新只读判定缓存，用户清理或扩容后刷新用量即可解除限制。
func (s *Application) AccountFileStorageUsage(userID string) (*AccountFileStorageUsage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	usage, err := s.ComputeAccountStorageStatus(userID, time.Now(), true)
	if err != nil {
		return nil, err
	}
	s.storeStorageStatus(userID, *usage)
	return usage, nil
}

// ComputeAccountStorageStatus 在 observe=true 时记录或清除超额起点；管理端查看只读不写。
func (s *Application) ComputeAccountStorageStatus(userID string, now time.Time, observe bool) (*AccountFileStorageUsage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	policy, err := s.deps.Policy.StoragePolicy()
	if err != nil {
		return nil, err
	}
	used, err := s.deps.Quota.UserStoredFileBytes(userID)
	if err != nil {
		return nil, err
	}
	purchased, nextExpiry, err := s.deps.Quota.UserStorageGrantSummary(userID, now)
	if err != nil {
		return nil, err
	}
	state, err := s.deps.Quota.UserStorageState(userID)
	if err != nil {
		return nil, err
	}
	var since *time.Time
	if state != nil {
		since = state.OverLimitSince
	}
	snapshot := AccountStorageSnapshot{
		UsedBytes: used, BaseBytes: kernel.Gigabytes(policy.StoredFileGB),
		PurchasedBytes: purchased, NextExpiresAt: nextExpiry, OverLimitSince: since, Now: now,
	}
	usage := ComputeAccountStorageUsage(snapshot)
	if !usage.OverLimit {
		if observe && state != nil && state.OverLimitSince != nil {
			if err := s.deps.Quota.ClearStorageOverLimit(userID, now); err != nil {
				return nil, err
			}
		}
		return &usage, nil
	}
	if (state == nil || state.OverLimitSince == nil) && observe {
		if state, err = s.deps.Quota.MarkStorageOverLimit(userID, now); err != nil {
			return nil, err
		}
		if state != nil {
			snapshot.OverLimitSince = state.OverLimitSince
			usage = ComputeAccountStorageUsage(snapshot)
		}
	}
	return &usage, nil
}

func (s *Application) cachedStorageStatus(userID string) (AccountFileStorageUsage, error) {
	now := time.Now()
	s.capacity.mu.Lock()
	entry, ok := s.capacity.cache[userID]
	s.capacity.mu.Unlock()
	if ok && now.Before(entry.expires) {
		return entry.value, nil
	}
	usage, err := s.ComputeAccountStorageStatus(userID, now, true)
	if err != nil {
		return AccountFileStorageUsage{}, err
	}
	s.storeStorageStatus(userID, *usage)
	return *usage, nil
}

func (s *Application) storeStorageStatus(userID string, value AccountFileStorageUsage) {
	s.capacity.mu.Lock()
	defer s.capacity.mu.Unlock()
	if s.capacity.cache == nil || len(s.capacity.cache) >= StorageStatusCacheSize {
		s.capacity.cache = make(map[string]storageStatusEntry)
	}
	s.capacity.cache[userID] = storageStatusEntry{value: value, expires: time.Now().Add(StorageStatusCacheTTL)}
}

func (s *Application) InvalidateStorageStatus(userID string) {
	if err := s.ready(); err != nil {
		slog.Error("storage cache unavailable", "error", err)
		return
	}
	s.capacity.mu.Lock()
	defer s.capacity.mu.Unlock()
	delete(s.capacity.cache, userID)
}

// RequireStorageWritable 供只读守卫调用：宽限期结束仍超额时拒绝内容写入。
func (s *Application) RequireStorageWritable(userID string) error {
	if err := s.ready(); err != nil {
		return err
	}
	if strings.TrimSpace(userID) == "" {
		return nil
	}
	usage, err := s.cachedStorageStatus(userID)
	if err != nil {
		return err
	}
	if err := StorageReadOnlyError(usage, FormatStorageLimit(usage.TotalBytes)); err != nil {
		return err
	}
	return nil
}

func (s *Application) UserStorageGrants(actor *model.User) ([]model.UserStorageGrant, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	return s.deps.Grants.UserStorageGrants(actor.ID, 100)
}

func (s *Application) AdminUserStorage(actor *model.User, userID string) (*AdminUserStorage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.Admin.RequireAdmin(actor); err != nil {
		return nil, err
	}
	user, err := s.deps.Grants.User(strings.TrimSpace(userID))
	if err != nil {
		return nil, err
	}
	usage, err := s.ComputeAccountStorageStatus(user.ID, time.Now(), false)
	if err != nil {
		return nil, err
	}
	grants, err := s.deps.Grants.UserStorageGrants(user.ID, 200)
	if err != nil {
		return nil, err
	}
	return &AdminUserStorage{Usage: *usage, Grants: grants}, nil
}

func (s *Application) AdminGrantUserStorage(actor *model.User, userID string, request AdminStorageGrantRequest) (*model.UserStorageGrant, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.Admin.RequireAdmin(actor); err != nil {
		return nil, err
	}
	user, err := s.deps.Grants.User(strings.TrimSpace(userID))
	if err != nil {
		return nil, err
	}
	if err := ValidStorageGrantSize(request.Bytes, request.DurationDays); err != nil {
		return nil, err
	}
	now := time.Now()
	grant := &model.UserStorageGrant{
		ID: kernel.NewID(), UserID: user.ID, Source: model.UserStorageGrantSourceAdmin,
		Bytes: request.Bytes, DurationDays: request.DurationDays, StartsAt: now,
		Note: kernel.TruncateRunes(strings.TrimSpace(request.Note), 500), CreatedBy: actor.ID, CreatedAt: now,
	}
	if request.DurationDays > 0 {
		expires := now.Add(time.Duration(request.DurationDays) * 24 * time.Hour)
		grant.ExpiresAt = &expires
	}
	if err := s.deps.Grants.CreateUserStorageGrant(grant); err != nil {
		return nil, err
	}
	s.InvalidateStorageStatus(user.ID)
	if err := s.deps.Audit.AppendAdminAudit(actor, "storage_grant.create", "user", user.ID, "赠送存储空间", map[string]any{"grantId": grant.ID, "bytes": grant.Bytes, "durationDays": grant.DurationDays}); err != nil {
		return nil, err
	}
	return grant, nil
}

func (s *Application) AdminRevokeUserStorageGrant(actor *model.User, grantID string, request RevokeStorageGrantRequest) (*model.UserStorageGrant, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.Admin.RequireAdmin(actor); err != nil {
		return nil, err
	}
	reason := kernel.TruncateRunes(strings.TrimSpace(request.Reason), 500)
	if reason == "" {
		return nil, kernel.BadAuthRequest("请填写撤销原因")
	}
	grant, err := s.deps.Grants.RevokeUserStorageGrant(grantID, actor.ID, reason, time.Now())
	if errors.Is(err, ErrStorageGrantNotFound) {
		return nil, kernel.NotFound(err.Error())
	}
	if err != nil {
		return nil, err
	}
	s.InvalidateStorageStatus(grant.UserID)
	if err := s.deps.Audit.AppendAdminAudit(actor, "storage_grant.revoke", "user", grant.UserID, "撤销存储空间", map[string]any{"grantId": grant.ID, "bytes": grant.Bytes, "reason": reason}); err != nil {
		return nil, err
	}
	return grant, nil
}

// afterStorageOrderGranted 让本实例的只读判定立即看到新容量；其它实例依赖短 TTL。
func (s *Application) afterStorageOrderGranted(order *model.PaymentOrder) {
	if order == nil || order.ProductKind != model.TopupProductKindStorage || order.Status != model.PaymentOrderCredited {
		return
	}
	s.InvalidateStorageStatus(order.UserID)
	slog.Info("storage grant applied", "user", order.UserID, "order", order.ID, "bytes", order.StorageBytes, "days", order.StorageDurationDays)
}

// AfterStorageOrderGranted invalidates the same storage policy state after payment commit.
func (s *Application) AfterStorageOrderGranted(order *model.PaymentOrder) {
	if err := s.ready(); err != nil {
		slog.Error("storage payment callback unavailable", "error", err)
		return
	}
	s.afterStorageOrderGranted(order)
}
