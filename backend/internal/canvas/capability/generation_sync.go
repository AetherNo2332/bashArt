package capability

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"yingce/backend/internal/canvas/contract"
)

func updatedGenerationSettings(d Descriptor, node, patch map[string]any) (*contract.GenerationSettings, error) {
	if err := validateGenerationModelPatch(d, patch); err != nil {
		return nil, err
	}
	if raw, exists := patch["generationSettings"]; exists {
		encoded, _ := json.Marshal(raw)
		spec, err := contract.Decode(encoded)
		return &spec, err
	}
	if d.GenerationMode == "" {
		return nil, nil
	}
	meta, _ := node["metadata"].(map[string]any)
	raw, exists := meta["generationSettings"]
	if !exists {
		return nil, nil
	}
	if !generationPatchChangesSpec(d, patch) {
		return nil, nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	spec, err := contract.Decode(encoded)
	if err != nil {
		return nil, err
	}
	if text, exists := patch["content"]; exists {
		spec.Prompt, _ = text.(string)
	}
	if value, exists := patch["model"]; exists {
		spec.ModelSelection = generationModelSelection(value)
	}
	spec.Options, err = generationPatchedOptions(spec, patch)
	if err != nil {
		return nil, err
	}
	if err := spec.Validate(); err != nil {
		return nil, err
	}
	return &spec, nil
}

// generationPatchChangesSpec 只认仍然承载生成合同的编辑键。
//
// 选项值不再是节点持久化字段，但 size/seconds 这类平铺键仍是编辑地址：面板、CLI
// edit 和分镜适配器都用它们表达「改哪个选项」。所以它们仍然是合同变更，只是落地
// 位置从节点字段换成了 generationSettings.options。
func generationPatchChangesSpec(d Descriptor, patch map[string]any) bool {
	_ = d
	edits := generationOptionEditKeys()
	for key := range patch {
		if key == "params" || key == "content" || key == "model" {
			return true
		}
		if _, ok := edits[key]; ok {
			return true
		}
	}
	return false
}

// IsGenerationOptionKey 判断暴露面的扁平 key 是否属于设定域。
//
// ratio 是 size 的业务别名：模型协议把比例叫 size，但 agent/前端看到的是 ratio。
// 别名只存在于暴露面到门面的翻译里，不写回画布的平铺镜像。
func IsGenerationOptionKey(key string) bool {
	if key == "ratio" {
		return true
	}
	_, ok := generationOptionEditKeys()[key]
	return ok
}

// WriteGenerationOption 是设定域唯一写入口：patch 的扁平 key 在这里翻译成合同选项，
// 再统一走 mirror 收口。历史平铺键只作为编辑地址存在，不会被持久化为镜像。
func WriteGenerationOption(node map[string]any, key string, value any, mode string) error {
	if key == "ratio" {
		key = "size"
	}
	edits := generationOptionEditKeys()
	edit, ok := edits[key]
	if !ok {
		return fmt.Errorf("不支持的设定域字段 %s", key)
	}
	if !strings.Contains(","+edit.modes+",", ","+mode+",") {
		return fmt.Errorf("字段 %s 不适用于当前生成模式", key)
	}
	meta, _ := node["metadata"].(map[string]any)
	spec := contract.GenerationSettings{Version: contract.GenerationVersion, Mode: mode, TextInputMode: "prompt-only", ReferenceBindings: []contract.ReferenceBinding{}}
	if raw, exists := meta["generationSettings"]; exists {
		encoded, err := json.Marshal(raw)
		if err != nil {
			return err
		}
		spec, err = contract.Decode(encoded)
		if err != nil {
			return err
		}
	}
	patch := map[string]any{key: value}
	options, err := generationPatchedOptions(spec, patch)
	if err != nil {
		return err
	}
	spec.Options = options
	if err := spec.Validate(); err != nil {
		return err
	}
	applyGenerationMirrors(node, spec)
	return nil
}

// optionEditKey 描述一个画布平铺编辑键如何落到合同选项上。
type optionEditKey struct {
	task  string
	modes string
}

// generationOptionEditKeys 把画布平铺编辑键翻译回合同选项。
//
// 平铺键不再是节点持久化的值镜像——写路径最后会把它们删掉，真相只在 generationSettings。
// 键名来自合同冻结快照 LegacyNodeOptionKeys，不在这里另写一份表：新增选项只要在
// 合同里声明，编辑地址与迁移读取会一起跟上。
//
// count 不在快照里，因为它是画布拆单数而不是模型能力，永远不进 generationSettings.options。
func generationOptionEditKeys() map[string]optionEditKey {
	typ := reflect.TypeOf(contract.Options{})
	keys := make(map[string]optionEditKey, len(contract.LegacyNodeOptionKeys))
	for index := 0; index < typ.NumField(); index++ {
		field := typ.Field(index)
		flat, ok := contract.LegacyNodeOptionKeys[field.Name]
		if !ok {
			continue
		}
		keys[flat] = optionEditKey{task: field.Tag.Get("task"), modes: field.Tag.Get("modes")}
	}
	return keys
}

// Convert the editing view into the contract's task-option representation in
// one place, before updating the canonical spec.
//
// 进入 options 的两条路径：参数袋（params）与平铺编辑键。平铺键在这里被翻译成
// task 选项，写路径随后删除节点上的平铺副本，所以不存在第二份持久化真相。
func generationPatchedOptions(spec contract.GenerationSettings, patch map[string]any) (contract.Options, error) {
	config := spec.Options.TaskConfig()
	if value, exists := patch["params"]; exists {
		encoded, err := json.Marshal(value)
		if err != nil {
			return contract.Options{}, err
		}
		config["imageParameters"] = string(encoded)
	}
	for key, edit := range generationOptionEditKeys() {
		value, exists := patch[key]
		if !exists {
			continue
		}
		if !strings.Contains(","+edit.modes+",", ","+spec.Mode+",") {
			continue
		}
		if value == nil || value == "" {
			delete(config, edit.task)
			continue
		}
		config[edit.task] = value
	}
	return contract.OptionsFromTaskConfig(spec.Mode, config)
}

func validateGenerationModelPatch(d Descriptor, patch map[string]any) error {
	if d.GenerationMode == "" {
		return nil
	}
	value, exists := patch["model"]
	if !exists || value == nil {
		return nil
	}
	model, ok := value.(string)
	if !ok {
		return fmt.Errorf("model 必须为字符串")
	}
	if model == "" {
		return nil
	}
	channel, key, found := strings.Cut(model, "::")
	if !found || strings.TrimSpace(channel) == "" || strings.TrimSpace(key) == "" {
		return fmt.Errorf("model 不是有效的内部渠道模型选择")
	}
	return nil
}

func generationModelSelection(value any) *contract.ModelSelection {
	model, _ := value.(string)
	if model == "" {
		return nil
	}
	channel, key, _ := strings.Cut(model, "::")
	return &contract.ModelSelection{Kind: "channel", ChannelID: channel, ModelKey: key}
}

// applyGenerationMirrors 把生成合同写回节点：合同本体、提示词、模型身份和生成模式。
//
// 它同时清掉历史上由 node tag 摊平的选项镜像。节点不再持有这些值，残留的平铺键
// 只会是过期副本；count 不在清理范围内，它仍是决定拆几个 task 的画布字段。
func applyGenerationMirrors(node map[string]any, spec contract.GenerationSettings) {
	mirrors, _ := spec.NodeMetadata()
	metadata, _ := node["metadata"].(map[string]any)
	for _, key := range []string{"logicalModelId", "channelId", "channelModelKey", "model"} {
		delete(metadata, key)
	}
	for _, key := range contract.LegacyNodeOptionKeys {
		delete(metadata, key)
	}
	for key, value := range mirrors {
		if key == "prompt" {
			continue
		}
		if number, ok := value.(int); ok {
			value = float64(number)
		}
		metadata[key] = value
	}
	metadata["generationMode"] = spec.Mode
}
