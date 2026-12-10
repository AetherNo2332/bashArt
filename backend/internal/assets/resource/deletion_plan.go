package resource

import (
	"errors"
	"fmt"
	"strings"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// assetDeletionScope validates ownership and determines purge semantics before
// loading any resource-bearing document.
func (s *Service) assetDeletionScope(userID string, ids []string, purge bool) ([]string, []model.Asset, bool, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, nil, false, kernel.BadAuthRequest("每次删除须提供 1–1000 个素材 ID 和有效用户")
	}
	assetIDs, err := assets.NormalizeAssetDeletionIDs(ids)
	if err != nil {
		return nil, nil, false, err
	}
	assetRecords, err := s.repo.AssetsForUserIDs(userID, assetIDs)
	if err != nil {
		return nil, nil, false, err
	}
	if len(assetRecords) != len(assetIDs) {
		return nil, nil, false, kernel.NotFound("素材不存在或无权删除")
	}
	// 删除语义（产品约定，勿收紧）：
	//   - purge=true 是用户在素材库确认后的「彻底删除」（单个 DELETE、批量删除、清空回收站），
	//     不因画布、任务、项目或画布历史快照仍引用而拒绝；旧引用随之失效，画布保存时由
	//     统一 operations 提交前的资源完整性校验修复断链。
	//   - purge=false 是内部普通删除：回收站（archived）素材同样直接删除，其余素材保留引用保护。
	//   - 无论哪种，被其他素材复用的资源与物理对象都保留，物理删除一律经 Outbox 异步执行。
	statuses := make([]string, 0, len(assetRecords))
	for _, asset := range assetRecords {
		statuses = append(statuses, string(asset.Status))
	}
	deleteReferencedResources, err := assets.AssetDeletionPolicy(purge, statuses, string(model.AssetVersionStatusArchived))
	if err != nil {
		return nil, nil, false, err
	}
	return assetIDs, assetRecords, deleteReferencedResources, nil
}

// assetDeletionCandidates gathers all resource IDs owned by the selected asset
// documents, versions, representations and direct mirrors.
func (s *Service) assetDeletionCandidates(userID string, assetIDs []string, assetRecords []model.Asset) ([]model.Resource, error) {
	versions, representations, err := s.repo.AssetsResourceRecords(assetIDs)
	if err != nil {
		return nil, err
	}

	resourceIDs := map[string]struct{}{}
	for _, asset := range assetRecords {
		if err := s.collectAssetDeletionResources(asset, resourceIDs); err != nil {
			return nil, err
		}
	}
	for _, version := range versions {
		if err := assets.CollectOwnedDocumentReferences(version.DefinitionJSON, resourceIDs); err != nil {
			return nil, kernel.BadAuthRequest("素材版本数据无法解析，已停止删除以避免误删文件")
		}
	}
	for _, representation := range representations {
		if resourceID := assets.ValidID(representation.ResourceID); resourceID != "" {
			resourceIDs[resourceID] = struct{}{}
		}
		if err := assets.CollectOwnedDocumentReferences(representation.MetadataJSON, resourceIDs); err != nil {
			return nil, kernel.BadAuthRequest("素材表现数据无法解析，已停止删除以避免误删文件")
		}
	}

	candidateIDs := assets.SortedIDs(resourceIDs)
	return s.repo.ResourcesForUserIDs(userID, candidateIDs)
}

// arbitrateAssetDeletion retains shared resources and rejects live business
// references before any record or physical object can be deleted.
func (s *Service) arbitrateAssetDeletion(userID string, assetIDs []string, resources []model.Resource, deleteReferencedResources bool) ([]string, error) {
	ownedIDs := make([]string, 0, len(resources))
	for _, resource := range resources {
		ownedIDs = append(ownedIDs, resource.ID)
	}

	usages := make([]resourceUsage, 0)
	if !deleteReferencedResources {
		for _, assetID := range assetIDs {
			assetReferences, referenceErr := s.repo.AssetBusinessReferences(userID, assetID)
			if referenceErr != nil {
				return nil, referenceErr
			}
			for _, reference := range assetReferences {
				usages = append(usages, resourceUsage{Kind: reference.Kind, ID: reference.ID, Title: reference.Title})
			}
		}
	}
	if len(ownedIDs) > 0 {
		snapshot, snapshotErr := s.ReferenceSnapshot(userID, assetIDs, ownedIDs, deleteReferencedResources)
		if snapshotErr != nil {
			return nil, snapshotErr
		}
		arbitration := assets.ArbitrateReferenceSnapshot(snapshot, assets.ArbitrationOptions{
			OwnedIDs:                 ownedIDs,
			AssetKinds:               []string{"素材", "短剧"},
			DeleteReferenced:         deleteReferencedResources,
			FinishedTaskStatuses:     []string{string(model.TaskStatusSucceeded), string(model.TaskStatusFailed), string(model.TaskStatusCancelled)},
			IgnoredFinishedTaskKinds: []string{"任务日志", "任务结果"},
			TaskKind:                 "任务",
		})
		usages = append(usages, arbitration.Usages...)
		ownedIDs = arbitration.DeletableIDs
	}
	if message := resourceOccupiedMessage(usages); message != "" {
		return nil, kernel.BadAuthRequest(message)
	}
	return ownedIDs, nil
}

// assetDeletionOutbox includes only physical objects with no remaining owners.
func (s *Service) assetDeletionOutbox(userID string, resources []model.Resource, ownedIDs []string) ([]model.ResourceDeletionJob, error) {
	physicalObjects := map[string]*model.Resource{}
	for index := range resources {
		resource := &resources[index]
		sharedCount, countErr := s.repo.ResourceStorageReferenceCount(resource, ownedIDs)
		if countErr != nil {
			return nil, countErr
		}
		if sharedCount > 0 {
			continue
		}
		physicalObjects[StorageIdentity(resource)] = resource
	}
	return resourceDeletionJobs(userID, physicalObjects), nil
}

func (s *Service) commitAssetDeletion(userID string, assetIDs, ownedIDs []string, deletionJobs []model.ResourceDeletionJob, deleteReferencedResources bool) error {
	// 业务记录和 Outbox 必须在同一事务提交。事务失败时物理文件完全不动；
	// 提交成功后由幂等 worker 清理，进程退出或对象存储暂时失败都可继续重试。
	if err := s.repo.DeleteAssetsAndResources(userID, assetIDs, ownedIDs, deletionJobs, deleteReferencedResources); err != nil {
		if errors.Is(err, ErrNotFound) {
			return kernel.NotFound("素材不存在或无权删除")
		}
		if errors.Is(err, ErrHistoryReferenced) {
			return kernel.BadAuthRequest("素材仍被画布历史版本引用，已保留文件")
		}
		return fmt.Errorf("素材记录删除失败，请重试：%w", err)
	}
	if len(deletionJobs) > 0 {
		// 纳入停机等待；排空期间拒绝新 worker 时，已提交的 outbox 留待下次启动处理。
		s.deps.Worker.GoTask(func() { s.DrainResourceDeletionJobs(len(deletionJobs)) })
	}
	return nil
}
