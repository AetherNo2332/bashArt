package main

import (
	"time"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/task"
)

func prepareStep14ChannelDomain(repo *repository.Repository, svc *service.Service) error {
	runtime, err := newStep14ChannelRuntime(repo, svc, svc.ModelRuntime, channeladmin.Deps{
		EncryptSecret: svc.EncryptSettingSecret, DecryptSecret: svc.DecryptSettingSecret,
		RuntimePolicy: svc.Platform().RuntimePolicy,
		StorageUsage: func(userID string, now time.Time, observe bool) (*channeladmin.StorageUsage, error) {
			usage, err := svc.StorageApplication.ComputeAccountStorageStatus(userID, now, observe)
			if err != nil {
				return nil, err
			}
			return &channeladmin.StorageUsage{UsedBytes: usage.UsedBytes, TotalBytes: usage.TotalBytes, BaseBytes: usage.BaseBytes, PurchasedBytes: usage.PurchasedBytes, NextExpiresAt: usage.NextExpiresAt, OverLimit: usage.OverLimit, OverLimitSince: usage.OverLimitSince, ReadOnlyAt: usage.ReadOnlyAt, ReadOnly: usage.ReadOnly}, nil
		}, SanitizeTaskNote: task.UserFacingError,
	})
	if err != nil {
		return err
	}
	svc.ChannelRuntime = runtime
	return nil
}
