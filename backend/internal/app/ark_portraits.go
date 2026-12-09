package app

// 方舟素材库的 app 门面：业务实现已迁到 internal/ark，这里只保留 service 包与
// handler 依赖的转发入口，并把进程级能力注入 ark.Host。

import (
	"context"
	"errors"
	"io"
	"time"

	"yingce/backend/internal/ark"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const (
	arkGroupKindReal    = ark.GroupKindReal
	arkGroupKindVirtual = ark.GroupKindVirtual
	arkGroupKindIP      = ark.GroupKindIP

	arkGroupScopePlatform = ark.GroupScopePlatform

	arkGroupSourceCreated = ark.GroupSourceCreated

	arkPortraitSessionPending   = ark.PortraitSessionPending
	arkPortraitSessionVerified  = ark.PortraitSessionVerified
	arkPortraitSessionFailed    = ark.PortraitSessionFailed
	arkPortraitSessionExpired   = ark.PortraitSessionExpired
	arkPortraitSessionCancelled = ark.PortraitSessionCancelled

	arkPortraitAssetPendingReview = ark.PortraitAssetPendingReview
	arkPortraitAssetProcessing    = ark.PortraitAssetProcessing
	arkPortraitAssetActive        = ark.PortraitAssetActive
)

// configuredArkStore 是组合根注入的持久化适配器。启动后只读，进程内单例；
// 未注入时退回仓库适配以保证既有调用方（含测试）仍可运行。
var configuredArkStore ark.Store

// ConfigureArkStore 注入方舟素材库的持久化适配器，组合根应在处理请求前调用。
func (s *Service) ConfigureArkStore(store ark.Store) {
	configuredArkStore = store
}

func (s *Service) arkService() *ark.Service {
	return ark.New(s.arkStore(), s.arkHost())
}

func (s *Service) arkStore() ark.Store {
	if configuredArkStore != nil {
		return configuredArkStore
	}
	return repositoryArkStore{Repository: s.repo}
}

func (s *Service) arkHost() *ark.Host {
	return &ark.Host{
		FeatureEnabled: s.Platform().FeatureEnabled,
		EncryptSecret:  s.encryptSettingSecret,
		DecryptSecret:  s.decryptSettingSecret,
		RequireAdmin:   s.RequireAdmin,
		AppendAdminAudit: func(actor *model.User, action, targetType, targetID, summary string, metadata any) error {
			return s.appendAdminAudit(actor, action, targetType, targetID, summary, metadata)
		},
		NormalizePage:  normalizeAdminPage,
		NewID:          newID,
		NewRandomToken: randomToken,
		LockStorage:    s.storageMu.Lock,
		UnlockStorage:  s.storageMu.Unlock,
		Resource:       s.Resource,
		ResourceURL:    s.providerResourceURL,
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
		ValidatePublicBaseURL: validatePaymentPublicBaseURL,
	}
}

func (s *Service) ArkPortraitOverview(ctx context.Context, actor *model.User) (*ark.ArkPortraitOverview, error) {
	return s.arkService().ArkPortraitOverview(ctx, actor)
}

func (s *Service) validateArkPortraitReferences(userID string, input *generation.Input) error {
	return s.arkService().ValidateArkPortraitReferences(userID, input)
}

// repositoryArkStore 是未注入适配器时的过渡实现：嵌入仓库并只覆盖 DTO 与
// 错误哨兵不一致的方法。组合根调用 ConfigureArkStore 后不再使用。
type repositoryArkStore struct {
	*repository.Repository
}

var _ ark.Store = repositoryArkStore{}

func mapRepositoryArkError(err error) error {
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

func (s repositoryArkStore) AdminArkPortraitGroups(filter ark.AdminArkPortraitGroupFilter) ([]model.ArkPortraitGroup, int64, error) {
	return s.Repository.AdminArkPortraitGroups(repository.AdminArkPortraitGroupFilter{
		Kind:    filter.Kind,
		Scope:   filter.Scope,
		Expiry:  filter.Expiry,
		Keyword: filter.Keyword,
		Now:     filter.Now,
		Limit:   filter.Limit,
		Offset:  filter.Offset,
	})
}

func (s repositoryArkStore) ArkPortraitGroupStats(now time.Time) (ark.ArkPortraitGroupStats, error) {
	stats, err := s.Repository.ArkPortraitGroupStats(now)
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

func (s repositoryArkStore) ArkPortraitAssetAccessRows(arkAssetIDs []string) ([]ark.ArkPortraitAssetAccess, error) {
	rows, err := s.Repository.ArkPortraitAssetAccessRows(arkAssetIDs)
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

func (s repositoryArkStore) UserStorageUsage(userID string) (ark.UserStorageUsage, error) {
	usage, err := s.Repository.UserStorageUsage(userID)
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

func (s repositoryArkStore) ReserveBillingOrder(order *model.BillingOrder) error {
	return mapRepositoryArkError(s.Repository.ReserveBillingOrder(order))
}

func (s repositoryArkStore) CreateArkPortraitSessionWithReservation(session *model.ArkPortraitSession, order *model.BillingOrder) error {
	return mapRepositoryArkError(s.Repository.CreateArkPortraitSessionWithReservation(session, order))
}

func (s repositoryArkStore) CreateArkPortraitGroupWithCharge(group *model.ArkPortraitGroup, settleNote string) (*model.ArkPortraitGroup, error) {
	registered, err := s.Repository.CreateArkPortraitGroupWithCharge(group, settleNote)
	return registered, mapRepositoryArkError(err)
}

func (s repositoryArkStore) CompleteArkPortraitSession(sessionID string, group *model.ArkPortraitGroup, settleNote string) (*model.ArkPortraitGroup, error) {
	registered, err := s.Repository.CompleteArkPortraitSession(sessionID, group, settleNote)
	return registered, mapRepositoryArkError(err)
}
