package app

import (
	"errors"
	"strings"

	"gorm.io/gorm"

	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

// requireTaskGenerationFeatures 组合通用媒体功能门槛与电商专属事实。
// 电商归属只来自显式 ProjectID 对当前用户的解析；task 核心不读取
// metadata，metadata 只能收紧准入，不能授予能力。
func (s *Service) requireTaskGenerationFeatures(userID, projectID, taskType, operation, workbenchKind string, input map[string]any) error {
	owned, err := s.taskEcommerceProjectOwned(userID, projectID)
	if err != nil {
		return err
	}
	if taskMetadataSource(input) == "ecommerce-agent" && !owned {
		return taskRuleError(&taskmod.LifecycleError{Status: 400, Code: 400, Message: "电商任务必须关联当前用户的电商项目"})
	}
	if owned {
		if err := s.Platform().RequireFeature(FeatureEcommerce); err != nil {
			return err
		}
		if taskRequiresVideoGate(taskType, workbenchKind, input) {
			if err := s.Platform().RequireFeature(FeatureEcommerceVideo); err != nil {
				return err
			}
		}
	}
	return taskRuleError(taskmod.RequireGenerationFeatures(admissionHost{service: s}, taskType, workbenchKind, owned, input))
}

// admissionHost 只把功能开关接到 task 的通用准入端口。电商归属与电商
// 专属开关在 requireTaskGenerationFeatures 里用显式项目事实判定。
type admissionHost struct{ service *Service }

func (h admissionHost) RequireFeature(name string) error {
	return h.service.Platform().RequireFeature(name)
}

// taskMetadataSource 只用于收紧准入：来源声明为电商时必须绑定已归属的
// 电商项目。它不是授权依据，不能凭 metadata 授予任何能力。
func taskMetadataSource(input map[string]any) string {
	metadata, _ := input["metadata"].(map[string]any)
	return stringValue(metadata["source"])
}

// taskRequiresVideoGate 与 task 核心使用同一组视频判定证据，避免准入和
// 实际执行对“这是不是视频任务”产生分歧。
func taskRequiresVideoGate(taskType, workbenchKind string, input map[string]any) bool {
	kind := workbenchKind
	if kind == "" {
		kind = taskmod.WorkbenchKind(input, taskType)
	}
	return taskmod.IsVideoTaskType(taskType) || stringValue(input["mode"]) == "video" || kind == model.WorkbenchKindVideo
}

// taskEcommerceProjectOwned 只认显式 ProjectID：能按当前用户读到的电商
// 项目才算已归属。其他项目的 ID 是普通项目标识，不授予电商能力；读取
// 失败也不会把任务升级成电商任务。
func (s *Service) taskEcommerceProjectOwned(userID, projectID string) (bool, error) {
	id := strings.TrimSpace(projectID)
	if id == "" {
		return false, nil
	}
	if _, err := s.repo.EcommerceProject(userID, id); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// requireOwnedEcommerceProject 用于调用方已经明确声明“这是电商项目”的
// 入口（例如工作台 EcommerceProjectID）。此时不存在的项目必须拒绝，
// 不能悄悄降级成普通项目。
func (s *Service) requireOwnedEcommerceProject(userID, projectID string) error {
	id := strings.TrimSpace(projectID)
	if id == "" {
		return BadAuthRequest("必须指定电商项目")
	}
	if _, err := s.repo.EcommerceProject(userID, id); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return NotFound("电商项目不存在")
		}
		return err
	}
	return nil
}
