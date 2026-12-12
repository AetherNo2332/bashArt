package bootstrap

// Test-only persistence adapter. Production Ark instances are composed in cmd.
import (
	"errors"
	"gorm.io/gorm"
	"io"
	"testing"
	"time"
	"yingce/backend/internal/ark"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/repository"
)

func injectArkTestRuntime(t *testing.T, s *Host) {
	t.Helper()
	injectStep16SecretTestRuntime(t, s)
	runtime, err := ark.NewChecked(&arkTestStore{repo: s.repo}, arkTestHost(s))
	if err != nil {
		t.Fatal(err)
	}
	s.ArkRuntime = runtime
}

func arkTestHost(s *Host) *ark.Host {
	return &ark.Host{
		FeatureEnabled: s.Platform().FeatureEnabled,
		EncryptSecret:  s.EncryptSettingSecret,
		DecryptSecret:  s.DecryptSettingSecret,
		RequireAdmin:   s.RequireAdmin,
		AppendAdminAudit: func(actor *model.User, action, targetType, targetID, summary string, metadata any) error {
			return s.appendAdminAudit(actor, action, targetType, targetID, summary, metadata)
		},
		NormalizePage:  normalizeAdminPage,
		NewID:          newID,
		NewRandomToken: randomToken,
		LockStorage:    s.StorageReservations().Lock,
		UnlockStorage:  s.StorageReservations().Unlock,
		Resource:       s.Resource,
		ResourceURL:    s.ProviderResourceURL,
		OpenResource: func(userID, id string) (*model.Resource, io.ReadCloser, error) {
			return s.OpenResource(userID, id)
		},
		ImageDimensions:           imageDimensions,
		ResourceFileURL:           resourceFileURL,
		NormalizeResourceProvider: normalizedResourceProvider,
		PrepareResourceDelivery: func(userID string, resource *model.Resource, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
			return s.prepareResourceDelivery(userID, resource, options, rangeHeader)
		},
		ValidateAssetQuota: func(usage ark.UserStorageUsage, deltaBytes int64) error {
			policy, err := s.Platform().RuntimePolicy()
			if err != nil {
				return err
			}
			return validateStructuredStorageQuotaWithPolicy(repository.UserStorageUsage{
				AssetCount:   usage.AssetCount,
				AssetBytes:   usage.AssetBytes,
				CanvasCount:  usage.CanvasCount,
				CanvasBytes:  usage.CanvasBytes,
				TaskCount:    usage.TaskCount,
				TaskBytes:    usage.TaskBytes,
				APICallCount: usage.APICallCount,
			}, "asset", true, deltaBytes, policy.Resource)
		},
		StoreFetchedResource: func(userID string, existing *model.Resource, uploadKey *string, fileName string, data []byte, width, height int, durationMs int64) (*model.Resource, error) {
			return s.storeFetchedResource(userID, existing, uploadKey, fileName, data, width, height, durationMs)
		},
		ResourceForUploadKey: func(userID string, uploadKey *string) (*model.Resource, error) {
			return s.resourceForUploadKey(userID, uploadKey)
		},
		NormalizeUploadKey:    normalizedResourceUploadKey,
		ValidatePublicBaseURL: payment.ValidatePublicBaseURL,
	}
}

type arkTestStore struct {
	repo *repository.Repository
}

var _ ark.Store = (*arkTestStore)(nil)

type arkTestNotFoundError struct{ cause error }

func (e *arkTestNotFoundError) Error() string        { return e.cause.Error() }
func (e *arkTestNotFoundError) Unwrap() error        { return e.cause }
func (e *arkTestNotFoundError) Is(target error) bool { return target == ark.ErrNotFound }

type arkTestRecordMissing struct{ error }

func (e *arkTestRecordMissing) Unwrap() error { return e.error }

