package resource

import (
	"context"
	"log/slog"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	"yingce/backend/internal/transcode"
)

// 视频入库时宽高可能未知（旧版本只探测时长），素材文档又曾把 0 改写成 1，素材库因此显示 1×1。
// 这里补探测：资源行写入真实宽高，引用该资源的素材文档同步 data.width/height。
// 触发点：短剧投送画布时按需修复（DramaCanvasAssets），以及可在启动后调用的有界回填。

const (
	// videoDimensionBackfillBatch / videoDimensionBackfillMax 限制单次回填的批大小与总量；
	// 剩余的行在下次运行时继续，探测失败的行由游标跳过，不会每次卡在同一行。
	videoDimensionBackfillBatch = 20
	videoDimensionBackfillMax   = 500
	// videoDimensionAssetLimit 是单个资源同步的素材文档上限；同一资源通常只有一两条素材。
	videoDimensionAssetLimit = 20
)

// repairResourceDimensions 为尺寸未知的就绪图片/视频资源补探测宽高并写回资源行。
// 返回资源是否具备有效尺寸（原本就有或补探测成功）；探测不可用或失败时保持 0，不伪造尺寸。
func (s *Service) RepairResourceDimensions(ctx context.Context, resource *model.Resource) bool {
	if resource == nil {
		return false
	}
	result, err := transcode.RepairDimensions(ctx, transcode.DimensionTarget{
		Ref:      transcode.ResourceRef{UserID: resource.UserID, ResourceID: resource.ID},
		Ready:    resource.Status == model.ResourceStatusReady,
		MimeType: resource.MimeType,
		Current:  transcode.Dimensions{Width: resource.Width, Height: resource.Height},
	}, func(ctx context.Context, _ transcode.ResourceRef) (transcode.ProbeResult, error) {
		return s.ProbeStoredResourceMedia(ctx, resource)
	}, dimensionStoreAdapter{repo: s.repo})
	if err != nil {
		slog.Warn("resource dimension repair failed", "resource", resource.ID, "error", err)
		return false
	}
	if !result.Valid() {
		return false
	}
	resource.Width, resource.Height = result.Dimensions.Width, result.Dimensions.Height
	return true
}

type resourceDimensionUpdater interface {
	UpdateUnknownResourceDimensions(userID string, id string, width int, height int) (bool, error)
}

type dimensionStoreAdapter struct {
	repo resourceDimensionUpdater
}

func (s dimensionStoreAdapter) UpdateUnknownDimensions(_ context.Context, ref transcode.ResourceRef, dimensions transcode.Dimensions) (bool, error) {
	return s.repo.UpdateUnknownResourceDimensions(ref.UserID, ref.ResourceID, dimensions.Width, dimensions.Height)
}

// RepairAssetDocument applies the typed media/project repair to the original
// optimistic snapshot. Only a successful CAS updates the caller's asset value.
func (s *Service) RepairAssetDocument(asset *model.Asset, repair assets.AssetDocumentRepair) (bool, error) {
	if err := s.available(); err != nil {
		return false, err
	}
	if asset == nil {
		return false, ErrUnavailable
	}
	now := time.Now()
	encoded, changed, err := assets.RepairAssetDocumentPayload([]byte(asset.PayloadJSON), repair, now)
	if err != nil || !changed {
		return false, err
	}
	replaced, err := s.repo.ReplaceAssetPayloadIfUnchanged(asset, string(encoded), now)
	if err != nil || !replaced {
		return false, err
	}
	asset.PayloadJSON, asset.UpdatedAt = string(encoded), now
	return true, nil
}

// syncAssetDimensionsForResource 把资源的真实宽高同步到引用它的图片/视频素材文档。
func (s *Service) SyncAssetDimensionsForResource(resource *model.Resource) error {
	if resource.Width <= 0 || resource.Height <= 0 {
		return nil
	}
	storageKey := "resource:" + resource.ID
	records, err := s.repo.UserMediaAssetsMentioning(resource.UserID, storageKey, videoDimensionAssetLimit)
	if err != nil {
		return err
	}
	for index := range records {
		if _, err := s.RepairAssetDocument(&records[index], assets.AssetDocumentRepair{
			Width: resource.Width, Height: resource.Height, MatchStorageKey: storageKey,
		}); err != nil {
			return err
		}
	}

	return nil
}

// BackfillVideoResourceDimensions 回填本地存储中尺寸未知的存量视频（就绪、mime 为 video/*、宽或高为 0）：
// 补探测资源宽高并同步引用它的素材文档。幂等：资源行只在尺寸仍未知时写入，素材文档按 CAS 写回。
// 对象存储上的视频不在启动回填里下载（每次重启都会重复产生流量），由短剧投送等按需路径修复。
// 单次最多处理 videoDimensionBackfillMax 条；ffprobe 不可用或 ctx 取消时提前返回。返回补齐的资源数。
func (s *Service) BackfillVideoResourceDimensions(ctx context.Context) int {
	if !transcode.ProbeAvailable() {
		return 0
	}
	repaired, scanned, after := 0, 0, ""
	for scanned < videoDimensionBackfillMax && ctx.Err() == nil {
		resources, err := s.repo.UnknownDimensionLocalVideoResources(after, videoDimensionBackfillBatch)
		if err != nil {
			slog.Warn("video dimension backfill query failed", "error", err)
			return repaired
		}
		if len(resources) == 0 {
			break
		}
		for index := range resources {
			if ctx.Err() != nil {
				break
			}
			resource := &resources[index]
			after = resource.ID
			scanned++
			if !s.RepairResourceDimensions(ctx, resource) {
				continue
			}
			repaired++
			if err := s.SyncAssetDimensionsForResource(resource); err != nil {
				slog.Warn("video dimension backfill asset sync failed", "resource", resource.ID, "error", err)
			}
		}
	}
	return repaired
}
