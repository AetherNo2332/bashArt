package task

import (
	"errors"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
)

// AdmissionHost 只提供任务准入需要的功能开关判定。
type AdmissionHost interface {
	RequireFeature(name string) error
}

// IsVideoTaskType 统一视频任务前缀判定。
func IsVideoTaskType(taskType string) bool {
	return strings.HasPrefix(taskType, "canvas_video") || strings.HasPrefix(taskType, "video_")
}

// RequireGenerationFeatures 只做通用工作台/媒体功能门槛。电商项目归属、
// 电商专属开关以及 metadata 解释都留在消费端组合根；task 核心不再读取
// metadata.ecommerceProjectId。ownedEcommerce 由组合根用已归属的项目事实
// 计算后传入，task 不自行推断。
func RequireGenerationFeatures(host AdmissionHost, taskType, workbenchKind string, ownedEcommerce bool, input map[string]any) error {
	if host == nil {
		return errors.New("task admission host unavailable")
	}
	if workbenchKind == "" {
		workbenchKind = WorkbenchKind(input, taskType)
	}
	if !ownedEcommerce && workbenchKind == "" {
		return nil
	}
	// provider 按 mode 分派；type 与持久化 kind 是额外证据，防止错配请求削弱媒体准入。
	if IsVideoTaskType(taskType) || stringValue(input["mode"]) == "video" || workbenchKind == model.WorkbenchKindVideo {
		return host.RequireFeature(platform.FeatureVideoWorkbench)
	}
	if taskType == "canvas_image" || stringValue(input["mode"]) == "image" || workbenchKind == model.WorkbenchKindImage {
		return host.RequireFeature(platform.FeatureImageWorkbench)
	}
	return nil
}
