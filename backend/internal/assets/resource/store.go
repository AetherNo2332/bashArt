// 资源写入：上传、URL 导入、生成结果落盘与失败重试。
//
// 写入先落对象存储再登记 Resource 行；对象存储失败时明确报错，不静默降级到本地盘。

package resource

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/gabriel-vasile/mimetype"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

func (s *Service) UploadResource(userID string, header *multipart.FileHeader, kind string, width int, height int, durationMs int64, uploadIdentity ...string) (*model.Resource, error) {
	return s.uploadResource(userID, header, kind, width, height, durationMs, false, uploadIdentity...)
}

// uploadLocalResource keeps small system-owned assets on the server even when
// the uploader or platform has enabled object storage. The resource still uses
// the normal database record and persistent data directory lifecycle.
func (s *Service) UploadLocalResource(userID string, header *multipart.FileHeader, kind string, width int, height int, durationMs int64, uploadIdentity ...string) (*model.Resource, error) {
	return s.uploadResource(userID, header, kind, width, height, durationMs, true, uploadIdentity...)
}

func (s *Service) uploadResource(userID string, header *multipart.FileHeader, kind string, width int, height int, durationMs int64, forceLocal bool, uploadIdentity ...string) (*model.Resource, error) {
	if header == nil {
		return nil, kernel.BadAuthRequest("请选择要上传的文件")
	}
	uploadKey := assets.NormalizedUploadKey(uploadIdentity)
	existing, err := s.resourceForUploadKey(userID, uploadKey)
	if err != nil {
		return nil, err
	}
	if existing != nil && existing.Status == model.ResourceStatusPending {
		return nil, UploadInProgress()
	}
	file, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()

	mimeType, err := DetectUploadedMimeType(file)
	if err != nil {
		return nil, err
	}
	if !(forceLocal && (kind == "live2d" || kind == "agent-avatar-bundle")) {
		kind = assets.UploadedResourceKind(mimeType)
	}
	if existing != nil {
		return s.RetryStoredResource(userID, existing, kind, mimeType, header.Size, file)
	}
	day, err := s.deps.Quota.ReserveUpload(userID, header.Size)
	if err != nil {
		return nil, err
	}
	resource, stored, err := s.storeResource(userID, kind, header.Filename, mimeType, header.Size, width, height, durationMs, file, uploadKey, forceLocal)
	if err != nil {
		s.deps.Quota.ReleaseUpload(userID, day, header.Size)
	} else if stored {
		s.deps.Quota.CommitUpload(userID, header.Size)
	} else {
		s.deps.Quota.ReleaseUpload(userID, day, header.Size)
	}
	return resource, err
}

// UploadResourceFile 接收已完整落盘的本地文件（分片上传合并后调用）。
// 它与 UploadResource 共享资源幂等、媒体探测、配额和持久化语义。
func (s *Service) UploadResourceFile(userID string, fileName string, size int64, kind string, width int, height int, durationMs int64, file io.ReadSeeker, uploadIdentity ...string) (*model.Resource, error) {
	return s.UploadResourceFileWithReservation(userID, "", fileName, size, kind, width, height, durationMs, file, assets.NormalizedUploadKey(uploadIdentity))
}

func (s *Service) UploadReservedResourceFile(userID, reservationID, fileName string, size int64, kind string, width, height int, durationMs int64, file io.ReadSeeker, uploadIdentity ...string) (*model.Resource, error) {
	if reservationID == "" {
		return nil, kernel.BadAuthRequest("上传会话不存在")
	}
	defer func() {
		if err := s.deps.Quota.ReleaseChunkUploadSession(userID, reservationID); err != nil {
			log.Printf("release upload session failed: %v", err)
		}
	}()
	return s.UploadResourceFileWithReservation(userID, reservationID, fileName, size, kind, width, height, durationMs, file, assets.NormalizedUploadKey(uploadIdentity))
}

