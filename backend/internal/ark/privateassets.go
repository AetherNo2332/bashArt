package ark

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const (
	PrivateAssetStatusNew  = "creating"
	PrivateAssetStatusWait = "processing"
	PrivateAssetStatusLive = "active"
	PrivateAssetStatusFail = "failed"
	PrivateAssetPollLimit  = 3 * time.Minute
)

// SyncResult 是参考图预同步结果。
type SyncResult struct {
	ResourceID string `json:"resourceId"`
	Status     string `json:"status"`
}

// AutomaticSyncEnabled 表示可信素材自动同步是否可用。未启用时保持原始参考 URL。
func AutomaticSyncEnabled(setting Setting) (bool, error) {
	if !setting.Enabled {
		return false, nil
	}
	if setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return false, errors.New("方舟可信素材库尚未配置，请由管理员在方舟素材库设置中填写启用的 IAM AK/SK")
	}
	return true, nil
}

// SyncResource 是用户显式触发的参考图预同步入口。它与任务 worker 共用资源归属、
// 就绪状态和审核规则，客户端不能借此向方舟提交任意 URL。
func (s *Service) SyncResource(ctx context.Context, userID, resourceID string) (*SyncResult, error) {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return nil, kernel.BadAuthRequest("请选择要同步的图片素材")
	}
	resource, err := s.host.Resource(userID, resourceID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("图片素材不存在或无权访问")
	}
	if err != nil {
		return nil, err
	}
	if err := validateSyncResource(resource); err != nil {
		return nil, err
	}
	record, setting, err := s.LoadSetting()
	if err != nil {
		return nil, err
	}
	if !setting.Enabled || setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return nil, kernel.BadAuthRequest("方舟可信素材库尚未配置，请由管理员在方舟素材库设置中填写启用的 IAM AK/SK")
	}
	if _, err := s.EnsureAsset(ctx, userID, resource, record, &setting); err != nil {
		return nil, err
	}
	return &SyncResult{ResourceID: resource.ID, Status: PrivateAssetStatusLive}, nil
}

func validateSyncResource(resource *model.Resource) error {
	if resource.Status != model.ResourceStatusReady {
		return kernel.BadAuthRequest("图片素材尚未上传完成")
	}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(resource.MimeType)), "image/") {
		return kernel.BadAuthRequest("方舟可信素材库当前只支持上传图片素材")
	}
	return nil
}

// EnsureAsset 确保资源在方舟可信素材库中有一条可用绑定，返回方舟素材 ID。
// setting 会被就地更新（DefaultGroupID），以便调用方复用刚创建的素材组。
func (s *Service) EnsureAsset(ctx context.Context, userID string, resource *model.Resource, record *model.SystemSetting, setting *Setting) (string, error) {
	binding, err := s.store.ArkPrivateAssetBinding(resource.ID, setting.ProjectName)
	if err == nil {
		if ShouldResumePolling(binding) {
			// 素材已创建成功，只是旧版 GetAsset 参数错误导致轮询失败；恢复轮询，
			// 不重新上传素材，也不会创建重复的方舟资产。
			binding.Status = PrivateAssetStatusWait
			binding.Error = ""
			if err := s.store.SaveArkPrivateAssetBinding(binding); err != nil {
				return "", err
			}
			return s.waitForAsset(ctx, binding, setting)
		}
		if !ShouldRetryBinding(binding) {
			return s.waitForAsset(ctx, binding, setting)
		}
		// 早期字段解析未识别方舟返回的 Id。仅重试尚未创建素材或素材组的记录，
		// 审核拒绝等真实业务失败仍保持终态，避免重复上传。
		binding.Status = PrivateAssetStatusNew
		binding.Error = ""
		if err := s.store.SaveArkPrivateAssetBinding(binding); err != nil {
			return "", err
		}
	}
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return "", err
		}
		binding = &model.ArkPrivateAssetBinding{
			ID:          s.host.NewID(),
			UserID:      userID,
			ResourceID:  resource.ID,
			ProjectName: setting.ProjectName,
			Status:      PrivateAssetStatusNew,
		}
		created, err := s.store.CreateArkPrivateAssetBinding(binding)
		if err != nil {
			return "", err
		}
		if !created {
			binding, err = s.store.ArkPrivateAssetBinding(resource.ID, setting.ProjectName)
			if err != nil {
				return "", err
			}
			return s.waitForAsset(ctx, binding, setting)
		}
	}

	// 重试时复用已建成的素材组，避免管理员调整配置清空 DefaultGroupID 后重复建组。
	groupID := strings.TrimSpace(binding.AssetGroupID)
	if groupID == "" {
		groupID, err = s.ensureAssetGroup(ctx, record, setting)
		if err != nil {
			return "", s.failBinding(binding, err)
		}
	}
	binding.AssetGroupID = groupID
	resourceURL, err := s.host.ResourceURL(resource, time.Now().Add(time.Hour))
	if err != nil {
		return "", s.failBinding(binding, fmt.Errorf("生成方舟素材临时地址失败：%w", err))
	}
	response, err := CallAPI(ctx, *setting, "CreateAsset", map[string]interface{}{
		"GroupId":     groupID,
		"URL":         resourceURL,
		"AssetType":   "Image",
		"Name":        "ark-private-asset-" + resource.ID,
		"ProjectName": setting.ProjectName,
	})
	if err != nil {
		return "", s.failBinding(binding, fmt.Errorf("上传方舟可信素材失败：%w", err))
	}
	assetID := ResponseField(response, "AssetId", "AssetID", "asset_id", "Id", "ID", "id")
	if assetID == "" {
		return "", s.failBinding(binding, errors.New("方舟素材库没有返回素材 ID"))
	}
	binding.ArkAssetID = assetID
	binding.Status = PrivateAssetStatusWait
	binding.Error = ""
	if err := s.store.SaveArkPrivateAssetBinding(binding); err != nil {
		return "", err
	}
	return s.waitForAsset(ctx, binding, setting)
}

