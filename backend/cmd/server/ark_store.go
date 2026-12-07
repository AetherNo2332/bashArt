package main

import (
	"errors"
	"time"

	"yingce/backend/internal/ark"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// arkStore 把仓库实现适配到 ark.Store。域包只认自己的 DTO 与错误哨兵，
// 持久化类型和错误在这里转换，避免 internal/ark 回指 internal/repository。
type arkStore struct {
	repo *repository.Repository
}

var _ ark.Store = (*arkStore)(nil)

func newArkStore(repo *repository.Repository) ark.Store {
	return &arkStore{repo: repo}
}

// mapArkStoreError 把仓库哨兵转换成 ark 的域哨兵；其余错误保持原样。
func mapArkStoreError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, repository.ErrInsufficientCredits):
		return ark.ErrInsufficientCredits
	case errors.Is(err, repository.ErrArkPortraitGroupTaken):
		return ark.ErrArkPortraitGroupTaken
	case errors.Is(err, repository.ErrArkPortraitSessionClosed):
		return ark.ErrArkPortraitSessionClosed
	default:
		return err
	}
}

func (s *arkStore) SystemSetting(key string) (*model.SystemSetting, error) {
	return s.repo.SystemSetting(key)
}

func (s *arkStore) SaveSystemSetting(setting *model.SystemSetting) error {
	return s.repo.SaveSystemSetting(setting)
}

func (s *arkStore) ArkPortraitUserGroups(userID string) ([]model.ArkPortraitGroup, error) {
	return s.repo.ArkPortraitUserGroups(userID)
}

func (s *arkStore) ArkPortraitGrantedGroups(userID string) ([]model.ArkPortraitGroup, error) {
	return s.repo.ArkPortraitGrantedGroups(userID)
}

func (s *arkStore) CountArkPortraitUserGroups(userID string, kind string) (int64, error) {
	return s.repo.CountArkPortraitUserGroups(userID, kind)
}

func (s *arkStore) ArkPortraitGroup(id string) (*model.ArkPortraitGroup, error) {
	return s.repo.ArkPortraitGroup(id)
}

func (s *arkStore) ArkPortraitGroupsByIDs(ids []string) (map[string]model.ArkPortraitGroup, error) {
	return s.repo.ArkPortraitGroupsByIDs(ids)
}

func (s *arkStore) ArkPortraitUserGroupForUser(userID, id string) (*model.ArkPortraitGroup, error) {
	return s.repo.ArkPortraitUserGroupForUser(userID, id)
}

func (s *arkStore) SaveArkPortraitGroup(group *model.ArkPortraitGroup) error {
	return s.repo.SaveArkPortraitGroup(group)
}

func (s *arkStore) DeleteArkPortraitGroupCascade(id string) error {
	return s.repo.DeleteArkPortraitGroupCascade(id)
}

func (s *arkStore) ArkPortraitGroupGranted(groupID string, userID string) (bool, error) {
	return s.repo.ArkPortraitGroupGranted(groupID, userID)
}

func (s *arkStore) ArkPortraitGrantedGroupIDs(userID string, groupIDs []string) (map[string]bool, error) {
	return s.repo.ArkPortraitGrantedGroupIDs(userID, groupIDs)
}

func (s *arkStore) ArkPortraitGroupGrantUsers(groupIDs []string) (map[string][]string, error) {
	return s.repo.ArkPortraitGroupGrantUsers(groupIDs)
}

func (s *arkStore) ReplaceArkPortraitGroupGrants(groupID string, grantAll bool, userIDs []string, actorID string) error {
	return s.repo.ReplaceArkPortraitGroupGrants(groupID, grantAll, userIDs, actorID)
}

func (s *arkStore) AdminArkPortraitGroups(filter ark.AdminArkPortraitGroupFilter) ([]model.ArkPortraitGroup, int64, error) {
	return s.repo.AdminArkPortraitGroups(repository.AdminArkPortraitGroupFilter{
		Kind:    filter.Kind,
		Scope:   filter.Scope,
		Expiry:  filter.Expiry,
		Keyword: filter.Keyword,
		Now:     filter.Now,
		Limit:   filter.Limit,
		Offset:  filter.Offset,
	})
}

func (s *arkStore) ArkPortraitGroupStats(now time.Time) (ark.ArkPortraitGroupStats, error) {
	stats, err := s.repo.ArkPortraitGroupStats(now)
	if err != nil {
		return ark.ArkPortraitGroupStats{}, err
	}
	return ark.ArkPortraitGroupStats{
		Real:     stats.Real,
		Virtual:  stats.Virtual,
		IP:       stats.IP,
		Expiring: stats.Expiring,
		Expired:  stats.Expired,
	}, nil
}

