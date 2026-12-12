package bootstrap

import (
	"context"
	"yingce/backend/internal/ark"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

// prepareArkPrivateAssetReferences keeps the runtime method so the generation
// preparation port stays wired; the Ark owner owns the sync rule and order.
func (s *generationRuntime) prepareArkPrivateAssetReferences(ctx context.Context, userID string, input *generation.Input) error {
	var assets ark.AssetEnsurer
	if s != nil && s.svc != nil {
		assets = s.svc.ArkRuntime
	}
	return ark.ReferencePreparation{
		Assets: assets,
		Setting: func() (*model.SystemSetting, ark.Setting, error) {
			if s == nil || s.svc == nil {
				return nil, ark.Setting{}, generation.ErrExecutionUnavailable
			}
			return s.svc.ReadArkPrivateAssetSetting()
		},
		Resource: func(userID, resourceID string) (*model.Resource, error) {
			if s == nil || s.svc == nil {
				return nil, generation.ErrExecutionUnavailable
			}
			return s.svc.Resource(userID, resourceID)
		},
		Progress: func(taskID, label string) {
			if s == nil || s.svc == nil {
				return
			}
			_ = s.svc.HostRepository().UpdateTaskProgress(taskID, label, 0)
		},
		Ready: func() bool { return s != nil && s.ready() },
	}.Prepare(ctx, userID, input)
}
