package app

// 方舟可信素材的 provider 侧编排。控制面客户端、配置读取与绑定 / 轮询都在 internal/ark，
// 这里只保留依赖 canvasGenerationInput 与任务进度的 app 专属逻辑。

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"yingce/backend/internal/ark"
	"yingce/backend/internal/model"
)

type taskExecutionIDContextKey struct{}

func withTaskExecutionID(ctx context.Context, taskID string) context.Context {
	return context.WithValue(ctx, taskExecutionIDContextKey{}, strings.TrimSpace(taskID))
}

func taskExecutionID(ctx context.Context) string {
	id, _ := ctx.Value(taskExecutionIDContextKey{}).(string)
	return strings.TrimSpace(id)
}

func withoutProviderAnalytics(ctx context.Context) context.Context {
	return context.WithValue(ctx, providerAnalyticsKey{}, providerAnalyticsContext{})
}

func (s *Service) prepareArkPrivateAssetReferences(ctx context.Context, userID string, input *canvasGenerationInput) error {
	// 可信素材 asset:// 仅方舟视频协议支持；Agent Plan Seedream 等图片渠道不能上传或改写。
	if input == nil || input.Mode != "video" || !isArkPrivateAssetVideoConfig(input.Config) || !parseBool(input.Config.ArkPrivateAssetUpload, true) {
		return nil
	}
	hasOwnedReference := false
	for _, reference := range input.ReferenceImages {
		if arkPrivateAssetResourceID(reference) != "" {
			hasOwnedReference = true
			break
		}
	}
	if !hasOwnedReference {
		return nil
	}
	record, setting, err := s.readArkPrivateAssetSetting()
	if err != nil {
		return err
	}
	automaticSyncEnabled, err := ark.AutomaticSyncEnabled(setting)
	if err != nil {
		return err
	}
	if !automaticSyncEnabled {
		return nil
	}
	if taskID := taskExecutionID(ctx); taskID != "" {
		_ = s.repo.UpdateTaskProgress(taskID, "正在准备参考素材", 0)
	}
	arkService := s.ArkRuntime
	for index := range input.ReferenceImages {
		reference := &input.ReferenceImages[index]
		if strings.HasPrefix(strings.TrimSpace(reference.URL), "asset://") {
			continue
		}
		resourceID := arkPrivateAssetResourceID(*reference)
		if resourceID == "" {
			continue
		}
		resource, err := s.Resource(userID, resourceID)
		if err != nil {
			return fmt.Errorf("读取方舟参考素材失败：%w", err)
		}
		if resource.Status != model.ResourceStatusReady {
			return errors.New("方舟参考素材尚未上传完成")
		}
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(resource.MimeType)), "image/") {
			return errors.New("方舟可信素材库当前只支持上传图片参考素材")
		}
		assetID, err := arkService.EnsureAsset(ctx, userID, resource, record, &setting)
		if err != nil {
			return err
		}
		reference.URL = "asset://" + assetID
		reference.DataURL = ""
	}
	if taskID := taskExecutionID(ctx); taskID != "" {
		_ = s.repo.UpdateTaskProgress(taskID, "作品创作中", 0)
	}
	return nil
}

func isArkPrivateAssetVideoConfig(config providerConfig) bool {
	iface := strings.TrimSpace(config.InterfaceType)
	// Agent Plan 图片与视频共用 /api/plan/v3；图片协议不得进入可信素材同步。
	if iface == string(model.ChannelInterfaceVolcengineArkImage) || iface == "volcengine-ark-agent-plan-image" {
		return false
	}
	return iface == string(model.ChannelInterfaceVolcengineArkVideo) || iface == "volcengine-ark-agent-plan-video" || isArkPlanVideoConfig(config)
}

func arkPrivateAssetResourceID(reference providerMedia) string {
	if !strings.HasPrefix(reference.StorageKey, "resource:") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(reference.StorageKey, "resource:"))
}

type ArkPrivateAssetSyncResult = ark.SyncResult

// SyncResourceToArkPrivateAsset 是用户显式触发的参考图预同步入口。
func (s *Service) SyncResourceToArkPrivateAsset(ctx context.Context, actor *model.User, resourceID string) (*ArkPrivateAssetSyncResult, error) {
	if s == nil || s.ArkRuntime == nil {
		return nil, ark.ErrUnavailable
	}
	if err := s.ArkRuntime.Ready(); err != nil {
		return nil, err
	}
	if actor == nil {
		return nil, ark.ErrUnavailable
	}
	return s.ArkRuntime.SyncResource(ctx, actor.ID, resourceID)
}