func TestArkTestErrorMappingPreservesOriginalChain(t *testing.T) {
	original := &arkTestRecordMissing{error: gorm.ErrRecordNotFound}
	mapped := mapArkTestError(original)
	if mapped.Error() != original.Error() || errors.Unwrap(mapped) != original {
		t.Fatalf("mapping changed original message or direct cause: %v", mapped)
	}
	if !errors.Is(mapped, ark.ErrNotFound) || !errors.Is(mapped, gorm.ErrRecordNotFound) || !errors.Is(mapped, original) {
		t.Fatalf("mapping lost domain or original identity: %v", mapped)
	}
	var target *arkTestRecordMissing
	if !errors.As(mapped, &target) || target != original {
		t.Fatalf("mapping lost typed original cause: %v", mapped)
	}
	unrelated := errors.New("storage unavailable")
	if mapArkTestError(unrelated) != unrelated || mapArkTestError(nil) != nil {
		t.Fatal("mapping changed an unrelated error or nil")
	}
}

// mapArkTestError 把仓库哨兵转换成 ark 的域哨兵；其余错误保持原样。
func mapArkTestError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return &arkTestNotFoundError{cause: err}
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

func (s *arkTestStore) SystemSetting(key string) (*model.SystemSetting, error) {
	result, err := s.repo.SystemSetting(key)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) SaveSystemSetting(setting *model.SystemSetting) error {
	return mapArkTestError(s.repo.SaveSystemSetting(setting))
}

func (s *arkTestStore) ArkPortraitUserGroups(userID string) ([]model.ArkPortraitGroup, error) {
	result, err := s.repo.ArkPortraitUserGroups(userID)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) ArkPortraitGrantedGroups(userID string) ([]model.ArkPortraitGroup, error) {
	result, err := s.repo.ArkPortraitGrantedGroups(userID)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) CountArkPortraitUserGroups(userID string, kind string) (int64, error) {
	result, err := s.repo.CountArkPortraitUserGroups(userID, kind)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) ArkPortraitGroup(id string) (*model.ArkPortraitGroup, error) {
	result, err := s.repo.ArkPortraitGroup(id)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) ArkPortraitGroupsByIDs(ids []string) (map[string]model.ArkPortraitGroup, error) {
	result, err := s.repo.ArkPortraitGroupsByIDs(ids)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) ArkPortraitUserGroupForUser(userID, id string) (*model.ArkPortraitGroup, error) {
	result, err := s.repo.ArkPortraitUserGroupForUser(userID, id)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) SaveArkPortraitGroup(group *model.ArkPortraitGroup) error {
	return mapArkTestError(s.repo.SaveArkPortraitGroup(group))
}

func (s *arkTestStore) DeleteArkPortraitGroupCascade(id string) error {
	return mapArkTestError(s.repo.DeleteArkPortraitGroupCascade(id))
}

func (s *arkTestStore) ArkPortraitGroupGranted(groupID string, userID string) (bool, error) {
	result, err := s.repo.ArkPortraitGroupGranted(groupID, userID)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) ArkPortraitGrantedGroupIDs(userID string, groupIDs []string) (map[string]bool, error) {
	result, err := s.repo.ArkPortraitGrantedGroupIDs(userID, groupIDs)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) ArkPortraitGroupGrantUsers(groupIDs []string) (map[string][]string, error) {
	result, err := s.repo.ArkPortraitGroupGrantUsers(groupIDs)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) ReplaceArkPortraitGroupGrants(groupID string, grantAll bool, userIDs []string, actorID string) error {
	return mapArkTestError(s.repo.ReplaceArkPortraitGroupGrants(groupID, grantAll, userIDs, actorID))
}

func (s *arkTestStore) AdminArkPortraitGroups(filter ark.AdminArkPortraitGroupFilter) ([]model.ArkPortraitGroup, int64, error) {
	result, count, err := s.repo.AdminArkPortraitGroups(repository.AdminArkPortraitGroupFilter{
		Kind:    filter.Kind,
		Scope:   filter.Scope,
		Expiry:  filter.Expiry,
		Keyword: filter.Keyword,
		Now:     filter.Now,
		Limit:   filter.Limit,
		Offset:  filter.Offset,
	})
	return result, count, mapArkTestError(err)
}

func (s *arkTestStore) ArkPortraitGroupStats(now time.Time) (ark.ArkPortraitGroupStats, error) {
	stats, err := s.repo.ArkPortraitGroupStats(now)
	if err != nil {
		return ark.ArkPortraitGroupStats{}, mapArkTestError(err)
	}
	return ark.ArkPortraitGroupStats{
		Real:     stats.Real,
		Virtual:  stats.Virtual,
		IP:       stats.IP,
		Expiring: stats.Expiring,
		Expired:  stats.Expired,
	}, nil
}

