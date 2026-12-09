package app

import (
	"errors"
	"gorm.io/gorm"
	"sync"
	"testing"
	"time"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
)

// All pending operations use the host's original lock and map. No state is copied.
type storageTestStorageSharedState struct {
	sync.Locker
	host storageTestStoragePendingHost
}
type storageTestStoragePendingHost interface {
	PendingStorageBytes(string) int64
	AddPendingStorageBytes(string, int64)
	DecreasePendingStorageBytes(string, int64)
}

func (s *storageTestStorageSharedState) PendingStorageBytes(id string) int64 {
	return s.host.PendingStorageBytes(id)
}
func (s *storageTestStorageSharedState) AddPendingStorageBytes(id string, n int64) {
	s.host.AddPendingStorageBytes(id, n)
}
func (s *storageTestStorageSharedState) DecreasePendingStorageBytes(id string, n int64) {
	s.host.DecreasePendingStorageBytes(id, n)
}

type storageTestStorageRuntimePolicy struct{ svc *Service }

func (p storageTestStorageRuntimePolicy) StoragePolicy() (storage.Policy, error) {
	value, err := p.svc.Platform().RuntimePolicy()
	if err != nil {
		return storage.Policy{}, err
	}
	return storage.Policy{ResourceUploadMB: value.Resource.ResourceUploadMB, GeneratedFileMB: value.Resource.GeneratedFileMB, DailyUploadMB: value.Resource.DailyUploadMB, StoredFileGB: value.Resource.StoredFileGB,
		Runtime: storage.RuntimePolicy{TransferTimeout: time.Duration(value.Storage.TransferTimeoutSeconds) * time.Second, AccessURLTTL: time.Duration(value.Storage.AccessURLTTLSeconds) * time.Second, ProviderAccessURLTTL: time.Duration(value.Storage.ProviderAccessURLTTLSeconds) * time.Second, MaxBufferedUploadSize: value.Storage.NonSeekableBufferMB * 1024 * 1024, ErrorBodyLimit: value.Storage.ErrorBodyKB * 1024}}, nil
}

type storageTestStorageMappedError struct {
	cause  error
	target error
}

func (e *storageTestStorageMappedError) Error() string        { return e.cause.Error() }
func (e *storageTestStorageMappedError) Unwrap() error        { return e.cause }
func (e *storageTestStorageMappedError) Is(target error) bool { return target == e.target }
func storageTestMapStorageError(err error) error {
	for _, pair := range [][2]error{
		{gorm.ErrRecordNotFound, storage.ErrNotFound},
		{repository.ErrStorageGrantNotFound, storage.ErrStorageGrantNotFound},
		{repository.ErrUploadSessionLimit, storage.ErrUploadSessionLimit},
		{repository.ErrUploadStorageLimit, storage.ErrUploadStorageLimit},
		{repository.ErrDailyUploadLimitExceeded, storage.ErrDailyUploadLimitExceeded},
		{repository.ErrUploadReservationExpired, storage.ErrUploadReservationExpired},
	} {
		if errors.Is(err, pair[0]) {
			return &storageTestStorageMappedError{cause: err, target: pair[1]}
		}
	}
	return err
}

type storageTestStorageStore struct{ *repository.Repository }

var _ storage.QuotaStore = (*storageTestStorageStore)(nil)
var _ storage.GrantStore = (*storageTestStorageStore)(nil)
var _ storage.UploadStore = (*storageTestStorageStore)(nil)
var _ storage.LocationStore = (*storageTestStorageStore)(nil)
var _ storage.SharedQuotaState = (*storageTestStorageSharedState)(nil)

func (s *storageTestStorageStore) UserStorageState(id string) (*storage.AccountStorageState, error) {
	v, e := s.Repository.UserStorageState(id)
	if e != nil || v == nil {
		return nil, e
	}
	return &storage.AccountStorageState{OverLimitSince: v.OverLimitSince}, nil
}
func (s *storageTestStorageStore) MarkStorageOverLimit(id string, now time.Time) (*storage.AccountStorageState, error) {
	v, e := s.Repository.MarkUserStorageOverLimit(id, now)
	if e != nil || v == nil {
		return nil, e
	}
	return &storage.AccountStorageState{OverLimitSince: v.OverLimitSince}, nil
}
func (s *storageTestStorageStore) ClearStorageOverLimit(id string, now time.Time) error {
	return s.Repository.ClearUserStorageOverLimit(id, now)
}
func (s *storageTestStorageStore) RevokeUserStorageGrant(id, actor, reason string, now time.Time) (*model.UserStorageGrant, error) {
	v, e := s.Repository.RevokeUserStorageGrant(id, actor, reason, now)
	return v, storageTestMapStorageError(e)
}
func (s *storageTestStorageStore) StorageLocation(id string) (*model.StorageLocation, error) {
	v, e := s.Repository.StorageLocation(id)
	return v, storageTestMapStorageError(e)
}
func (s *storageTestStorageStore) StorageLocationByDigest(scope, owner, provider, digest string) (*model.StorageLocation, error) {
	v, e := s.Repository.StorageLocationByDigest(scope, owner, provider, digest)
	return v, storageTestMapStorageError(e)
}
func (s *storageTestStorageStore) ReserveDailyUpload(id, day string, n, limit int64) error {
	return storageTestMapStorageError(s.Repository.ReserveDailyUpload(id, day, n, limit))
}
func (s *storageTestStorageStore) ReserveUploadSession(row *model.UploadReservation, daily, stored int64, max int) error {
	return storageTestMapStorageError(s.Repository.ReserveUploadSession(row, daily, stored, max))
}
func (s *storageTestStorageStore) SaveResourceWithinStorageLimit(row *model.Resource, stored, daily int64, reservation string) error {
	return storageTestMapStorageError(s.Repository.SaveResourceWithinStorageLimit(row, stored, daily, reservation))
}

