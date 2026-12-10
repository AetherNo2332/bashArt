package storage

import (
	"errors"
	"fmt"
	"log"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// 上传额度在写文件或 OSS 前原子预留，避免并发请求同时通过日限额检查。
func (s *Application) ReserveUserUploadQuota(userID string, size int64) (string, error) {
	if err := s.ready(); err != nil {
		return "", err
	}
	policy, err := s.deps.Policy.StoragePolicy()
	if err != nil {
		return "", err
	}
	storedLimit, err := s.StoredFileLimit(userID, policy.StoredFileGB)
	if err != nil {
		return "", err
	}
	return s.ReserveUserStoredFileQuota(userID, size, kernel.Megabytes(policy.ResourceUploadMB), kernel.Megabytes(policy.DailyUploadMB), storedLimit, fmt.Sprintf("单个上传文件必须小于 %dMB", policy.ResourceUploadMB))
}

// 分片和普通上传使用相同的单文件上限。
func (s *Application) ReserveChunkedUploadQuota(userID string, size int64) (string, error) {
	return s.ReserveUserUploadQuota(userID, size)
}

func (s *Application) ReserveChunkUploadSession(userID, id string, size int64, expires time.Time, maxSessions int) error {
	if err := s.ready(); err != nil {
		return err
	}
	policy, err := s.deps.Policy.StoragePolicy()
	if err != nil {
		return err
	}
	if size <= 0 || size >= kernel.Megabytes(policy.ResourceUploadMB) {
		return kernel.BadAuthRequest(fmt.Sprintf("单个上传文件必须小于 %dMB", policy.ResourceUploadMB))
	}
	if !expires.After(time.Now()) || maxSessions <= 0 {
		return kernel.BadAuthRequest("上传会话参数无效")
	}
	storedLimit, err := s.StoredFileLimit(userID, policy.StoredFileGB)
	if err != nil {
		return err
	}
	err = s.deps.Uploads.ReserveUploadSession(&model.UploadReservation{ID: id, UserID: userID, Size: size, Day: time.Now().UTC().Format("2006-01-02"), ExpiresAt: expires}, kernel.Megabytes(policy.DailyUploadMB), storedLimit, maxSessions)
	return UploadReservationError(err)
}

func (s *Application) ReleaseChunkUploadSession(userID, id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.deps.Uploads.ReleaseUploadSession(userID, id)
}

func UploadReservationError(err error) error {
	if errors.Is(err, ErrUploadSessionLimit) {
		return kernel.NewAppError(429, err.Error())
	}
	if errors.Is(err, ErrUploadStorageLimit) {
		return kernel.StorageCapacityExceeded("账号文件容量不足，请清理素材或购买存储空间")
	}
	if errors.Is(err, ErrDailyUploadLimitExceeded) {
		return kernel.QuotaExceeded(err.Error())
	}
	if errors.Is(err, ErrUploadReservationExpired) {
		return kernel.BadAuthRequest(err.Error())
	}
	return err
}

func (s *Application) SaveResourceWithinStorageLimit(resource *model.Resource, reservationID string) error {
	if err := s.ready(); err != nil {
		return err
	}
	policy, err := s.deps.Policy.StoragePolicy()
	if err != nil {
		return err
	}
	if resource == nil {
		return kernel.BadAuthRequest("资源不能为空")
	}
	storedLimit, err := s.StoredFileLimit(resource.UserID, policy.StoredFileGB)
	if err != nil {
		return err
	}
	return UploadReservationError(s.deps.Uploads.SaveResourceWithinStorageLimit(resource, storedLimit, kernel.Megabytes(policy.DailyUploadMB), reservationID))
}

func (s *Application) ReserveGeneratedResourceQuota(userID string, size int64) (string, error) {
	if err := s.ready(); err != nil {
		return "", err
	}
	policy, err := s.deps.Policy.StoragePolicy()
	if err != nil {
		return "", err
	}
	storedLimit, err := s.StoredFileLimit(userID, policy.StoredFileGB)
	if err != nil {
		return "", err
	}
	return s.ReserveUserStoredFileQuota(userID, size, kernel.Megabytes(policy.GeneratedFileMB)+1, kernel.Megabytes(policy.DailyUploadMB), storedLimit, fmt.Sprintf("单个生成文件不能超过 %dMB", policy.GeneratedFileMB))
}

// 失败资源的记录已经计入账号存储用量；重试只重新预留当日上传额度，避免重复计算存储容量。
func (s *Application) ReserveRetryUploadQuota(userID string, size int64) (string, error) {
	if err := s.ready(); err != nil {
		return "", err
	}
	policy, err := s.deps.Policy.StoragePolicy()
	if err != nil {
		return "", err
	}
	if size <= 0 {
		return "", kernel.BadAuthRequest("上传文件不能为空")
	}
	if size >= kernel.Megabytes(policy.ResourceUploadMB) {
		return "", kernel.BadAuthRequest(fmt.Sprintf("单个上传文件必须小于 %dMB", policy.ResourceUploadMB))
	}
	day := time.Now().UTC().Format("2006-01-02")
	s.deps.Shared.Lock()
	defer s.deps.Shared.Unlock()
	if err := s.deps.Uploads.ReserveDailyUpload(userID, day, size, kernel.Megabytes(policy.DailyUploadMB)); err != nil {
		if errors.Is(err, ErrDailyUploadLimitExceeded) {
			return "", kernel.QuotaExceeded(fmt.Sprintf("每个账号 UTC 自然日上传总量必须小于 %s", FormatStorageLimit(kernel.Megabytes(policy.DailyUploadMB))))
		}
		return "", err
	}
	return day, nil
}

func (s *Application) ReserveUserStoredFileQuota(userID string, size int64, exclusiveSingleFileLimit int64, dailyLimit int64, storedLimit int64, singleFileMessage string) (string, error) {
	if err := s.ready(); err != nil {
		return "", err
	}
	if size <= 0 {
		return "", kernel.BadAuthRequest("上传文件不能为空")
	}
	if size >= exclusiveSingleFileLimit {
		return "", kernel.BadAuthRequest(singleFileMessage)
	}
	day := time.Now().UTC().Format("2006-01-02")
	s.deps.Shared.Lock()
	defer s.deps.Shared.Unlock()
	storedBytes, err := s.deps.Uploads.UserStoredFileBytes(userID)
	if err != nil {
		return "", err
	}
	if storedBytes+s.deps.Shared.PendingStorageBytes(userID)+size >= storedLimit {
		return "", kernel.StorageCapacityExceeded(fmt.Sprintf("账号资源和会话附件已达到 %s 上限，请清理素材或购买存储空间", FormatStorageLimit(storedLimit)))
	}
	s.deps.Shared.AddPendingStorageBytes(userID, size)
	if err := s.deps.Uploads.ReserveDailyUpload(userID, day, size, dailyLimit); err != nil {
		s.decreasePendingStorage(userID, size)
		if errors.Is(err, ErrDailyUploadLimitExceeded) {
			return "", kernel.QuotaExceeded(fmt.Sprintf("每个账号 UTC 自然日上传总量必须小于 %s", FormatStorageLimit(dailyLimit)))
		}
		return "", err
	}
	return day, nil
}

func FormatStorageLimit(value int64) string {
	if value%(1<<30) == 0 {
		return fmt.Sprintf("%dGB", value>>30)
	}
	return fmt.Sprintf("%dMB", value>>20)
}

func (s *Application) ReleaseUserUploadQuota(userID string, day string, size int64) {
	if err := s.ready(); err != nil {
		log.Printf("storage quota unavailable: %v", err)
		return
	}
	if day == "" || size <= 0 {
		return
	}
	s.deps.Shared.Lock()
	defer s.deps.Shared.Unlock()
	s.decreasePendingStorage(userID, size)
	if err := s.deps.Uploads.ReleaseDailyUpload(userID, day, size); err != nil {
		log.Printf("release upload quota failed: user=%s day=%s size=%d error=%v", userID, day, size, err)
	}
}

func (s *Application) ReleaseRetryUploadQuota(userID string, day string, size int64) {
	if err := s.ready(); err != nil {
		log.Printf("storage quota unavailable: %v", err)
		return
	}
	if day == "" || size <= 0 {
		return
	}
	s.deps.Shared.Lock()
	defer s.deps.Shared.Unlock()
	if err := s.deps.Uploads.ReleaseDailyUpload(userID, day, size); err != nil {
		log.Printf("release retry upload quota failed: user=%s day=%s size=%d error=%v", userID, day, size, err)
	}
}

func (s *Application) CommitUserUploadQuota(userID string, size int64) {
	if err := s.ready(); err != nil {
		log.Printf("storage quota unavailable: %v", err)
		return
	}
	if size <= 0 {
		return
	}
	s.deps.Shared.Lock()
	defer s.deps.Shared.Unlock()
	s.decreasePendingStorage(userID, size)
}

func (s *Application) decreasePendingStorage(userID string, size int64) {
	s.deps.Shared.DecreasePendingStorageBytes(userID, size)
}

// ResourceSaveLimits returns accounting facts for a transaction-scoped resource
// store. The caller commits through its own bound store, never the root store.
type ResourceSaveLimits struct {
	StoredLimit int64
	DailyLimit  int64
}

func (s *Application) ResourceSaveLimits(userID string) (ResourceSaveLimits, error) {
	if err := s.ready(); err != nil {
		return ResourceSaveLimits{}, err
	}
	policy, err := s.deps.Policy.StoragePolicy()
	if err != nil {
		return ResourceSaveLimits{}, err
	}
	stored, err := s.StoredFileLimit(userID, policy.StoredFileGB)
	if err != nil {
		return ResourceSaveLimits{}, err
	}
	return ResourceSaveLimits{StoredLimit: stored, DailyLimit: kernel.Megabytes(policy.DailyUploadMB)}, nil
}