func (s *arkStore) CreateArkPortraitGroupWithCharge(group *model.ArkPortraitGroup, settleNote string) (*model.ArkPortraitGroup, error) {
	registered, err := s.repo.CreateArkPortraitGroupWithCharge(group, settleNote)
	return registered, mapArkStoreError(err)
}

func (s *arkStore) ArkPortraitAssetStatusCounts(groupIDs []string) (map[string]map[string]int64, error) {
	return s.repo.ArkPortraitAssetStatusCounts(groupIDs)
}

func (s *arkStore) CreateArkPortraitAsset(asset *model.ArkPortraitAsset) error {
	return s.repo.CreateArkPortraitAsset(asset)
}

func (s *arkStore) SaveArkPortraitAsset(asset *model.ArkPortraitAsset) error {
	return s.repo.SaveArkPortraitAsset(asset)
}

func (s *arkStore) ArkPortraitAsset(id string) (*model.ArkPortraitAsset, error) {
	return s.repo.ArkPortraitAsset(id)
}

func (s *arkStore) ArkPortraitAssetsForGroups(groupIDs []string, statuses []string) ([]model.ArkPortraitAsset, error) {
	return s.repo.ArkPortraitAssetsForGroups(groupIDs, statuses)
}

func (s *arkStore) CountArkPortraitGroupAssets(groupID string) (int64, error) {
	return s.repo.CountArkPortraitGroupAssets(groupID)
}

func (s *arkStore) DeleteArkPortraitAsset(id string) error {
	return s.repo.DeleteArkPortraitAsset(id)
}

func (s *arkStore) ArkPortraitSubmissionForLibraryAsset(userID string, libraryAssetID string) (*model.ArkPortraitAsset, error) {
	return s.repo.ArkPortraitSubmissionForLibraryAsset(userID, libraryAssetID)
}

func (s *arkStore) SetArkPortraitAssetLibraryAsset(id string, libraryAssetID string) error {
	return s.repo.SetArkPortraitAssetLibraryAsset(id, libraryAssetID)
}

func (s *arkStore) ProcessingArkPortraitAssets(limit int) ([]model.ArkPortraitAsset, error) {
	return s.repo.ProcessingArkPortraitAssets(limit)
}

func (s *arkStore) TouchArkPortraitAsset(id string) error {
	return s.repo.TouchArkPortraitAsset(id)
}

func (s *arkStore) ArkPortraitReviewQueue(status string, limit int, offset int) ([]model.ArkPortraitAsset, int64, error) {
	return s.repo.ArkPortraitReviewQueue(status, limit, offset)
}

func (s *arkStore) CountArkPortraitAssetsByStatus(status string) (int64, error) {
	return s.repo.CountArkPortraitAssetsByStatus(status)
}

func (s *arkStore) ArkPortraitAssetsByIDs(ids []string) ([]model.ArkPortraitAsset, error) {
	return s.repo.ArkPortraitAssetsByIDs(ids)
}

func (s *arkStore) ArkPortraitAssetAccessRows(arkAssetIDs []string) ([]ark.ArkPortraitAssetAccess, error) {
	rows, err := s.repo.ArkPortraitAssetAccessRows(arkAssetIDs)
	if err != nil {
		return nil, err
	}
	result := make([]ark.ArkPortraitAssetAccess, 0, len(rows))
	for _, row := range rows {
		result = append(result, ark.ArkPortraitAssetAccess{
			ArkAssetID:  row.ArkAssetID,
			GroupID:     row.GroupID,
			GroupUserID: row.GroupUserID,
			Scope:       row.Scope,
			GrantAll:    row.GrantAll,
			ExpiresAt:   row.ExpiresAt,
		})
	}
	return result, nil
}

func (s *arkStore) ArkPortraitSessionByState(state string) (*model.ArkPortraitSession, error) {
	return s.repo.ArkPortraitSessionByState(state)
}

func (s *arkStore) ArkPortraitSessionForUser(userID, id string) (*model.ArkPortraitSession, error) {
	return s.repo.ArkPortraitSessionForUser(userID, id)
}

func (s *arkStore) CountRecentArkPortraitSessions(userID string, since time.Time) (int64, error) {
	return s.repo.CountRecentArkPortraitSessions(userID, since)
}

func (s *arkStore) CreateArkPortraitSessionWithReservation(session *model.ArkPortraitSession, order *model.BillingOrder) error {
	return mapArkStoreError(s.repo.CreateArkPortraitSessionWithReservation(session, order))
}

