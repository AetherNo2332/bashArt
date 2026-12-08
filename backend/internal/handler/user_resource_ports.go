package handler

import (
	"context"
	"mime/multipart"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type ResourceAccessBatchPort interface {
	CurrentUserReader
	ResourceAccessBatch(string, []service.ResourceAccessRequest, ...string) ([]service.ResourceAccessResult, error)
}

type UserOSSSettingsPort interface {
	CurrentUserReader
	UserOSSSetting(*model.User) (*service.PublicOSSSetting, error)
	UpdateUserOSSSetting(*model.User, service.OSSSettingRequest) (*service.PublicOSSSetting, error)
	TestUserOSSSetting(*model.User, service.OSSSettingRequest) (*service.OSSConnectionTestResult, error)
}

type UserResourceReadPort interface {
	CurrentUserReader
	Resources(string, int) ([]model.Resource, error)
	AccountFileStorageUsage(string) (*service.AccountFileStorageUsage, error)
}

type UserResourceImportPort interface {
	CurrentUserReader
	RuntimePolicyReader
	SyncResourceToArkPrivateAsset(context.Context, *model.User, string) (*service.ArkPrivateAssetSyncResult, error)
	UploadResource(string, *multipart.FileHeader, string, int, int, int64, ...string) (*model.Resource, error)
	ImportResourceURL(string, string, string, int, int, int64, ...string) (*model.Resource, error)
}

type UserResourceDeliveryPort interface {
	CurrentUserReader
	Resource(string, string) (*model.Resource, error)
	PreparePublicResourceDelivery(string, string, string, service.ResourceAccessOptions, string) (*service.ResourceDelivery, error)
}
