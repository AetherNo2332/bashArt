package resource

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

func (s *Service) DeleteUserAssetWithResources(userID string, assetID string, purge bool) error {
	return s.DeleteUserAssetsWithResources(userID, []string{assetID}, purge)
}

func (s *Service) DeleteUserAssetsWithResources(userID string, ids []string, purge bool) error {
	if err := s.available(); err != nil {
		return err
	}
	assetIDs, assetRecords, deleteReferenced, err := s.assetDeletionScope(userID, ids, purge)
	if err != nil {
		return err
	}
	resources, err := s.assetDeletionCandidates(userID, assetIDs, assetRecords)
	if err != nil {
		return err
	}
	ownedIDs, err := s.arbitrateAssetDeletion(userID, assetIDs, resources, deleteReferenced)
	if err != nil {
		return err
	}
	jobs, err := s.assetDeletionOutbox(userID, resources, ownedIDs)
	if err != nil {
		return err
	}
	return s.commitAssetDeletion(userID, assetIDs, ownedIDs, jobs, deleteReferenced)
}

func resourceDeletionJobs(userID string, physicalObjects map[string]*model.Resource) []model.ResourceDeletionJob {
	keys := make([]string, 0, len(physicalObjects))
	for key := range physicalObjects {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	now := time.Now()
	jobs := make([]model.ResourceDeletionJob, 0, len(keys))
	for _, key := range keys {
		resource := physicalObjects[key]
		if !assets.HasStoredMediaObject(resource.ObjectKey, resource.IngestMode == model.ResourceIngestModeDirect) {
			continue
		}
		jobs = append(jobs, model.ResourceDeletionJob{
			ID: kernel.NewID(), UserID: userID, ResourceID: resource.ID,
			Provider: resource.Provider, Endpoint: resource.Endpoint, Bucket: resource.Bucket,
			StorageSettingID: resource.StorageSettingID, ObjectKey: resource.ObjectKey,
			Status: model.ResourceDeletionStatusPending, NextAttemptAt: now,
		})
	}
	return jobs
}

type resourceUsage = assets.ResourceUsage

func resourceOccupiedMessage(usages []resourceUsage) string {
	return assets.OccupiedMessage(usages)
}

// resourceReferenceSnapshot 把仓库查询结果映射成 assets 的仲裁输入：
// 彻底删除只关心仍被其它素材/短剧持有的资源，普通删除还要扫描任务与画布文档。
func (s *Service) ReferenceSnapshot(userID string, assetIDs, ownedIDs []string, deleteReferenced bool) (assets.ReferenceSnapshot, error) {
	return s.repo.ReferenceSnapshot(userID, assetIDs, ownedIDs, deleteReferenced)
}

func documentReferencesResources(raw string, resourceIDs map[string]struct{}) bool {
	return assets.DocumentReferences(raw, resourceIDs)
}

func StorageIdentity(resource *model.Resource) string {
	if resource == nil {
		return ""
	}
	provider := strings.ToLower(strings.TrimSpace(resource.Provider))
	if provider == "" {
		provider = "local"
	}
	return strings.Join([]string{provider, resource.Endpoint, resource.Bucket, resource.ObjectKey}, "\x00")
}

func (s *Service) DeleteStoredResourceObject(userID string, resource *model.Resource) error {
	if resource == nil {
		return errors.New("资源记录为空")
	}
	if strings.TrimSpace(resource.ObjectKey) == "" {
		return fmt.Errorf("资源 %s 的存储路径为空", resource.ID)
	}
	protected, err := s.repo.CanvasHistoryReferencesObject(resource)
	if err != nil {
		return err
	}
	if protected {
		return errors.New("资源仍被画布历史版本引用")
	}
	switch strings.ToLower(strings.TrimSpace(resource.Provider)) {
	case "", "local":
		return s.DeleteLocalResourceObject(resource.ObjectKey)
	case aliyunOSSProvider:
		setting, err := s.OSSSettingForResource(userID, resource)
		if err != nil {
			return fmt.Errorf("无法读取阿里云 OSS 配置：%w", err)
		}
		return storage.DeleteAliyunOSSObject(setting, resource.ObjectKey)
	case tencentCOSProvider:
		setting, err := s.OSSSettingForResource(userID, resource)
		if err != nil {
			return fmt.Errorf("无法读取腾讯云 COS 配置：%w", err)
		}
		return storage.DeleteTencentCOSObject(setting, resource.ObjectKey)
	case qiniuKodoProvider:
		setting, err := s.OSSSettingForResource(userID, resource)
		if err != nil {
			return fmt.Errorf("无法读取七牛云 Kodo 配置：%w", err)
		}
		return storage.DeleteQiniuObject(setting, resource.ObjectKey)
	case volcengineTOSProvider:
		setting, err := s.OSSSettingForResource(userID, resource)
		if err != nil {
			return fmt.Errorf("无法读取火山引擎 TOS 配置：%w", err)
		}
		return storage.DeleteS3Object(setting, resource.ObjectKey)
	case s3Provider:
		setting, err := s.OSSSettingForResource(userID, resource)
		if err != nil {
			return fmt.Errorf("无法读取 S3 配置：%w", err)
		}
		return storage.DeleteS3Object(setting, resource.ObjectKey)
	default:
		return fmt.Errorf("资源 %s 使用了不支持的存储类型 %q", resource.ID, resource.Provider)
	}
}

func (s *Service) DeleteLocalResourceObject(objectKey string) error {
	root, err := filepath.Abs(filepath.Join(s.dataDir, "resources"))
	if err != nil {
		return fmt.Errorf("解析本地资源目录失败：%w", err)
	}
	target, err := filepath.Abs(filepath.Join(root, filepath.FromSlash(strings.TrimLeft(objectKey, "/\\"))))
	if err != nil {
		return fmt.Errorf("解析本地资源路径失败：%w", err)
	}
	relative, err := filepath.Rel(root, target)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return errors.New("本地资源路径超出允许目录")
	}
	fileInfo, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("检查服务器本地文件失败：%w", err)
	}
	if fileInfo.IsDir() {
		return errors.New("本地资源路径指向目录，已停止删除")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("检查本地资源目录失败：%w", err)
	}
	resolvedTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return fmt.Errorf("检查本地资源路径失败：%w", err)
	}
	resolvedRelative, err := filepath.Rel(resolvedRoot, resolvedTarget)
	if err != nil || resolvedRelative == "." || resolvedRelative == ".." || strings.HasPrefix(resolvedRelative, ".."+string(filepath.Separator)) {
		return errors.New("本地资源真实路径超出允许目录")
	}
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("删除服务器本地文件失败：%w", err)
	}
	return nil
}

// AnnouncementResourceDeps exposes only the existing storage operations needed by announcements.