func (s *arkStore) CountActiveArkPortraitUserSessions(userID string, now time.Time) (int64, error) {
	return s.repo.CountActiveArkPortraitUserSessions(userID, now)
}

func (s *arkStore) ExpiredPendingArkPortraitSessions(now time.Time, limit int) ([]model.ArkPortraitSession, error) {
	return s.repo.ExpiredPendingArkPortraitSessions(now, limit)
}

func (s *arkStore) FinishArkPortraitSession(id, status, resultCode, message, refundNote string) (bool, error) {
	return s.repo.FinishArkPortraitSession(id, status, resultCode, message, refundNote)
}

func (s *arkStore) PendingArkPortraitSessions(userID string, scope string, now time.Time, limit int) ([]model.ArkPortraitSession, error) {
	return s.repo.PendingArkPortraitSessions(userID, scope, now, limit)
}

func (s *arkStore) CompleteArkPortraitSession(sessionID string, group *model.ArkPortraitGroup, settleNote string) (*model.ArkPortraitGroup, error) {
	registered, err := s.repo.CompleteArkPortraitSession(sessionID, group, settleNote)
	return registered, mapArkStoreError(err)
}

func (s *arkStore) SetArkPortraitSessionToken(id string, cipher string) error {
	return s.repo.SetArkPortraitSessionToken(id, cipher)
}

func (s *arkStore) ReserveBillingOrder(order *model.BillingOrder) error {
	return mapArkStoreError(s.repo.ReserveBillingOrder(order))
}

func (s *arkStore) RefundArkGroupBillingOrder(orderID string, note string) error {
	return s.repo.RefundArkGroupBillingOrder(orderID, note)
}

func (s *arkStore) StaleArkGroupBillingOrders(before time.Time, limit int) ([]model.BillingOrder, error) {
	return s.repo.StaleArkGroupBillingOrders(before, limit)
}

func (s *arkStore) BillingOrdersByIDs(ids []string) (map[string]model.BillingOrder, error) {
	return s.repo.BillingOrdersByIDs(ids)
}

func (s *arkStore) AssetForUser(userID string, id string) (*model.Asset, error) {
	return s.repo.AssetForUser(userID, id)
}

func (s *arkStore) AssetsForUserIDs(userID string, ids []string) ([]model.Asset, error) {
	return s.repo.AssetsForUserIDs(userID, ids)
}

func (s *arkStore) AssetRefsByIDPrefix(prefix string) ([]model.Asset, error) {
	return s.repo.AssetRefsByIDPrefix(prefix)
}

func (s *arkStore) UpsertAsset(asset *model.Asset) error {
	return s.repo.UpsertAsset(asset)
}

func (s *arkStore) UpdateUserAssetPayload(userID string, assetID string, mutate func(asset *model.Asset, payload map[string]any) (bool, error)) (bool, error) {
	return s.repo.UpdateUserAssetPayload(userID, assetID, mutate)
}

func (s *arkStore) ResourceForUser(userID string, id string) (*model.Resource, error) {
	return s.repo.ResourceForUser(userID, id)
}

func (s *arkStore) ResourcesByIDs(resourceIDs []string) ([]model.Resource, error) {
	return s.repo.ResourcesByIDs(resourceIDs)
}

func (s *arkStore) UserStorageUsage(userID string) (ark.UserStorageUsage, error) {
	usage, err := s.repo.UserStorageUsage(userID)
	if err != nil {
		return ark.UserStorageUsage{}, err
	}
	return ark.UserStorageUsage{
		AssetCount:   usage.AssetCount,
		AssetBytes:   usage.AssetBytes,
		CanvasCount:  usage.CanvasCount,
		CanvasBytes:  usage.CanvasBytes,
		TaskCount:    usage.TaskCount,
		TaskBytes:    usage.TaskBytes,
		APICallCount: usage.APICallCount,
	}, nil
}

func (s *arkStore) ArkPrivateAssetBinding(resourceID string, projectName string) (*model.ArkPrivateAssetBinding, error) {
	return s.repo.ArkPrivateAssetBinding(resourceID, projectName)
}

func (s *arkStore) CreateArkPrivateAssetBinding(binding *model.ArkPrivateAssetBinding) (bool, error) {
	return s.repo.CreateArkPrivateAssetBinding(binding)
}

func (s *arkStore) SaveArkPrivateAssetBinding(binding *model.ArkPrivateAssetBinding) error {
	return s.repo.SaveArkPrivateAssetBinding(binding)
}

func (s *arkStore) UsersByIDs(ids []string) (map[string]model.User, error) {
	return s.repo.UsersByIDs(ids)
}
