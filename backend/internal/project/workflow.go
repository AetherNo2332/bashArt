// Package project 是项目工作区的业务域：项目、单元、镜头、资产树与制作工作流的规则。
//
// 本包只包含与持久化无关的判定与投影：状态机、分类与层级校验、镜头与素材角色、
// 角色设定负载和资产预览。查询、权限与事务编排仍在组合根，通过窄端口逐步迁入。
package project

import (
	"errors"
	"strings"

	"yingce/backend/internal/model"
)

// 内置短剧制作工作流的标识与版本；模板内容变化时提升版本。
const (
	BuiltinShortDramaWorkflowKey     = "short-drama-production"
	BuiltinShortDramaWorkflowVersion = 2
)

// WorkflowStepDefinition 是内置工作流的一步定义，随模板版本一起持久化。
type WorkflowStepDefinition struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// BuiltinShortDramaSteps 是内置短剧工作流的固定步骤顺序。
var BuiltinShortDramaSteps = []WorkflowStepDefinition{
	{Key: "story", Name: "剧情与章节"},
	{Key: "assets", Name: "资产拆分"},
	{Key: "storyboard", Name: "分镜脚本"},
	{Key: "previz", Name: "黑白动作预演"},
	{Key: "video", Name: "视频生成"},
	{Key: "delivery", Name: "交付与打包"},
}

// ValidWorkflowStepStatus 判断状态是否属于工作流步骤状态机。
func ValidWorkflowStepStatus(status model.WorkflowStepStatus) bool {
	switch status {
	case model.WorkflowStepStatusPending, model.WorkflowStepStatusReady, model.WorkflowStepStatusRunning,
		model.WorkflowStepStatusReview, model.WorkflowStepStatusCompleted, model.WorkflowStepStatusFailed,
		model.WorkflowStepStatusSkipped:
		return true
	default:
		return false
	}
}

// CanTransitionWorkflowStep 是步骤状态机的唯一转移表；相同状态视为允许（幂等重放）。
func CanTransitionWorkflowStep(current model.WorkflowStepStatus, next model.WorkflowStepStatus) bool {
	if current == next {
		return true
	}
	allowed := map[model.WorkflowStepStatus]map[model.WorkflowStepStatus]bool{
		model.WorkflowStepStatusPending:   {model.WorkflowStepStatusReady: true, model.WorkflowStepStatusSkipped: true},
		model.WorkflowStepStatusReady:     {model.WorkflowStepStatusRunning: true, model.WorkflowStepStatusSkipped: true},
		model.WorkflowStepStatusRunning:   {model.WorkflowStepStatusReview: true, model.WorkflowStepStatusCompleted: true, model.WorkflowStepStatusFailed: true},
		model.WorkflowStepStatusReview:    {model.WorkflowStepStatusRunning: true, model.WorkflowStepStatusCompleted: true, model.WorkflowStepStatusFailed: true},
		model.WorkflowStepStatusFailed:    {model.WorkflowStepStatusReady: true, model.WorkflowStepStatusRunning: true},
		model.WorkflowStepStatusCompleted: {model.WorkflowStepStatusRunning: true},
		model.WorkflowStepStatusSkipped:   {model.WorkflowStepStatusReady: true},
	}
	return allowed[current][next]
}

// WorkflowArtifactType 返回步骤产出物类型；不产出可登记产物的步骤返回空串。
func WorkflowArtifactType(stepKey string) string {
	switch strings.TrimSpace(stepKey) {
	case "storyboard":
		return "storyboard"
	case "previz":
		return "action_board"
	case "video":
		return "video"
	case "delivery":
		return "delivery"
	default:
		return ""
	}
}

// ValidProjectStatus 只接受活跃与归档两种项目状态。
func ValidProjectStatus(status model.ProjectStatus) bool {
	return status == model.ProjectStatusActive || status == model.ProjectStatusArchived
}

// NormalizeDefaultModel 收敛项目默认模型标识；空值表示未设置。
func NormalizeDefaultModel(value string) (string, error) {
	modelRef := strings.TrimSpace(value)
	if len(modelRef) > 500 {
		return "", errors.New("项目默认模型标识过长")
	}
	return modelRef, nil
}
