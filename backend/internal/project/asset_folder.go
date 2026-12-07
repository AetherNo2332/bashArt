package project

import (
	"errors"
	"strings"

	"yingce/backend/internal/model"
)

// MaxAssetFolderDepth 是资产文件夹树的最大层级；新建、移动与删除都按它校验。
const MaxAssetFolderDepth = 8

// ValidateAssetFolderStyle 收敛文件夹样式；空值使用默认样式。
func ValidateAssetFolderStyle(value string) (string, error) {
	style := strings.TrimSpace(value)
	if style == "" {
		return "glass", nil
	}
	switch style {
	case "glass", "stacked", "midnight", "paper", "cinema", "compact":
		return style, nil
	default:
		return "", errors.New("不支持的文件夹样式")
	}
}

// ValidateAssetFolderTheme 收敛文件夹主题；空值使用默认主题。
func ValidateAssetFolderTheme(value string) (string, error) {
	theme := strings.TrimSpace(value)
	if theme == "" {
		return "aurora", nil
	}
	switch theme {
	case "aurora", "obsidian", "ember", "pearl":
		return theme, nil
	default:
		return "", errors.New("不支持的文件夹主题")
	}
}

// ValidateAssetFolderName 校验文件夹名称；同一父目录内的唯一性由调用方按 NameKey 判断。
func ValidateAssetFolderName(value string) (string, error) {
	name := strings.TrimSpace(value)
	if name == "" {
		return "", errors.New("文件夹名称不能为空")
	}
	if len([]rune(name)) > 60 {
		return "", errors.New("文件夹名称不能超过 60 个字符")
	}
	return name, nil
}

// ValidateAssetFolderParent 校验目标父目录：不能是自身或子目录、不能成环、不能超过层级上限。
func ValidateAssetFolderParent(folders []model.ProjectAssetFolder, folderID string, parentID string) error {
	byID := make(map[string]model.ProjectAssetFolder, len(folders))
	for _, folder := range folders {
		byID[folder.ID] = folder
	}
	ancestorDepth := 0
	currentID := parentID
	seen := make(map[string]struct{}, MaxAssetFolderDepth)
	for currentID != "" {
		if currentID == folderID && folderID != "" {
			return errors.New("文件夹不能移动到自身或其子目录")
		}
		if _, exists := seen[currentID]; exists {
			return errors.New("文件夹目录关系存在循环")
		}
		seen[currentID] = struct{}{}
		current, ok := byID[currentID]
		if !ok {
			return errors.New("父文件夹不存在或不属于当前项目")
		}
		ancestorDepth++
		currentID = current.ParentID
	}
	subtreeHeight := AssetFolderSubtreeHeight(folders, folderID)
	if ancestorDepth+subtreeHeight > MaxAssetFolderDepth {
		return errors.New("文件夹层级不能超过 8 层")
	}
	return nil
}

// AssetFolderSubtreeHeight 返回以 folderID 为根的子树高度；空 ID 表示顶层，高度为 1。
func AssetFolderSubtreeHeight(folders []model.ProjectAssetFolder, folderID string) int {
	if folderID == "" {
		return 1
	}
	maxDepth := 1
	queue := []struct {
		id    string
		depth int
	}{{id: folderID, depth: 1}}
	seen := map[string]struct{}{folderID: {}}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if current.depth > maxDepth {
			maxDepth = current.depth
		}
		for _, folder := range folders {
			if folder.ParentID != current.id {
				continue
			}
			if _, exists := seen[folder.ID]; exists {
				continue
			}
			seen[folder.ID] = struct{}{}
			queue = append(queue, struct {
				id    string
				depth int
			}{id: folder.ID, depth: current.depth + 1})
		}
	}
	return maxDepth
}

// AssetFolderNameExists 判断同一父目录下是否已有同名文件夹（大小写不敏感）。
func AssetFolderNameExists(folders []model.ProjectAssetFolder, parentID string, name string, excludeID string) bool {
	for _, folder := range folders {
		if folder.ID != excludeID && folder.ParentID == parentID && strings.EqualFold(folder.Name, name) {
			return true
		}
	}
	return false
}

// AssetFolderNameKey 是数据库唯一索引使用的名称键。
func AssetFolderNameKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// NextAssetFolderPosition 返回同一父目录下追加文件夹时的位置。
func NextAssetFolderPosition(folders []model.ProjectAssetFolder, parentID string) int {
	position := 0
	for _, folder := range folders {
		if folder.ParentID == parentID && folder.Position >= position {
			position = folder.Position + 1
		}
	}
	return position
}
