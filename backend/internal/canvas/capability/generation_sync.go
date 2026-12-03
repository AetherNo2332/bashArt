package capability

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"yingce/backend/internal/canvas/contract"
)

func updatedGenerationSpec(d Descriptor, node, patch map[string]any) (*contract.GenerationSpec, error) {
	if err := validateGenerationModelPatch(d, patch); err != nil {
		return nil, err
	}
	if raw, exists := patch["generationSpec"]; exists {
		encoded, _ := json.Marshal(raw)
		spec, err := contract.Decode(encoded)
		return &spec, err
	}
	if d.GenerationMode == "" {
		return nil, nil
	}
	meta, _ := node["metadata"].(map[string]any)
	raw, exists := meta["generationSpec"]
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

func generationPatchChangesSpec(d Descriptor, patch map[string]any) bool {
	for key := range patch {
		if key == "params" || key == "content" || key == "model" {
			return true
		}
		field, ok := d.PatchFields[key]
		if !ok {
			continue
		}
		for _, nodeKey := range generationOptionNodeFields() {
			if field.Path == "metadata."+nodeKey {
				return true
			}
		}
	}
	return false
}

// Convert the editing view into the contract's task-option representation in
// one place, before updating either the canonical spec or legacy mirrors.
func generationPatchedOptions(spec contract.GenerationSpec, patch map[string]any) (contract.Options, error) {
	config := spec.Options.TaskConfig()
	if value, exists := patch["params"]; exists {
		encoded, err := json.Marshal(value)
		if err != nil {
			return contract.Options{}, err
		}
		config["imageParameters"] = string(encoded)
	}
	typ := reflect.TypeOf(contract.Options{})
	for index := 0; index < typ.NumField(); index++ {
		field := typ.Field(index)
		if !strings.Contains(","+field.Tag.Get("modes")+",", ","+spec.Mode+",") {
			continue
		}
		if value, exists := patch[field.Tag.Get("node")]; exists {
			if value == nil || value == "" {
				delete(config, field.Tag.Get("task"))
			} else {
				config[field.Tag.Get("task")] = value
			}
		}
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

func generationOptionNodeFields() []string {
	typ := reflect.TypeOf(contract.Options{})
	keys := make([]string, 0, typ.NumField())
	for index := 0; index < typ.NumField(); index++ {
		keys = append(keys, typ.Field(index).Tag.Get("node"))
	}
	return keys
}

func applyGenerationMirrors(node map[string]any, spec contract.GenerationSpec) {
	mirrors, _ := spec.NodeMetadata()
	metadata, _ := node["metadata"].(map[string]any)
	for _, key := range []string{"logicalModelId", "channelId", "channelModelKey", "model"} {
		delete(metadata, key)
	}
	for _, key := range generationOptionNodeFields() {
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
