package resource

import (
	"errors"
	"fmt"
	"io"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

// existingUploadResult handles both the initial lookup and a concurrent-create
// winner through the same idempotency and ready-state rules.
func existingUploadResult(existing *model.Resource, kind, mimeType string, size int64) (*model.Resource, bool, error) {
	if existing.Status != model.ResourceStatusReady {
		return nil, false, UploadInProgress()
	}
	if err := validateResourceUploadIdentity(existing, kind, mimeType, size); err != nil {
		return nil, false, err
	}
	return existing, false, nil
}

// prepareResourceWrite freezes the origin and object identity before creation.
func (s *Service) prepareResourceWrite(req WriteRequest) (*model.Resource, error) {
	now := time.Now()
	var setting storage.Settings
	var storageSettingID string
	var useOSS bool
	var err error
	if !req.ForceLocal {
		setting, storageSettingID, useOSS, err = s.ActiveResourceOSSSetting(req.UserID)
		if err != nil {
			return nil, err
		}
	}
	provider := "local"
	objectKey := localObjectKey(req.UserID, req.Kind, req.FileName, req.MimeType, now)
	resource := model.Resource{ID: kernel.NewID(), UserID: req.UserID, Kind: req.Kind, Status: model.ResourceStatusPending, Provider: provider, ObjectKey: objectKey, MimeType: req.MimeType, Size: req.Size, Width: req.Width, Height: req.Height, DurationMs: req.DurationMs, UploadKey: req.UploadKey, IngestMode: assets.UploadIngestMode(req.UploadKey), CreatedAt: now, UpdatedAt: now}
	if useOSS {
		provider = setting.Provider
		objectKey = ossObjectKey(setting, req.UserID, req.Kind, req.FileName, req.MimeType, now)
		resource.Provider = provider
		resource.Endpoint = setting.Endpoint
		resource.Bucket = setting.Bucket
		resource.StorageSettingID = storageSettingID
		resource.ObjectKey = objectKey
	}
	return &resource, nil
}

// completeResourceWrite retains pending -> object write -> ready/accounting order.
func (s *Service) completeResourceWrite(userID string, resource *model.Resource, fileName string, body io.Reader, writeObject func(*model.Resource, string, io.Reader) (string, error), reservationID string) (*model.Resource, bool, error) {
	etag, err := writeObject(resource, fileName, body)
	resource.UpdatedAt = time.Now()
	if err != nil {
		err = &ObjectWriteError{Provider: resource.Provider, err: err}
		resource.Status = model.ResourceStatusFailed
		resource.Error = err.Error()
		if saveErr := s.repo.SaveResource(resource); saveErr != nil {
			return nil, true, errors.Join(err, fmt.Errorf("记录资源失败状态失败：%w", saveErr))
		}
		return nil, true, err
	}
	resource.Status = model.ResourceStatusReady
	resource.ETag = etag
	if err := s.repo.SaveReady(resource, reservationID); err != nil {
		return nil, true, s.cleanupUncommittedResource(userID, resource, err)
	}
	s.deps.Activity(userID, "resource", 1)
	s.deps.StartPlayback(resource)
	return resource, true, nil
}

// cleanupUncommittedResource removes the object before its pending row. If object
// removal fails, the failed row remains so that the resource is still tracked.
func (s *Service) cleanupUncommittedResource(userID string, resource *model.Resource, err error) error {
	cleanupErr := s.DeleteStoredResourceObject(userID, resource)
	if cleanupErr == nil {
		if deleteErr := s.repo.DeleteResource(userID, resource.ID); deleteErr != nil {
			return errors.Join(err, fmt.Errorf("清理资源记录失败：%w", deleteErr))
		}
		return fmt.Errorf("保存资源就绪状态失败：%w", err)
	}

	resource.Status = model.ResourceStatusFailed
	resource.Error = fmt.Sprintf("保存资源就绪状态失败，物理对象清理失败：%v", cleanupErr)
	statusErr := s.repo.SaveResource(resource)
	if statusErr != nil {
		return errors.Join(err, cleanupErr, fmt.Errorf("记录资源失败状态失败：%w", statusErr))
	}
	return errors.Join(err, fmt.Errorf("清理已上传资源对象失败：%w", cleanupErr))
}