func (s *arkTestStore) CreateArkPortraitGroupWithCharge(group *model.ArkPortraitGroup, settleNote string) (*model.ArkPortraitGroup, error) {
	registered, err := s.repo.CreateArkPortraitGroupWithCharge(group, settleNote)
	return registered, mapArkTestError(err)
}

func (s *arkTestStore) ArkPortraitAssetStatusCounts(groupIDs []string) (map[string]map[string]int64, error) {
	result, err := s.repo.ArkPortraitAssetStatusCounts(groupIDs)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) CreateArkPortraitAsset(asset *model.ArkPortraitAsset) error {
	return mapArkTestError(s.repo.CreateArkPortraitAsset(asset))
}

func (s *arkTestStore) SaveArkPortraitAsset(asset *model.ArkPortraitAsset) error {
	return mapArkTestError(s.repo.SaveArkPortraitAsset(asset))
}

func (s *arkTestStore) ArkPortraitAsset(id string) (*model.ArkPortraitAsset, error) {
	result, err := s.repo.ArkPortraitAsset(id)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) ArkPortraitAssetsForGroups(groupIDs []string, statuses []string) ([]model.ArkPortraitAsset, error) {
	result, err := s.repo.ArkPortraitAssetsForGroups(groupIDs, statuses)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) CountArkPortraitGroupAssets(groupID string) (int64, error) {
	result, err := s.repo.CountArkPortraitGroupAssets(groupID)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) DeleteArkPortraitAsset(id string) error {
	return mapArkTestError(s.repo.DeleteArkPortraitAsset(id))
}

func (s *arkTestStore) ArkPortraitSubmissionForLibraryAsset(userID string, libraryAssetID string) (*model.ArkPortraitAsset, error) {
	result, err := s.repo.ArkPortraitSubmissionForLibraryAsset(userID, libraryAssetID)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) SetArkPortraitAssetLibraryAsset(id string, libraryAssetID string) error {
	return mapArkTestError(s.repo.SetArkPortraitAssetLibraryAsset(id, libraryAssetID))
}

func (s *arkTestStore) ProcessingArkPortraitAssets(limit int) ([]model.ArkPortraitAsset, error) {
	result, err := s.repo.ProcessingArkPortraitAssets(limit)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) TouchArkPortraitAsset(id string) error {
	return mapArkTestError(s.repo.TouchArkPortraitAsset(id))
}

func (s *arkTestStore) ArkPortraitReviewQueue(status string, limit int, offset int) ([]model.ArkPortraitAsset, int64, error) {
	result, count, err := s.repo.ArkPortraitReviewQueue(status, limit, offset)
	return result, count, mapArkTestError(err)
}

