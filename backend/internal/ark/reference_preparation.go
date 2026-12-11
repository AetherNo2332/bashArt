package ark

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
)

// AssetEnsurer is the Ark service surface used by reference preparation.
type AssetEnsurer interface {
	EnsureAsset(ctx context.Context, userID string, resource *model.Resource, record *model.SystemSetting, setting *Setting) (string, error)
}

// ReferencePreparation owns the generation preparation effect for trusted
// asset:// video references. Persistence reads, task progress and the late
// readiness check stay caller-injected narrow ports.
type ReferencePreparation struct {
	Assets   AssetEnsurer
	Setting  func() (*model.SystemSetting, Setting, error)
	Resource func(userID, resourceID string) (*model.Resource, error)
	Progress func(taskID, label string)
	Ready    func() bool
}

// Prepare synchronizes owned reference images only for Ark video configs. The
// mode and ownership checks run before readiness so image or unowned input stays
// untouched on an unconfigured runtime.
func (p ReferencePreparation) Prepare(ctx context.Context, userID string, input *generation.Input) error {
	if input == nil || input.Mode != "video" || !isPrivateAssetVideoConfig(input.Config) || !generation.ParseBool(input.Config.ArkPrivateAssetUpload, true) {
		return nil
	}
	hasOwnedReference := slices.ContainsFunc(input.ReferenceImages, func(reference generation.Media) bool { return privateAssetResourceID(reference) != "" })
	if !hasOwnedReference {
		return nil
	}
	if p.Ready == nil || !p.Ready() || p.Setting == nil || p.Resource == nil || p.Assets == nil {
		return generation.ErrExecutionUnavailable
	}
	record, setting, err := p.Setting()
	if err != nil {
		return err
	}
	automaticSyncEnabled, err := AutomaticSyncEnabled(setting)
	if err != nil {
		return err
	}
	if !automaticSyncEnabled {
		return nil
	}
	if taskID := executionTaskID(ctx); taskID != "" && p.Progress != nil {
		p.Progress(taskID, "正在准备参考素材")
	}
	for index := range input.ReferenceImages {
		if err := p.syncReference(ctx, userID, &input.ReferenceImages[index], record, &setting); err != nil {
			return err
		}
	}
	if taskID := executionTaskID(ctx); taskID != "" && p.Progress != nil {
		p.Progress(taskID, "作品创作中")
	}
	return nil
}

// syncReference owns resource authorization/validation and mutates a reference
// only after the existing Ark service has successfully synchronized that image.
func (p ReferencePreparation) syncReference(ctx context.Context, userID string, reference *generation.Media, record *model.SystemSetting, setting *Setting) error {
	if strings.HasPrefix(strings.TrimSpace(reference.URL), "asset://") {
		return nil
	}
	resourceID := privateAssetResourceID(*reference)
	if resourceID == "" {
		return nil
	}
	resource, err := p.Resource(userID, resourceID)
	if err != nil {
		return fmt.Errorf("读取方舟参考素材失败：%w", err)
	}
	if resource.Status != model.ResourceStatusReady {
		return errors.New("方舟参考素材尚未上传完成")
	}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(resource.MimeType)), "image/") {
		return errors.New("方舟可信素材库当前只支持上传图片参考素材")
	}
	assetID, err := p.Assets.EnsureAsset(ctx, userID, resource, record, setting)
	if err != nil {
		return err
	}
	reference.URL = "asset://" + assetID
	reference.DataURL = ""
	return nil
}

func isPrivateAssetVideoConfig(config generation.Config) bool {
	iface := strings.TrimSpace(config.InterfaceType)
	// Agent Plan 图片与视频共用 /api/plan/v3；图片协议不得进入可信素材同步。
	if iface == string(model.ChannelInterfaceVolcengineArkImage) || iface == "volcengine-ark-agent-plan-image" {
		return false
	}
	return iface == string(model.ChannelInterfaceVolcengineArkVideo) || iface == "volcengine-ark-agent-plan-video" || provider.IsArkPlanVideoConfig(config)
}

func privateAssetResourceID(reference generation.Media) string {
	if !strings.HasPrefix(reference.StorageKey, "resource:") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(reference.StorageKey, "resource:"))
}

func executionTaskID(ctx context.Context) string {
	metadata, _, _ := generation.ExecutionFromContext(ctx)
	return metadata.TaskID
}