func (s *Service) UploadResourceFileWithReservation(userID, reservationID, fileName string, size int64, kind string, width int, height int, durationMs int64, file io.ReadSeeker, uploadKey *string) (*model.Resource, error) {
	if file == nil || size <= 0 {
		return nil, kernel.BadAuthRequest("请选择要上传的文件")
	}
	existing, err := s.resourceForUploadKey(userID, uploadKey)
	if err != nil {
		return nil, err
	}
	if existing != nil && existing.Status == model.ResourceStatusPending {
		return nil, UploadInProgress()
	}
	mimeType, err := DetectUploadedMimeType(file)
	if err != nil {
		return nil, err
	}
	kind = assets.UploadedResourceKind(mimeType)
	if existing != nil {
		if reservationID != "" {
			if err := s.deps.Quota.ReleaseChunkUploadSession(userID, reservationID); err != nil {
				return nil, err
			}
		}
		return s.RetryStoredResource(userID, existing, kind, mimeType, size, file)
	}
	if reservationID != "" {
		resource, _, err := s.storeResource(userID, kind, fileName, mimeType, size, width, height, durationMs, file, uploadKey, false, reservationID)
		return resource, err
	}
	day, err := s.deps.Quota.ReserveUpload(userID, size)
	if err != nil {
		return nil, err
	}
	resource, stored, err := s.storeResource(userID, kind, fileName, mimeType, size, width, height, durationMs, file, uploadKey, false)
	if err != nil {
		s.deps.Quota.ReleaseUpload(userID, day, size)
	} else if stored {
		s.deps.Quota.CommitUpload(userID, size)
	} else {
		s.deps.Quota.ReleaseUpload(userID, day, size)
	}
	return resource, err
}

func DetectUploadedMimeType(file io.ReadSeeker) (string, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	detected, err := mimetype.DetectReader(file)
	_, seekErr := file.Seek(0, io.SeekStart)
	if err != nil || seekErr != nil {
		return "", errors.Join(err, seekErr)
	}
	return strings.TrimSpace(strings.Split(detected.String(), ";")[0]), nil
}

func (s *Service) ImportResourceURL(userID string, rawURL string, kind string, width int, height int, durationMs int64, uploadIdentity ...string) (*model.Resource, error) {
	uploadKey := assets.NormalizedUploadKey(uploadIdentity)
	existing, err := s.resourceForUploadKey(userID, uploadKey)
	if err != nil {
		return nil, err
	}
	if existing != nil && existing.Status == model.ResourceStatusPending {
		return nil, UploadInProgress()
	}
	policy, err := s.deps.Policy.ResourcePolicy()
	if err != nil {
		return nil, err
	}
	payload, err := DownloadRemoteResource(rawURL, kernel.Megabytes(policy.ResourceUploadMB))
	if err != nil {
		return nil, err
	}
	return s.storeFetchedResource(userID, existing, uploadKey, payload.FileName, payload.Data, width, height, durationMs)
}

// storeFetchedResource 保存服务端已取得的字节（远程导入、姿势库选用），
// 与普通上传共用媒体探测、上传幂等键和每日上传额度。
func (s *Service) storeFetchedResource(userID string, existing *model.Resource, uploadKey *string, fileName string, data []byte, width int, height int, durationMs int64) (*model.Resource, error) {
	mimeType, err := DetectUploadedMimeType(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	kind := assets.UploadedResourceKind(mimeType)
	if kind == "image" && (width <= 0 || height <= 0) {
		if decodedWidth, decodedHeight := assets.ImageDimensions(data); decodedWidth > 0 && decodedHeight > 0 {
			width = decodedWidth
			height = decodedHeight
		}
	}
	size := int64(len(data))
	if existing != nil {
		return s.RetryStoredResource(userID, existing, kind, mimeType, size, bytes.NewReader(data))
	}
	day, err := s.deps.Quota.ReserveUpload(userID, size)
	if err != nil {
		return nil, err
	}
	resource, stored, err := s.storeResource(userID, kind, fileName, mimeType, size, width, height, durationMs, bytes.NewReader(data), uploadKey, false)
	if err != nil {
		s.deps.Quota.ReleaseUpload(userID, day, size)
	} else if stored {
		s.deps.Quota.CommitUpload(userID, size)
	} else {
		s.deps.Quota.ReleaseUpload(userID, day, size)
	}
	return resource, err
}

func (s *Service) resourceForUploadKey(userID string, uploadKey *string) (*model.Resource, error) {
	if uploadKey == nil {
		return nil, nil
	}
	resource, err := s.repo.ResourceByUploadKey(userID, *uploadKey)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return resource, err
}

// UploadInProgress preserves the retryable conflict for an admitted upload still in progress.
func UploadInProgress() *kernel.AppError {
	err := kernel.NewAppError(http.StatusConflict, "相同素材正在上传，请稍后重试")
	err.Retryable = true
	return err
}

func (s *Service) OpenResource(userID string, id string) (*model.Resource, io.ReadCloser, error) {
	stream, err := s.OpenResourceRange(userID, id, "")
	if err != nil {
		return nil, nil, err
	}
	return stream.Resource, stream.Body, nil
}

func (s *Service) OpenResourceRange(userID string, id string, rangeHeader string) (*ResourceStream, error) {
	resource, err := s.repo.ResourceForUser(userID, id)
	if err != nil {
		return nil, err
	}
	return s.OpenStoredResourceRange(userID, resource, rangeHeader)
}

func (s *Service) OpenStoredResourceRange(userID string, resource *model.Resource, rangeHeader string) (*ResourceStream, error) {
	if err := s.available(); err != nil {
		return nil, err
	}
	if resource == nil {
		return nil, kernel.BadAuthRequest("资源不存在")
	}
	if resource.Status != model.ResourceStatusReady {
		return nil, kernel.BadAuthRequest("资源尚未上传完成")
	}
	if resource.Provider == "local" {
		body, err := os.Open(filepath.Join(s.dataDir, "resources", filepath.FromSlash(resource.ObjectKey)))
		if err != nil {
			return nil, err
		}
		return &ResourceStream{Resource: resource, Body: body, StatusCode: http.StatusOK, ContentLength: resource.Size, AcceptRanges: "bytes"}, nil
	}
	setting, err := s.OSSSettingForResource(userID, resource)
	if err != nil {
		return nil, err
	}
	if setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return nil, errors.New("对象存储访问密钥不可用")
	}
	setting.Provider = kernel.FirstNonEmpty(resource.Provider, setting.Provider)
	setting.Endpoint = kernel.FirstNonEmpty(resource.Endpoint, setting.Endpoint)
	setting.Bucket = kernel.FirstNonEmpty(resource.Bucket, setting.Bucket)
	setting = s.deps.RuntimeSetting(setting)
	stream, err := s.deps.GetOriginObjectRange(setting, resource.ObjectKey, NormalizeSingleByteRange(rangeHeader))
	if err != nil {
		return nil, err
	}
	return &ResourceStream{Resource: resource, Body: stream.Body, StatusCode: stream.StatusCode, ContentLength: stream.ContentLength, ContentRange: stream.ContentRange, AcceptRanges: stream.AcceptRanges}, nil
}

