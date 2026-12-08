package app

import (
	"fmt"
	"math"
	"math/rand"

	"yingce/backend/internal/canvas/previs"
)

// object_array_add：一次把同一个道具按 一排/方阵/环形/散布 摆 N 个（例如「三栋 12 层楼」）。
// 规则与 web/src/lib/canvas/previs/previs-array.ts 一致：间距缺省为占地+2m，错落只浮动层数/高度类参数。

// cloudAgentPrevisApplyArrayAdd 展开为 N 个独立 prop 对象，ID 为 `${id}-1..N`。
func cloudAgentPrevisApplyArrayAdd(objects *[]map[string]any, operation cloudAgentPrevisPatchOperation, index int) (cloudAgentApprovalPreviewItem, error) {
	config, err := cloudAgentPrevisPrepareArrayAdd(len(*objects), operation)
	if err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	items, err := cloudAgentPrevisBuildArrayItems(*objects, operation, index, config)
	if err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	*objects = items
	return cloudAgentApprovalPreviewItem{Operation: operation.Type, NodeID: operation.ID, NodeTitle: truncateRunes(config.name, cloudAgentPrevisTextLimit), Summary: fmt.Sprintf("批量新增 %d 个《%s》（%s）", config.count, config.name, config.pattern)}, nil
}

type cloudAgentPrevisArrayConfig struct {
	count, columns        int
	pattern, facing, name string
	vary, spacing, yaw    float64
	params                map[string]any
	center                []float64
	seed                  int64
}

func cloudAgentPrevisPrepareArrayAdd(existingCount int, operation cloudAgentPrevisPatchOperation) (cloudAgentPrevisArrayConfig, error) {
	config := cloudAgentPrevisArrayConfig{count: 3, pattern: operation.Pattern, facing: operation.Facing, center: []float64{0, 0, 0}, seed: 1}
	if operation.Kind != "" && operation.Kind != "prop" {
		return config, BadAuthRequest("object_array_add 只支持 kind=prop")
	}
	if operation.Count != nil {
		config.count = *operation.Count
	}
	if config.count < 1 || config.count > previs.ArrayMax {
		return config, BadAuthRequest(fmt.Sprintf("object_array_add count 范围 1-%d", previs.ArrayMax))
	}
	if existingCount+config.count > cloudAgentPrevisMaxObjects {
		return config, BadAuthRequest(fmt.Sprintf("场景对象最多 %d 个；成片建筑请改用 kind=layout", cloudAgentPrevisMaxObjects))
	}
	if config.pattern == "" {
		config.pattern = "line"
	}
	if err := cloudAgentPrevisValidateEnum(config.pattern, "pattern", "line", "grid", "ring", "scatter"); err != nil {
		return config, err
	}
	if config.facing == "" {
		config.facing = "same"
		if config.pattern == "ring" {
			config.facing = "center"
		}
	}
	if err := cloudAgentPrevisValidateEnum(config.facing, "facing", "same", "center", "outward"); err != nil {
		return config, err
	}
	if operation.Vary != nil {
		config.vary = *operation.Vary
	}
	if err := cloudAgentPrevisFiniteInRange(config.vary, "vary", 0, 1); err != nil {
		return config, err
	}
	params, err := previs.NormalizeParams(operation.PropID, nil, operation.Params)
	if err != nil {
		return config, cloudAgentPrevisError(err)
	}
	config.params = params
	config.spacing = previs.ArraySpacing(operation.PropID, params)
	if operation.Spacing != nil {
		config.spacing = *operation.Spacing
	}
	if err := cloudAgentPrevisFiniteInRange(config.spacing, "spacing", 0.2, 500); err != nil {
		return config, err
	}
	return cloudAgentPrevisArrayPlacement(config, operation)
}

func cloudAgentPrevisArrayPlacement(config cloudAgentPrevisArrayConfig, operation cloudAgentPrevisPatchOperation) (cloudAgentPrevisArrayConfig, error) {
	if operation.Columns != nil {
		config.columns = *operation.Columns
	}
	if operation.Position != nil {
		config.center = *operation.Position
	}
	if operation.Rotation != nil {
		if err := cloudAgentPrevisValidateVec3(*operation.Rotation, "rotation"); err != nil {
			return config, err
		}
		config.yaw = (*operation.Rotation)[1]
	}
	if operation.Seed != nil {
		config.seed = int64(*operation.Seed)
	}
	if operation.Name != nil {
		config.name = *operation.Name
	}
	if config.name == "" {
		if prop, ok := cloudAgentPrevisFindProp(operation.PropID); ok {
			config.name = prop.Name
		}
	}
	return config, nil
}

func cloudAgentPrevisBuildArrayItems(objects []map[string]any, operation cloudAgentPrevisPatchOperation, index int, config cloudAgentPrevisArrayConfig) ([]map[string]any, error) {
	random := rand.New(rand.NewSource(config.seed ^ 0x5bd1e995))
	existing := map[string]bool{}
	for _, object := range objects {
		existing[stringValue(object["id"])] = true
	}
	offsets := previs.ArrayOffsets(config.pattern, config.count, config.columns, config.spacing, config.seed)
	items := objects
	for itemIndex, offset := range offsets {
		id := operation.ID
		name := config.name
		if config.count > 1 {
			id = fmt.Sprintf("%s-%d", operation.ID, itemIndex+1)
			name = fmt.Sprintf("%s %d", config.name, itemIndex+1)
		}
		if existing[id] {
			return nil, BadAuthRequest("批量对象 ID 已存在：" + id)
		}
		if err := validateCloudAgentID(id, fmt.Sprintf("operations[%d].id", index), 80); err != nil {
			return nil, err
		}
		yaw := config.yaw
		if config.facing == "center" && (offset[0] != 0 || offset[1] != 0) {
			yaw = math.Atan2(-offset[0], -offset[1])
		} else if config.facing == "outward" && (offset[0] != 0 || offset[1] != 0) {
			yaw = math.Atan2(offset[0], offset[1])
		}
		single := operation
		single.ID = id
		single.Kind = "prop"
		single.Params = cloudAgentPrevisVaryParams(operation.PropID, config.params, config.vary, random)
		if config.vary > 0 && config.params == nil {
			variant := random.Intn(8)
			single.Variant = &variant
		}
		position := []float64{config.center[0] + offset[0], 0, config.center[2] + offset[1]}
		item, _, err := cloudAgentPrevisAddCatalogObject(single, name, position, []float64{0, yaw, 0}, []float64{1, 1, 1})
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		existing[id] = true
	}
	return items, nil
}

func cloudAgentPrevisVaryParams(propID string, params map[string]any, vary float64, random *rand.Rand) map[string]any {
	if params == nil {
		return nil
	}
	next := make(map[string]any, len(params))
	for key, value := range params {
		next[key] = value
	}
	if vary <= 0 {
		return next
	}
	for _, spec := range previs.PropParams[propID] {
		if len(spec.Options) > 0 || !previs.ArrayVaryKeys[spec.Key] {
			continue
		}
		value := numberValue(next[spec.Key], spec.Default) * (1 + (random.Float64()*2-1)*0.45*vary)
		value = math.Min(spec.Max, math.Max(spec.Min, value))
		if spec.Integer {
			value = math.Round(value)
		}
		next[spec.Key] = value
	}
	return next
}
