package project

import (
	"errors"

	"yingce/backend/internal/model"
)

// ValidAssetCategory 判断分类是否属于可持久化的资产业务分类。
func ValidAssetCategory(category model.AssetCategory) bool {
	switch category {
	case model.AssetCategoryCharacter, model.AssetCategoryEnvironment, model.AssetCategoryProp,
		model.AssetCategoryMaterial, model.AssetCategoryOther, model.AssetCategoryArk:
		return true
	default:
		return false
	}
}

// AssignableAssetCategory 校验用户请求的目标分类。方舟认证分类只由认证结果写入，
// 已在该分类的素材可以保持原样，但不能把未认证素材手动改成方舟认证。
func AssignableAssetCategory(next model.AssetCategory, current model.AssetCategory) error {
	if !ValidAssetCategory(next) {
		return errors.New("不支持的资产业务分类")
	}
	if next == model.AssetCategoryArk && current != model.AssetCategoryArk {
		return errors.New("方舟认证分类由认证结果自动设置，不能手动选择")
	}
	return nil
}

// ValidShotStatus 判断镜头状态是否属于镜头状态机。
func ValidShotStatus(status string) bool {
	switch status {
	case "draft", "ready", "running", "review", "completed", "failed":
		return true
	default:
		return false
	}
}

// ValidShotAssetRole 判断素材在镜头中的用途是否受支持。
func ValidShotAssetRole(role string) bool {
	switch role {
	case "reference", "start_frame", "end_frame", "keyframe", "storyboard", "output":
		return true
	default:
		return false
	}
}
