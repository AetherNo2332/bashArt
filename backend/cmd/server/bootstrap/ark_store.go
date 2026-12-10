package bootstrap

import (
	"errors"
	"time"

	"gorm.io/gorm"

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
	if repo == nil {
		return nil
	}
	return &arkStore{repo: repo}
}

// arkStoreNotFoundError adds the domain sentinel without changing the original
// message or hiding the original error from single-error traversal and As.
type arkStoreNotFoundError struct{ cause error }

func (e *arkStoreNotFoundError) Error() string        { return e.cause.Error() }
func (e *arkStoreNotFoundError) Unwrap() error        { return e.cause }
func (e *arkStoreNotFoundError) Is(target error) bool { return target == ark.ErrNotFound }

// mapArkStoreError 把仓库哨兵转换成 ark 的域哨兵；其余错误保持原样。
func mapArkStoreError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return &arkStoreNotFoundError{cause: err}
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
	result, err := s.repo.SystemSetting(key)
	return result, mapArkStoreError(err)
}

func (s *arkStore) SaveSystemSetting(setting *model.SystemSetting) error {
	return mapArkStoreError(s.repo.SaveSystemSetting(setting))
}

func (s *arkStore) ArkPortraitUserGroups(userID string) ([]model.ArkPortraitGroup, error) {
	result, err := s.repo.ArkPortraitUserGroups(userID)
	return result, mapArkStoreError(err)
}

func (s *arkStore) ArkPortraitGrantedGroups(userID string) ([]model.ArkPortraitGroup, error) {
	result, err := s.repo.ArkPortraitGrantedGroups(userID)
	return result, mapArkStoreError(err)
}

func (s *arkStore) CountArkPortraitUserGroups(userID string, kind string) (int64, error) {
	result, err := s.repo.CountArkPortraitUserGroups(userID, kind)
	return result, mapArkStoreError(err)
}

func (s *arkStore) ArkPortraitGroup(id string) (*model.ArkPortraitGroup, error) {
	result, err := s.repo.ArkPortraitGroup(id)
	return result, mapArkStoreError(err)
}

func (s *arkStore) ArkPortraitGroupsByIDs(ids []string) (map[string]model.ArkPortraitGroup, error) {
	result, err := s.repo.ArkPortraitGroupsByIDs(ids)
	return result, mapArkStoreError(err)
}

func (s *arkStore) ArkPortraitUserGroupForUser(userID, id string) (*model.ArkPortraitGroup, error) {
	result, err := s.repo.ArkPortraitUserGroupForUser(userID, id)
	return result, mapArkStoreError(err)
}

func (s *arkStore) SaveArkPortraitGroup(group *model.ArkPortraitGroup) error {
	return mapArkStoreError(s.repo.SaveArkPortraitGroup(group))
}

func (s *arkStore) DeleteArkPortraitGroupCascade(id string) error {
	return mapArkStoreError(s.repo.DeleteArkPortraitGroupCascade(id))
}

func (s *arkStore) ArkPortraitGroupGranted(groupID string, userID string) (bool, error) {
	result, err := s.repo.ArkPortraitGroupGranted(groupID, userID)
	return result, mapArkStoreError(err)
}

func (s *arkStore) ArkPortraitGrantedGroupIDs(userID string, groupIDs []string) (map[string]bool, error) {
	result, err := s.repo.ArkPortraitGrantedGroupIDs(userID, groupIDs)
	return result, mapArkStoreError(err)
}

func (s *arkStore) ArkPortraitGroupGrantUsers(groupIDs []string) (map[string][]string, error) {
	result, err := s.repo.ArkPortraitGroupGrantUsers(groupIDs)
	return result, mapArkStoreError(err)
}

func (s *arkStore) ReplaceArkPortraitGroupGrants(groupID string, grantAll bool, userIDs []string, actorID string) error {
	return mapArkStoreError(s.repo.ReplaceArkPortraitGroupGrants(groupID, grantAll, userIDs, actorID))
}

func (s *arkStore) AdminArkPortraitGroups(filter ark.AdminArkPortraitGroupFilter) ([]model.ArkPortraitGroup, int64, error) {
	result, count, err := s.repo.AdminArkPortraitGroups(repository.AdminArkPortraitGroupFilter{
		Kind:    filter.Kind,
		Scope:   filter.Scope,
		Expiry:  filter.Expiry,
		Keyword: filter.Keyword,
		Now:     filter.Now,
		Limit:   filter.Limit,
		Offset:  filter.Offset,
	})
	return result, count, mapArkStoreError(err)
}