func (s *Service) storeResource(userID string, kind string, fileName string, mimeType string, size int64, width int, height int, durationMs int64, body io.Reader, uploadKey *string, forceLocal bool, reservationIDs ...string) (*model.Resource, bool, error) {
	return s.storeResourceWithWriter(userID, kind, fileName, mimeType, size, width, height, durationMs, body, uploadKey, forceLocal, s.StoreResourceObject, reservationIDs...)
}

// Preserve the storage boundary so callers can distinguish upload failures from database failures.
type ObjectWriteError struct {
	Provider string
	err      error
}

func NewObjectWriteError(provider string, cause error) *ObjectWriteError {
	return &ObjectWriteError{Provider: provider, err: cause}
}

func (e *ObjectWriteError) Error() string { return e.err.Error() }
func (e *ObjectWriteError) Unwrap() error { return e.err }

func (s *Service) storeResourceWithWriter(userID string, kind string, fileName string, mimeType string, size int64, width int, height int, durationMs int64, body io.Reader, uploadKey *string, forceLocal bool, writeObject func(*model.Resource, string, io.Reader) (string, error), reservationIDs ...string) (*model.Resource, bool, error) {
	reservationID := ""
	if len(reservationIDs) > 0 {
		reservationID = reservationIDs[0]
	}
	// Live2D is reserved for the administrator's validated local import path.
	if !(forceLocal && (kind == "live2d" || kind == "agent-avatar-bundle")) {
		kind = assets.NormalizeResourceKind(kind, mimeType)
	}
	existing, err := s.resourceForUploadKey(userID, uploadKey)
	if err != nil {
		return nil, false, err
	}
	if existing != nil {
		return existingUploadResult(existing, kind, mimeType, size)
	}
	pending, err := s.prepareResourceWrite(WriteRequest{UserID: userID, Kind: kind, FileName: fileName, MimeType: mimeType, Size: size, Width: width, Height: height, DurationMs: durationMs, UploadKey: uploadKey, ForceLocal: forceLocal})
	if err != nil {
		return nil, false, err
	}
	if err := s.repo.CreateResource(pending); err != nil {
		existing, lookupErr := s.resourceForUploadKey(userID, uploadKey)
		if lookupErr == nil && existing != nil {
			return existingUploadResult(existing, kind, mimeType, size)
		}
		return nil, false, err
	}
	return s.completeResourceWrite(userID, pending, fileName, body, writeObject, reservationID)
}

