package handler

import (
	"io"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

type ResourceUploadPort interface {
	CurrentUserReader
	ReserveChunkUploadSession(string, string, int64, time.Time, int) error
	ReleaseChunkUploadSession(string, string) error
	UploadReservedResourceFile(string, string, string, int64, string, int, int, int64, io.ReadSeeker, ...string) (*model.Resource, error)
}
type ResourceContentPort interface {
	Resource(string, string) (*model.Resource, error)
	OpenResourceRange(string, string, string) (*assets.ResourceStream, error)
}
type ResourceLinkPort interface {
	VerifySessionResourceAccess(string, string, string, assets.AccessOptions) error
}
type ResourceFilePort interface {
	CurrentUserReader
	ResourceContentPort
	ResourceLinkPort
	PrepareResourceDelivery(string, string, assets.AccessOptions, string) (*assets.ResourceDelivery, error)
}
type StorageGrantPort interface {
	CurrentUserReader
	UserStorageGrants(*model.User) ([]model.UserStorageGrant, error)
	AdminUserStorage(*model.User, string) (*storage.AdminUserStorage, error)
	AdminGrantUserStorage(*model.User, string, storage.AdminStorageGrantRequest) (*model.UserStorageGrant, error)
	AdminRevokeUserStorageGrant(*model.User, string, storage.RevokeStorageGrantRequest) (*model.UserStorageGrant, error)
}
type StorageGuardPort interface {
	CurrentUserReader
	RequireStorageWritable(string) error
}
type ResourcePorts struct {
	Uploads ResourceUploadPort
	Files   ResourceFilePort
	Grants  StorageGrantPort
	Guard   StorageGuardPort
}
