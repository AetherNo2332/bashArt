package bootstrap

import (
	"context"
	"time"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/task"
)

func prepareStep14ChannelDomain(repo *repository.Repository, svc *Host) error {
	runtime, err := newStep14ChannelRuntime(repo, svc.PluginApplication, svc.ModelRuntime, channeladmin.Deps{
		EncryptSecret: svc.EncryptSettingSecret, DecryptSecret: svc.DecryptSettingSecret,
		RuntimePolicy: svc.Platform().RuntimePolicy,
		StorageUsage: func(userID string, now time.Time, observe bool) (*channeladmin.StorageUsage, error) {
			usage, err := svc.StorageApplication.ComputeAccountStorageStatus(userID, now, observe)
			if err != nil {
				return nil, err
			}
			return &channeladmin.StorageUsage{UsedBytes: usage.UsedBytes, TotalBytes: usage.TotalBytes, BaseBytes: usage.BaseBytes, PurchasedBytes: usage.PurchasedBytes, NextExpiresAt: usage.NextExpiresAt, OverLimit: usage.OverLimit, OverLimitSince: usage.OverLimitSince, ReadOnlyAt: usage.ReadOnlyAt, ReadOnly: usage.ReadOnly}, nil
		}, SanitizeTaskNote: task.UserFacingError,
	}, step14ChannelPorts{
		RunModelTest: func(ctx context.Context, req channeladmin.ModelTestRequest) error {
			return step16RunAdminModelTest(svc, ctx, req)
		},
		FetchCatalog: func(ctx context.Context, req channeladmin.CatalogHTTPRequest) ([]byte, error) {
			return step14FetchChannelCatalog(svc.GenerationEngine(), ctx, req)
		},
	})
	if err != nil {
		return err
	}
	svc.ChannelRuntime = runtime
	return nil
}