func WriteLocalResourceObject(filePath string, body io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(filePath), 0o750); err != nil {
		return err
	}
	file, err := os.OpenFile(filePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(file, body)
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

// storeResourceObject writes to the configured origin. When object storage is
// enabled, a failed origin write must fail the resource instead of silently
// changing its storage location to local disk.
func (s *Service) StoreResourceObject(resource *model.Resource, fileName string, body io.Reader) (string, error) {
	if resource == nil {
		return "", errors.New("资源不存在")
	}
	if resource.Provider == "local" {
		return "", WriteLocalResourceObject(filepath.Join(s.dataDir, "resources", filepath.FromSlash(resource.ObjectKey)), body)
	}
	setting, settingErr := s.OSSSettingForResource(resource.UserID, resource)
	if settingErr != nil {
		return "", settingErr
	}
	etag, err := storage.PutOSSObject(s.deps.RuntimeSetting(setting), resource.ObjectKey, resource.MimeType, resource.Size, body)
	if err != nil {
		return "", err
	}
	return etag, nil
}

func (s *Service) RetryStoredResource(userID string, resource *model.Resource, kind string, mimeType string, size int64, body io.Reader) (*model.Resource, error) {
	if resource == nil {
		return nil, errors.New("资源不存在")
	}
	if resource.Status != model.ResourceStatusFailed && resource.Status != model.ResourceStatusReady {
		return nil, UploadInProgress()
	}
	kind = assets.NormalizeResourceKind(kind, mimeType)
	if err := validateResourceUploadIdentity(resource, kind, mimeType, size); err != nil {
		return nil, err
	}
	if resource.Status == model.ResourceStatusReady {
		return resource, nil
	}
	claimed, err := s.repo.ClaimFailedResourceUpload(userID, resource.ID)
	if err != nil {
		return nil, err
	}
	if !claimed {
		latest, latestErr := s.repo.ResourceForUser(userID, resource.ID)
		if latestErr == nil && latest.Status == model.ResourceStatusReady {
			if err := validateResourceUploadIdentity(latest, kind, mimeType, size); err != nil {
				return nil, err
			}
			return latest, nil
		}
		return nil, UploadInProgress()
	}
	resource.Status = model.ResourceStatusPending
	resource.Error = ""
	resource.UpdatedAt = time.Now()
	day, err := s.deps.Quota.ReserveRetry(userID, size)
	if err != nil {
		resource.Status = model.ResourceStatusFailed
		resource.Error = err.Error()
		resource.UpdatedAt = time.Now()
		if saveErr := s.repo.SaveResource(resource); saveErr != nil {
			return nil, errors.Join(err, fmt.Errorf("恢复资源重试失败状态失败：%w", saveErr))
		}
		return nil, err
	}
	var etag string
	etag, err = s.StoreResourceObject(resource, "", body)
	resource.UpdatedAt = time.Now()
	if err != nil {
		s.deps.Quota.ReleaseRetry(userID, day, size)
		resource.Status = model.ResourceStatusFailed
		resource.Error = err.Error()
		if saveErr := s.repo.SaveResource(resource); saveErr != nil {
			return nil, errors.Join(err, fmt.Errorf("记录资源重试失败状态失败：%w", saveErr))
		}
		return nil, err
	}
	resource.Status = model.ResourceStatusReady
	resource.ETag = etag
	if err := s.repo.SaveReady(resource, ""); err != nil {
		s.deps.Quota.ReleaseRetry(userID, day, size)
		resource.Status = model.ResourceStatusFailed
		resource.Error = "保存资源重试就绪状态失败"
		if saveErr := s.repo.SaveResource(resource); saveErr != nil {
			return nil, errors.Join(err, fmt.Errorf("记录资源重试失败状态失败：%w", saveErr))
		}
		return nil, fmt.Errorf("保存资源重试就绪状态失败：%w", err)
	}
	s.deps.Activity(userID, "resource", 1)
	return resource, nil
}

func validateResourceUploadIdentity(resource *model.Resource, kind, mimeType string, size int64) error {
	return assets.ValidateUploadIdentity(resource, kind, mimeType, size)
}

// StoreFetchedResource keeps upload admission and storage accounting in their owner.
func (s *Service) StoreFetchedResource(userID string, existing *model.Resource, uploadKey *string, fileName string, data []byte, width, height int, durationMs int64) (*model.Resource, error) {
	if s == nil {
		return nil, kernel.WrapAppError(503, "资源写入服务不可用", nil)
	}
	return s.storeFetchedResource(userID, existing, uploadKey, fileName, data, width, height, durationMs)
}

// ResourceForUploadKey resolves the existing per-user idempotency record.
func (s *Service) ResourceForUploadKey(userID string, uploadKey *string) (*model.Resource, error) {
	if s == nil {
		return nil, kernel.WrapAppError(503, "资源查询服务不可用", nil)
	}
	return s.resourceForUploadKey(userID, uploadKey)
}
