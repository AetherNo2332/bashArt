package app

import (
	"errors"
	"fmt"
	"sync"
	"time"
	"yingce/backend/internal/storage"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

// ResourceStorageLocker shares the existing quota lock with injected domains.
func (s *Service) ResourceStorageLocker() sync.Locker {
	if s == nil {
		return nil
	}
	return &s.storageMu
}

// ResourceForUser 是 Provider worker 读取资源时必须经过的 service 层归属校验。
func (s *Service) ResourceForUser(actor *model.User, id string) (*model.Resource, error) {
	if actor == nil || actor.ID == "" {
		return nil, errors.New("用户身份无效")
	}
	return s.repo.ResourceForUser(actor.ID, id)
}

// providerResourceURL 只能接收已经完成用户归属和 ready 状态校验的资源，
// 并为上游签发短时地址；它不是绕过权限校验的通用资源 URL 生成器。
// expiresAt 为零值时使用后台「厂商访问地址有效期」（默认 4 小时），非零时只能进一步缩短。
func (s *Service) providerResourceURL(resource *model.Resource, expiresAt time.Time) (string, error) {
	access, err := s.ResolveResourceAccess(resource, assets.AccessOptions{Purpose: assets.PurposeProvider, ExpiresAt: expiresAt})
	if err != nil {
		return "", err
	}
	return access.URL, nil
}

// ProviderResourceURL signs an already authorized resource for upstream use.
func (s *Service) ProviderResourceURL(resource *model.Resource, expiresAt time.Time) (string, error) {
	if s == nil {
		return "", WrapAppError(503, "资源访问服务不可用", nil)
	}
	return s.providerResourceURL(resource, expiresAt)
}

// Callers hold ResourceStorageLocker for the entire quota transaction.
func (s *Service) PendingStorageBytes(userID string) int64 { return s.pendingStorage[userID] }
func (s *Service) AddPendingStorageBytes(userID string, size int64) {
	if s.pendingStorage == nil {
		s.pendingStorage = make(map[string]int64)
	}
	s.pendingStorage[userID] += size
}
func (s *Service) DecreasePendingStorageBytes(userID string, size int64) {
	remaining := s.pendingStorage[userID] - size
	if remaining > 0 {
		s.pendingStorage[userID] = remaining
	} else {
		delete(s.pendingStorage, userID)
	}
}

func (s *Service) ResourceWorkerID() string { return s.workerID }

func providerResponseTooLargeError(limit int64) error {
	return fmt.Errorf("上游响应超过 %s 限制", storage.FormatStorageLimit(limit))
}
