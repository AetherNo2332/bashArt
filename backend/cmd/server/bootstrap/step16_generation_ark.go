package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"yingce/backend/internal/ark"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
)

func (s *step16GenerationRuntime) prepareArkPrivateAssetReferences(ctx context.Context, userID string, input *generation.Input) error {
	// 可信素材 asset:// 仅方舟视频协议支持；Agent Plan Seedream 等图片渠道不能上传或改写。
	if input == nil || input.Mode != "video" || !isArkPrivateAssetVideoConfig(input.Config) || !generation.ParseBool(input.Config.ArkPrivateAssetUpload, true) {
		return nil
	}
	hasOwnedReference := slices.ContainsFunc(input.ReferenceImages, func(reference generation.Media) bool { return arkPrivateAssetResourceID(reference) != "" })
	if !hasOwnedReference {
		return nil
	}
	if !s.ready() {
		return generation.ErrExecutionUnavailable
	}
	record, setting, err := s.svc.ReadArkPrivateAssetSetting()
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
	if taskID := executionTaskID(ctx); taskID != "" {
		_ = s.svc.HostRepository().UpdateTaskProgress(taskID, "正在准备参考素材", 0)
	}
	for index := range input.ReferenceImages {
		if err := s.syncArkReference(ctx, userID, &input.ReferenceImages[index], record, &setting); err != nil {
			return err
		}
	}
	if taskID := executionTaskID(ctx); taskID != "" {
		_ = s.svc.HostRepository().UpdateTaskProgress(taskID, "作品创作中", 0)
	}
	return nil
}

// syncArkReference owns resource authorization/validation and mutates a reference
// only after the existing Ark service has successfully synchronized that image.
func (s *step16GenerationRuntime) syncArkReference(ctx context.Context, userID string, reference *generation.Media, record *model.SystemSetting, setting *ark.Setting) error {
	if strings.HasPrefix(strings.TrimSpace(reference.URL), "asset://") {
		return nil
	}
	resourceID := arkPrivateAssetResourceID(*reference)
	if resourceID == "" {
		return nil
	}
	resource, err := s.svc.Resource(userID, resourceID)
	if err != nil {
		return fmt.Errorf("读取方舟参考素材失败：%w", err)
	}
	if resource.Status != model.ResourceStatusReady {
		return errors.New("方舟参考素材尚未上传完成")
	}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(resource.MimeType)), "image/") {
		return errors.New("方舟可信素材库当前只支持上传图片参考素材")
	}
	assetID, err := s.svc.ArkRuntime.EnsureAsset(ctx, userID, resource, record, setting)
	if err != nil {
		return err
	}
	reference.URL = "asset://" + assetID
	reference.DataURL = ""
	return nil
}

func isArkPrivateAssetVideoConfig(config generation.Config) bool {
	iface := strings.TrimSpace(config.InterfaceType)
	// Agent Plan 图片与视频共用 /api/plan/v3；图片协议不得进入可信素材同步。
	if iface == string(model.ChannelInterfaceVolcengineArkImage) || iface == "volcengine-ark-agent-plan-image" {
		return false
	}
	return iface == string(model.ChannelInterfaceVolcengineArkVideo) || iface == "volcengine-ark-agent-plan-video" || provider.IsArkPlanVideoConfig(config)
}

func arkPrivateAssetResourceID(reference generation.Media) string {
	if !strings.HasPrefix(reference.StorageKey, "resource:") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(reference.StorageKey, "resource:"))
}

func executionTaskID(ctx context.Context) string {
	metadata, _, _ := generation.ExecutionFromContext(ctx)
	return metadata.TaskID
}
