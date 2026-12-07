package app

// 方舟素材库的 app 门面：业务实现已迁到 internal/ark，这里只保留 service 包与
// handler 依赖的转发入口，并把进程级能力注入 ark.Host。

import (
	"context"
	"io"

	"yingce/backend/internal/ark"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

const (
	arkGroupKindReal    = ark.GroupKindReal
	arkGroupKindVirtual = ark.GroupKindVirtual
	arkGroupKindIP      = ark.GroupKindIP

	arkGroupScopeUser     = ark.GroupScopeUser
	arkGroupScopePlatform = ark.GroupScopePlatform

	arkGroupSourceLiveness = ark.GroupSourceLiveness
	arkGroupSourceCreated  = ark.GroupSourceCreated
	arkGroupSourceManual   = ark.GroupSourceManual

	arkPortraitSessionPending   = ark.PortraitSessionPending
	arkPortraitSessionVerified  = ark.PortraitSessionVerified
	arkPortraitSessionFailed    = ark.PortraitSessionFailed
	arkPortraitSessionExpired   = ark.PortraitSessionExpired
	arkPortraitSessionCancelled = ark.PortraitSessionCancelled

	arkPortraitAssetPendingReview = ark.PortraitAssetPendingReview
	arkPortraitAssetRejected      = ark.PortraitAssetRejected
	arkPortraitAssetProcessing    = ark.PortraitAssetProcessing
	arkPortraitAssetActive        = ark.PortraitAssetActive
	arkPortraitAssetFailed        = ark.PortraitAssetFailed
)

func arkOwnLibraryAssetID(assetID string) string { return ark.OwnLibraryAssetID(assetID) }

func arkSharedLibraryAssetID(assetID string, userID string) string {
	return ark.SharedLibraryAssetID(assetID, userID)
}

func arkPortraitH5Language(lang string) string { return ark.H5Language(lang) }

func arkPortraitH5Link(raw, lang string) (string, error) { return ark.H5Link(raw, lang) }

func (s *Service) arkService() *ark.Service {
	return ark.New(s.repo, s.arkHost())
}

func (s *Service) arkHost() *ark.Host {
	return &ark.Host{
		FeatureEnabled: s.FeatureEnabled,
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
		ValidateAssetQuota: func(usage repository.UserStorageUsage, deltaBytes int64, policy platform.RuntimeResourcePolicy) error {
			return validateStructuredStorageQuotaWithPolicy(usage, "asset", true, deltaBytes, policy)
		},
		StoreFetchedResource: func(userID string, existing *model.Resource, uploadKey *string, fileName string, data []byte, width, height int, durationMs int64) (*model.Resource, error) {
			return s.storeFetchedResource(userID, existing, uploadKey, fileName, data, width, height, durationMs)
		},
		ResourceForUploadKey: func(userID string, uploadKey *string) (*model.Resource, error) {
			return s.resourceForUploadKey(userID, uploadKey)
		},
		RuntimePolicy: func() (platform.RuntimePolicySetting, error) {
			return s.RuntimePolicy()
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