func (s *Service) ensureAssetGroup(ctx context.Context, record *model.SystemSetting, setting *Setting) (string, error) {
	if strings.TrimSpace(setting.DefaultGroupID) != "" {
		return setting.DefaultGroupID, nil
	}
	response, err := CallAPI(ctx, *setting, "CreateAssetGroup", map[string]interface{}{
		"Name":        "ark-private-assets",
		"Description": "自动导入的方舟可信素材",
		"GroupType":   PrivateAssetGroupType,
		"ProjectName": setting.ProjectName,
	})
	if err != nil {
		return "", fmt.Errorf("创建方舟素材组失败：%w", err)
	}
	groupID := ResponseField(response, "GroupId", "GroupID", "group_id", "Id", "ID", "id")
	if groupID == "" {
		return "", errors.New("方舟素材库没有返回素材组 ID")
	}
	setting.DefaultGroupID = groupID
	if record == nil {
		record = &model.SystemSetting{Key: SettingKey}
	}
	if err := s.SaveSetting(record, *setting); err != nil {
		return "", err
	}
	return groupID, nil
}

// ShouldRetryBinding 判断失败的素材绑定能否安全重试。
// 素材组尚未建成（两个 ID 均为空）时任何失败都可重试：网络中断、区域配错、
// 套餐未开通都发生在建组之前，且绝无重复上传风险。素材组已建、素材未建时仅重试
// 创建素材阶段的失败，最坏情况是组内多出一份素材。审核拒绝发生在拿到素材 ID 之后，
// ArkAssetID 非空，天然不会进入重试路径。
func ShouldRetryBinding(binding *model.ArkPrivateAssetBinding) bool {
	if binding == nil || strings.ToLower(strings.TrimSpace(binding.Status)) != PrivateAssetStatusFail || binding.ArkAssetID != "" {
		return false
	}
	if binding.AssetGroupID == "" {
		return true
	}
	return strings.Contains(binding.Error, "上传方舟可信素材失败") || strings.Contains(binding.Error, "方舟素材库没有返回素材 ID")
}

// ShouldResumePolling 判断旧版 GetAsset 参数错误导致的失败能否只恢复轮询。
func ShouldResumePolling(binding *model.ArkPrivateAssetBinding) bool {
	if binding == nil || strings.ToLower(strings.TrimSpace(binding.Status)) != PrivateAssetStatusFail || binding.AssetGroupID == "" || binding.ArkAssetID == "" {
		return false
	}
	return strings.Contains(binding.Error, "MissingParameter.Id")
}

func (s *Service) waitForAsset(ctx context.Context, binding *model.ArkPrivateAssetBinding, setting *Setting) (string, error) {
	deadline := time.Now().Add(PrivateAssetPollLimit)
	for time.Now().Before(deadline) {
		switch strings.ToLower(strings.TrimSpace(binding.Status)) {
		case PrivateAssetStatusLive:
			if strings.TrimSpace(binding.ArkAssetID) == "" {
				return "", errors.New("方舟可信素材记录缺少素材 ID")
			}
			return binding.ArkAssetID, nil
		case PrivateAssetStatusFail:
			return "", fmt.Errorf("方舟可信素材审核失败：%s", defaultString(binding.Error, "请更换拥有使用权的虚拟人物素材后重试"))
		}
		if binding.ArkAssetID != "" {
			response, err := CallAPI(ctx, *setting, "GetAsset", map[string]interface{}{
				"Id":          binding.ArkAssetID,
				"ProjectName": setting.ProjectName,
			})
			if err != nil {
				return "", fmt.Errorf("查询方舟可信素材审核状态失败：%w", err)
			}
			status := strings.ToLower(ResponseField(response, "Status", "status"))
			switch status {
			case "active":
				binding.Status = PrivateAssetStatusLive
				binding.Error = ""
				if err := s.store.SaveArkPrivateAssetBinding(binding); err != nil {
					return "", err
				}
				return binding.ArkAssetID, nil
			case "failed":
				message := ResponseField(response, "ErrorMessage", "Message", "message")
				binding.Status = PrivateAssetStatusFail
				binding.Error = defaultString(message, "方舟未通过素材审核")
				if err := s.store.SaveArkPrivateAssetBinding(binding); err != nil {
					return "", err
				}
				return "", fmt.Errorf("方舟可信素材审核失败：%s", binding.Error)
			case "":
				return "", errors.New("方舟可信素材状态缺失")
			}
		}
		if err := sleepContext(ctx, 2*time.Second); err != nil {
			return "", err
		}
		latest, err := s.store.ArkPrivateAssetBinding(binding.ResourceID, binding.ProjectName)
		if err != nil {
			return "", err
		}
		binding = latest
	}
	return "", errors.New("方舟可信素材审核超时，请稍后重新提交视频任务")
}

func (s *Service) failBinding(binding *model.ArkPrivateAssetBinding, reason error) error {
	binding.Status = PrivateAssetStatusFail
	binding.Error = reason.Error()
	if err := s.store.SaveArkPrivateAssetBinding(binding); err != nil {
		return err
	}
	return reason
}

func sleepContext(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