func (s *arkTestStore) CountArkPortraitAssetsByStatus(status string) (int64, error) {
	result, err := s.repo.CountArkPortraitAssetsByStatus(status)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) ArkPortraitAssetsByIDs(ids []string) ([]model.ArkPortraitAsset, error) {
	result, err := s.repo.ArkPortraitAssetsByIDs(ids)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) ArkPortraitAssetAccessRows(arkAssetIDs []string) ([]ark.ArkPortraitAssetAccess, error) {
	rows, err := s.repo.ArkPortraitAssetAccessRows(arkAssetIDs)
	if err != nil {
		return nil, mapArkTestError(err)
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

func (s *arkTestStore) ArkPortraitSessionByState(state string) (*model.ArkPortraitSession, error) {
	result, err := s.repo.ArkPortraitSessionByState(state)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) ArkPortraitSessionForUser(userID, id string) (*model.ArkPortraitSession, error) {
	result, err := s.repo.ArkPortraitSessionForUser(userID, id)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) CountRecentArkPortraitSessions(userID string, since time.Time) (int64, error) {
	result, err := s.repo.CountRecentArkPortraitSessions(userID, since)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) CreateArkPortraitSessionWithReservation(session *model.ArkPortraitSession, order *model.BillingOrder) error {
	return mapArkTestError(s.repo.CreateArkPortraitSessionWithReservation(session, order))
}

func (s *arkTestStore) CountActiveArkPortraitUserSessions(userID string, now time.Time) (int64, error) {
	result, err := s.repo.CountActiveArkPortraitUserSessions(userID, now)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) ExpiredPendingArkPortraitSessions(now time.Time, limit int) ([]model.ArkPortraitSession, error) {
	result, err := s.repo.ExpiredPendingArkPortraitSessions(now, limit)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) FinishArkPortraitSession(id, status, resultCode, message, refundNote string) (bool, error) {
	result, err := s.repo.FinishArkPortraitSession(id, status, resultCode, message, refundNote)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) PendingArkPortraitSessions(userID string, scope string, now time.Time, limit int) ([]model.ArkPortraitSession, error) {
	result, err := s.repo.PendingArkPortraitSessions(userID, scope, now, limit)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) CompleteArkPortraitSession(sessionID string, group *model.ArkPortraitGroup, settleNote string) (*model.ArkPortraitGroup, error) {
	registered, err := s.repo.CompleteArkPortraitSession(sessionID, group, settleNote)
	return registered, mapArkTestError(err)
}

func (s *arkTestStore) SetArkPortraitSessionToken(id string, cipher string) error {
	return mapArkTestError(s.repo.SetArkPortraitSessionToken(id, cipher))
}

func (s *arkTestStore) ReserveBillingOrder(order *model.BillingOrder) error {
	return mapArkTestError(s.repo.ReserveBillingOrder(order))
}

func (s *arkTestStore) RefundArkGroupBillingOrder(orderID string, note string) error {
	return mapArkTestError(s.repo.RefundArkGroupBillingOrder(orderID, note))
}

func (s *arkTestStore) StaleArkGroupBillingOrders(before time.Time, limit int) ([]model.BillingOrder, error) {
	result, err := s.repo.StaleArkGroupBillingOrders(before, limit)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) BillingOrdersByIDs(ids []string) (map[string]model.BillingOrder, error) {
	result, err := s.repo.BillingOrdersByIDs(ids)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) AssetForUser(userID string, id string) (*model.Asset, error) {
	result, err := s.repo.AssetForUser(userID, id)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) AssetsForUserIDs(userID string, ids []string) ([]model.Asset, error) {
	result, err := s.repo.AssetsForUserIDs(userID, ids)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) AssetRefsByIDPrefix(prefix string) ([]model.Asset, error) {
	result, err := s.repo.AssetRefsByIDPrefix(prefix)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) UpsertAsset(asset *model.Asset) error {
	return mapArkTestError(s.repo.UpsertAsset(asset))
}

func (s *arkTestStore) UpdateUserAssetPayload(userID string, assetID string, mutate func(asset *model.Asset, payload map[string]any) (bool, error)) (bool, error) {
	result, err := s.repo.UpdateUserAssetPayload(userID, assetID, mutate)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) ResourceForUser(userID string, id string) (*model.Resource, error) {
	result, err := s.repo.ResourceForUser(userID, id)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) ResourcesByIDs(resourceIDs []string) ([]model.Resource, error) {
	result, err := s.repo.ResourcesByIDs(resourceIDs)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) UserStorageUsage(userID string) (ark.UserStorageUsage, error) {
	usage, err := s.repo.UserStorageUsage(userID)
	if err != nil {
		return ark.UserStorageUsage{}, mapArkTestError(err)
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

func (s *arkTestStore) ArkPrivateAssetBinding(resourceID string, projectName string) (*model.ArkPrivateAssetBinding, error) {
	result, err := s.repo.ArkPrivateAssetBinding(resourceID, projectName)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) CreateArkPrivateAssetBinding(binding *model.ArkPrivateAssetBinding) (bool, error) {
	result, err := s.repo.CreateArkPrivateAssetBinding(binding)
	return result, mapArkTestError(err)
}

func (s *arkTestStore) SaveArkPrivateAssetBinding(binding *model.ArkPrivateAssetBinding) error {
	return mapArkTestError(s.repo.SaveArkPrivateAssetBinding(binding))
}

func (s *arkTestStore) UsersByIDs(ids []string) (map[string]model.User, error) {
	result, err := s.repo.UsersByIDs(ids)
	return result, mapArkTestError(err)
}
