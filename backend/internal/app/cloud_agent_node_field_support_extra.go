package app

// P1 投影读写的少量辅助：只补 4AI 命令面缺失的纯函数，不引入第二套字段声明。
import (
	"sort"
	"strings"

	"yingce/backend/internal/repository"
)

// sortedCanvasPatchKeys 让补丁应用与回执顺序稳定：map 遍历顺序不进回执。
func sortedCanvasPatchKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// cloudAgentNodeByID 在节点列表里按 ID 定位，与 4AI 其余写路径同一口径。
func cloudAgentNodeByID(nodes []map[string]any, id string) map[string]any {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	for _, node := range nodes {
		if strings.TrimSpace(stringValue(node["id"])) == id {
			return node
		}
	}
	return nil
}

// canvasNodeGenerationOptionsForWrite 取（必要时创建）generationSpec.options 容器。
func canvasNodeGenerationOptionsForWrite(node map[string]any) map[string]any {
	metadata, ok := node["metadata"].(map[string]any)
	if !ok {
		metadata = map[string]any{}
		node["metadata"] = metadata
	}
	spec, ok := metadata["generationSpec"].(map[string]any)
	if !ok {
		spec = map[string]any{}
		metadata["generationSpec"] = spec
	}
	options, ok := spec["options"].(map[string]any)
	if !ok {
		options = map[string]any{}
		spec["options"] = options
	}
	return options
}

// transitionCanvasNodeGenerationSpec 是模型切换后的 options 归一接线。
//
// 4AI 收敛版：不重放 shortplay 那一整套 generationDefaultsCandidate 候选栈，
// 只用同一份 canvasNodeFieldProjection 按新模型的 v3 口径（selectionId 派生展示名）
// 重算比例；能力未知时保持原值，不改 prompt / model / 参考绑定。
func transitionCanvasNodeGenerationSpec(repo *repository.Repository, userID string, node map[string]any) (bool, error) {
	mode := canvasNodeGenerationMode(node)
	if mode != "image" && mode != "video" {
		return false, nil
	}
	if _, ok := cloudAgentNodeCapabilityForNode(node); !ok {
		return false, nil
	}
	projection := newCanvasNodeFieldProjection(repo, userID)
	raw, _ := canvasNodeStoredSize(node)
	// Pixel presets are execution values owned by the generation contract.
	// A model switch must not reinterpret them as Agent-authored ratios.
	if raw == "" || !strings.Contains(raw, ":") {
		return false, nil
	}
	normalized, err := projection.aspectRatioWrite(node, raw)
	if err != nil {
		normalized = ""
	}
	descriptor, _ := cloudAgentNodeCapabilityForNode(node)
	if err := descriptor.ApplyPatch(node, map[string]any{"size": normalized}); err != nil {
		return false, err
	}
	return true, nil
}
