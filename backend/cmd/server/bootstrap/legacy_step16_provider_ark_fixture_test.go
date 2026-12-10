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
)

func step16TestPrepareArkPrivateAssetReferences(svc *Host, ctx context.Context, user string, input *generation.Input) error {
	if input == nil || input.Mode != "video" || !legacyFixtureIsArkPrivateAssetVideoConfig(input.Config) || !generation.ParseBool(input.Config.ArkPrivateAssetUpload, true) {
		return nil
	}
	if !slices.ContainsFunc(input.ReferenceImages, func(ref generation.Media) bool { return step16TestArkResourceID(ref) != "" }) {
		return nil
	}
	if svc == nil || svc.repo == nil || svc.ArkRuntime == nil {
		return generation.ErrExecutionUnavailable
	}
	record, setting, err := svc.ReadArkPrivateAssetSetting()
	if err != nil {
		return err
	}
	enabled, err := ark.AutomaticSyncEnabled(setting)
	if err != nil {
		return err
	}
	if !enabled {
		return nil
	}
	metadata, _, _ := generation.ExecutionFromContext(ctx)
	if metadata.TaskID != "" {
		_ = svc.repo.UpdateTaskProgress(metadata.TaskID, "正在准备参考素材", 0)
	}
	for index := range input.ReferenceImages {
		if err := step16TestSyncArkReference(svc, ctx, user, &input.ReferenceImages[index], record, &setting); err != nil {
			return err
		}
	}
	if metadata.TaskID != "" {
		_ = svc.repo.UpdateTaskProgress(metadata.TaskID, "作品创作中", 0)
	}
	return nil
}

func step16TestArkResourceID(ref generation.Media) string {
	if !strings.HasPrefix(ref.StorageKey, "resource:") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(ref.StorageKey, "resource:"))
}

func step16TestSyncArkReference(svc *Host, ctx context.Context, user string, ref *generation.Media, record *model.SystemSetting, setting *ark.Setting) error {
	if strings.HasPrefix(strings.TrimSpace(ref.URL), "asset://") {
		return nil
	}
	id := step16TestArkResourceID(*ref)
	if id == "" {
		return nil
	}
	resource, err := svc.Resource(user, id)
	if err != nil {
		return fmt.Errorf("读取方舟参考素材失败：%w", err)
	}
	if resource.Status != model.ResourceStatusReady {
		return errors.New("方舟参考素材尚未上传完成")
	}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(resource.MimeType)), "image/") {
		return errors.New("方舟可信素材库当前只支持上传图片参考素材")
	}
	id, err = svc.ArkRuntime.EnsureAsset(ctx, user, resource, record, setting)
	if err != nil {
		return err
	}
	ref.URL, ref.DataURL = "asset://"+id, ""
	return nil
}