func (s *arkStore) ArkPortraitGroupStats(now time.Time) (ark.ArkPortraitGroupStats, error) {
	stats, err := s.repo.ArkPortraitGroupStats(now)
	if err != nil {
		return ark.ArkPortraitGroupStats{}, mapArkStoreError(err)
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
	result, err := s.repo.ArkPortraitAssetStatusCounts(groupIDs)
	return result, mapArkStoreError(err)
}

func (s *arkStore) CreateArkPortraitAsset(asset *model.ArkPortraitAsset) error {
	return mapArkStoreError(s.repo.CreateArkPortraitAsset(asset))
}

func (s *arkStore) SaveArkPortraitAsset(asset *model.ArkPortraitAsset) error {
	return mapArkStoreError(s.repo.SaveArkPortraitAsset(asset))
}

func (s *arkStore) ArkPortraitAsset(id string) (*model.ArkPortraitAsset, error) {
	result, err := s.repo.ArkPortraitAsset(id)
	return result, mapArkStoreError(err)
}

func (s *arkStore) ArkPortraitAssetsForGroups(groupIDs []string, statuses []string) ([]model.ArkPortraitAsset, error) {
	result, err := s.repo.ArkPortraitAssetsForGroups(groupIDs, statuses)
	return result, mapArkStoreError(err)
}

func (s *arkStore) CountArkPortraitGroupAssets(groupID string) (int64, error) {
	result, err := s.repo.CountArkPortraitGroupAssets(groupID)
	return result, mapArkStoreError(err)
}

func (s *arkStore) DeleteArkPortraitAsset(id string) error {
	return mapArkStoreError(s.repo.DeleteArkPortraitAsset(id))
}

func (s *arkStore) ArkPortraitSubmissionForLibraryAsset(userID string, libraryAssetID string) (*model.ArkPortraitAsset, error) {
	result, err := s.repo.ArkPortraitSubmissionForLibraryAsset(userID, libraryAssetID)
	return result, mapArkStoreError(err)
}

func (s *arkStore) SetArkPortraitAssetLibraryAsset(id string, libraryAssetID string) error {
	return mapArkStoreError(s.repo.SetArkPortraitAssetLibraryAsset(id, libraryAssetID))
}

func (s *arkStore) ProcessingArkPortraitAssets(limit int) ([]model.ArkPortraitAsset, error) {
	result, err := s.repo.ProcessingArkPortraitAssets(limit)
	return result, mapArkStoreError(err)
}

func (s *arkStore) TouchArkPortraitAsset(id string) error {
	return mapArkStoreError(s.repo.TouchArkPortraitAsset(id))
}

func (s *arkStore) ArkPortraitReviewQueue(status string, limit int, offset int) ([]model.ArkPortraitAsset, int64, error) {
	result, count, err := s.repo.ArkPortraitReviewQueue(status, limit, offset)
	return result, count, mapArkStoreError(err)
}

func (s *arkStore) CountArkPortraitAssetsByStatus(status string) (int64, error) {
	result, err := s.repo.CountArkPortraitAssetsByStatus(status)
	return result, mapArkStoreError(err)
}

func (s *arkStore) ArkPortraitAssetsByIDs(ids []string) ([]model.ArkPortraitAsset, error) {
	result, err := s.repo.ArkPortraitAssetsByIDs(ids)
	return result, mapArkStoreError(err)
}

func (s *arkStore) ArkPortraitAssetAccessRows(arkAssetIDs []string) ([]ark.ArkPortraitAssetAccess, error) {
	rows, err := s.repo.ArkPortraitAssetAccessRows(arkAssetIDs)
	if err != nil {
		return nil, mapArkStoreError(err)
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
	result, err := s.repo.ArkPortraitSessionByState(state)
	return result, mapArkStoreError(err)
}

func (s *arkStore) ArkPortraitSessionForUser(userID, id string) (*model.ArkPortraitSession, error) {
	result, err := s.repo.ArkPortraitSessionForUser(userID, id)
	return result, mapArkStoreError(err)
}

func (s *arkStore) CountRecentArkPortraitSessions(userID string, since time.Time) (int64, error) {
	result, err := s.repo.CountRecentArkPortraitSessions(userID, since)
	return result, mapArkStoreError(err)
}

func (s *arkStore) CreateArkPortraitSessionWithReservation(session *model.ArkPortraitSession, order *model.BillingOrder) error {
	return mapArkStoreError(s.repo.CreateArkPortraitSessionWithReservation(session, order))
}

func (s *arkStore) CountActiveArkPortraitUserSessions(userID string, now time.Time) (int64, error) {
	result, err := s.repo.CountActiveArkPortraitUserSessions(userID, now)
	return result, mapArkStoreError(err)
}

func (s *arkStore) ExpiredPendingArkPortraitSessions(now time.Time, limit int) ([]model.ArkPortraitSession, error) {
	result, err := s.repo.ExpiredPendingArkPortraitSessions(now, limit)
	return result, mapArkStoreError(err)
}

func (s *arkStore) FinishArkPortraitSession(id, status, resultCode, message, refundNote string) (bool, error) {
	result, err := s.repo.FinishArkPortraitSession(id, status, resultCode, message, refundNote)
	return result, mapArkStoreError(err)
}

func (s *arkStore) PendingArkPortraitSessions(userID string, scope string, now time.Time, limit int) ([]model.ArkPortraitSession, error) {
	result, err := s.repo.PendingArkPortraitSessions(userID, scope, now, limit)
	return result, mapArkStoreError(err)
}

func (s *arkStore) CompleteArkPortraitSession(sessionID string, group *model.ArkPortraitGroup, settleNote string) (*model.ArkPortraitGroup, error) {
	registered, err := s.repo.CompleteArkPortraitSession(sessionID, group, settleNote)
	return registered, mapArkStoreError(err)
}

func (s *arkStore) SetArkPortraitSessionToken(id string, cipher string) error {
	return mapArkStoreError(s.repo.SetArkPortraitSessionToken(id, cipher))
}

func (s *arkStore) ReserveBillingOrder(order *model.BillingOrder) error {
	return mapArkStoreError(s.repo.ReserveBillingOrder(order))
}

func (s *arkStore) RefundArkGroupBillingOrder(orderID string, note string) error {
	return mapArkStoreError(s.repo.RefundArkGroupBillingOrder(orderID, note))
}

func (s *arkStore) StaleArkGroupBillingOrders(before time.Time, limit int) ([]model.BillingOrder, error) {
	result, err := s.repo.StaleArkGroupBillingOrders(before, limit)
	return result, mapArkStoreError(err)
}

func (s *arkStore) BillingOrdersByIDs(ids []string) (map[string]model.BillingOrder, error) {
	result, err := s.repo.BillingOrdersByIDs(ids)
	return result, mapArkStoreError(err)
}

func (s *arkStore) AssetForUser(userID string, id string) (*model.Asset, error) {
	result, err := s.repo.AssetForUser(userID, id)
	return result, mapArkStoreError(err)
}

func (s *arkStore) AssetsForUserIDs(userID string, ids []string) ([]model.Asset, error) {
	result, err := s.repo.AssetsForUserIDs(userID, ids)
	return result, mapArkStoreError(err)
}

func (s *arkStore) AssetRefsByIDPrefix(prefix string) ([]model.Asset, error) {
	result, err := s.repo.AssetRefsByIDPrefix(prefix)
	return result, mapArkStoreError(err)
}

func (s *arkStore) UpsertAsset(asset *model.Asset) error {
	return mapArkStoreError(s.repo.UpsertAsset(asset))
}

func (s *arkStore) UpdateUserAssetPayload(userID string, assetID string, mutate func(asset *model.Asset, payload map[string]any) (bool, error)) (bool, error) {
	result, err := s.repo.UpdateUserAssetPayload(userID, assetID, mutate)
	return result, mapArkStoreError(err)
}

func (s *arkStore) ResourceForUser(userID string, id string) (*model.Resource, error) {
	result, err := s.repo.ResourceForUser(userID, id)
	return result, mapArkStoreError(err)
}

func (s *arkStore) ResourcesByIDs(resourceIDs []string) ([]model.Resource, error) {
	result, err := s.repo.ResourcesByIDs(resourceIDs)
	return result, mapArkStoreError(err)
}

func (s *arkStore) UserStorageUsage(userID string) (ark.UserStorageUsage, error) {
	usage, err := s.repo.UserStorageUsage(userID)
	if err != nil {
		return ark.UserStorageUsage{}, mapArkStoreError(err)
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
	result, err := s.repo.ArkPrivateAssetBinding(resourceID, projectName)
	return result, mapArkStoreError(err)
}

func (s *arkStore) CreateArkPrivateAssetBinding(binding *model.ArkPrivateAssetBinding) (bool, error) {
	result, err := s.repo.CreateArkPrivateAssetBinding(binding)
	return result, mapArkStoreError(err)
}

func (s *arkStore) SaveArkPrivateAssetBinding(binding *model.ArkPrivateAssetBinding) error {
	return mapArkStoreError(s.repo.SaveArkPrivateAssetBinding(binding))
}

func (s *arkStore) UsersByIDs(ids []string) (map[string]model.User, error) {
	result, err := s.repo.UsersByIDs(ids)
	return result, mapArkStoreError(err)
}