func newStorageTestRuntime(repo *repository.Repository, svc *Service) (*storage.Application, error) {
	if repo == nil || svc == nil || svc.Platform() == nil {
		return nil, storage.ErrUnavailable
	}
	lock := svc.ResourceStorageLocker()
	if storage.NilPort(lock) {
		return nil, storage.ErrUnavailable
	}
	store := &storageTestStorageStore{Repository: repo}
	return storage.NewApplication(storage.ApplicationDeps{Quota: store, Grants: store, Uploads: store, Locations: store,
		Policy: storageTestStorageRuntimePolicy{svc: svc}, Shared: &storageTestStorageSharedState{Locker: lock, host: svc}, Settings: svc, Audit: channeladmin.New(repo, channeladmin.Deps{}), Admin: svc})
}

func injectStorageTestRuntime(t *testing.T, svc *Service) {
	t.Helper()
	injectSettingsMigrationTestRuntime(t, svc)
	runtime, err := newStorageTestRuntime(svc.repo, svc)
	if err != nil {
		t.Fatal(err)
	}
	svc.StorageApplication = runtime
}

// Test-only aliases for deleted storage adapters.
type ossSettingValue = storage.Settings
type ossProviderCredentials = storage.Credentials
type ossObjectStream = storage.ObjectStream

var putOSSObject = storage.PutOSSObject
var classifyStorageError = storage.ClassifyError
var getOSSObjectRange = storage.GetOSSObjectRange
var getAliyunOSSObjectRange = storage.GetAliyunOSSObjectRange
var signedOSSObjectURL = storage.SignedOSSObjectURL
var signedOriginObjectURL = storage.SignedOriginObjectURL
var signedAliyunOSSObjectURL = storage.SignedAliyunOSSObjectURL
var putCOSObject = storage.PutCOSObject
var putQiniuObject = storage.PutQiniuObject
var getCOSObjectRange = storage.GetCOSObjectRange
var getQiniuObjectRange = storage.GetQiniuObjectRange
var signedCOSObjectURL = storage.SignedCOSObjectURL
var signedQiniuObjectURL = storage.SignedQiniuObjectURL
var signedQiniuS3ObjectURL = storage.SignedQiniuS3ObjectURL
var qiniuS3Region = storage.QiniuS3Region
var qiniuRegion = storage.QiniuRegion
var newCOSClient = storage.NewCOSClient
var cosBucketBaseURL = storage.CosBucketBaseURL
var ossCDNBaseURL = storage.OssCDNBaseURL
var ossCDNObjectURL = storage.OssCDNObjectURL
var newOSSRequest = storage.NewOSSRequest
var ossBucketBaseURL = storage.OssBucketBaseURL
var escapeObjectKey = storage.EscapeObjectKey
var deleteAliyunOSSObject = storage.DeleteAliyunOSSObject
var deleteTencentCOSObject = storage.DeleteTencentCOSObject
var deleteQiniuObject = storage.DeleteQiniuObject
var validateStorageEndpoint = storage.ValidateStorageEndpoint
var validateTOSLocation = storage.ValidateVolcengineTOSLocation
var tosRegionFromEndpoint = storage.VolcengineTOSRegionFromEndpoint
var standardAWSS3Endpoint = storage.StandardAWSS3Endpoint
var publicHTTPSStorageEndpoint = storage.PublicHTTPSStorageEndpoint
var newS3Client = storage.NewS3Client
var putS3Object = storage.PutS3Object
var getS3ObjectRange = storage.GetS3ObjectRange
var signedS3ObjectURL = storage.SignedS3ObjectURL
var deleteS3Object = storage.DeleteS3Object
var cloneOSSProviderCredentials = storage.CloneCredentials
var normalizeOSSSetting = storage.NormalizeSettings

// Late-bound by resource offload fixtures through Dependencies.PutObjectContext.
var putOSSObjectContext = storage.PutOSSObjectContext
