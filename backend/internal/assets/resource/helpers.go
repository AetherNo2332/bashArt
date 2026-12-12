package resource

import (
	"fmt"
	"strings"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

const (
	aliyunOSSProvider             = "aliyun"
	tencentCOSProvider            = "tencent"
	qiniuKodoProvider             = "qiniu"
	volcengineTOSProvider         = "volcengine"
	s3Provider                    = "s3"
	unsupportedOSSProviderMessage = "仅支持阿里云 OSS、腾讯云 COS、七牛云 Kodo、火山引擎 TOS 和通用 S3"
)

func supportedOSSProvider(provider string) bool {
	switch provider {
	case aliyunOSSProvider, tencentCOSProvider, qiniuKodoProvider, volcengineTOSProvider, s3Provider:
		return true
	}
	return false
}
func deleteOSSObject(setting storage.Settings, key string) error {
	switch storage.NormalizeSettings(setting).Provider {
	case s3Provider, volcengineTOSProvider:
		return storage.DeleteS3Object(setting, key)
	case tencentCOSProvider:
		return storage.DeleteTencentCOSObject(setting, key)
	case qiniuKodoProvider:
		return storage.DeleteQiniuObject(setting, key)
	default:
		return storage.DeleteAliyunOSSObject(setting, key)
	}
}
func formatStorageLimit(value int64) string {
	if value%(1<<30) == 0 {
		return fmt.Sprintf("%dGB", value>>30)
	}
	return fmt.Sprintf("%dMB", value>>20)
}
func stringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}
func textPointer(value string) *string { return &value }
func DeletionJobs(userID string, resources []model.Resource) []model.ResourceDeletionJob {
	objects := map[string]*model.Resource{}
	for i := range resources {
		r := &resources[i]
		objects[StorageIdentity(r)] = r
	}
	return resourceDeletionJobs(userID, objects)
}
func (s *Service) CollectAssetDeletionResourceIDs(asset model.Asset) ([]string, error) {
	if err := s.available(); err != nil {
		return nil, err
	}
	ids := map[string]struct{}{}
	if err := s.collectAssetDeletionResources(asset, ids); err != nil {
		return nil, err
	}
	return assets.SortedIDs(ids), nil
}
func (s *Service) collectAssetDeletionResources(asset model.Asset, ids map[string]struct{}) error {
	if err := assets.CollectOwnedDocumentReferences(asset.PayloadJSON, ids); err != nil {
		return kernel.BadAuthRequest("素材数据无法解析，已停止删除以避免误删文件")
	}
	if taskID := assets.GenerationAssetTaskID(asset); taskID != "" {
		r, err := s.resourceForUploadKey(asset.UserID, assets.MediaMirrorUploadKey(taskID, asset.ID))
		if err != nil {
			return err
		}
		if r != nil && r.Status == model.ResourceStatusReady && r.IngestMode == model.ResourceIngestModeDirectMirror {
			ids[r.ID] = struct{}{}
		}
	}
	return nil
}

// NormalizedUploadKey uses the canonical upload identity digest.
func NormalizedUploadKey(values []string) *string { return assets.NormalizedUploadKey(values) }
