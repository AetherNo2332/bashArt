package canvasruntime

import (
	"strings"
	"yingce/backend/internal/canvas/contract"
)

func cloudAgentGenerationSettings(a GenerationSettingsInput, refs map[string]any, resolvedConfig map[string]any) (contract.GenerationSettings, error) {
	selection := &contract.ModelSelection{Kind: "channel", ChannelID: a.ChannelID, ModelKey: a.ChannelModelKey}
	if a.LogicalModelID != "" {
		selection = &contract.ModelSelection{Kind: "logical", LogicalModelID: a.LogicalModelID}
	}
	options := contract.Options{}
	if a.Mode == "image" || a.Mode == "video" {
		// A blank option means "use the selected model's declared default". Do
		// not turn absence into an explicit empty value: task admission is where
		// the model capability contract resolves defaults and validates support.
		if strings.TrimSpace(a.Size) != "" {
			options.Size = &a.Size
		}
	}
	if a.Mode == "video" {
		if a.Duration > 0 {
			options.DurationSeconds = &a.Duration
		}
		options.GenerateAudio = a.VideoGenerateAudio
		if a.Quality != "" {
			options.Resolution = &a.Quality
		}
	} else if a.Mode == "image" {
		cloudAgentApplyImageGenerationOptions(&options, a)
	}
	if resolvedConfig != nil {
		config := options.TaskConfig()
		for key, value := range resolvedConfig {
			config[key] = value
		}
		// 写回路径拿到的任务配置必然带 count：admission 按插件声明的默认值回填了它。
		// 但 count 是画布拆单数，不是模型能力选项，不属于 generationSettings.options，
		// 因此回填合同前显式剔除，否则已存节点仍会带上前端合同字段表里没有的键。
		delete(config, "count")
		var err error
		options, err = contract.OptionsFromTaskConfig(a.Mode, config)
		if err != nil {
			return contract.GenerationSettings{}, err
		}
	}
	byID := map[string]contract.ReferenceBinding{}
	for _, media := range []struct{ field, kind string }{{"referenceImages", "image"}, {"referenceVideos", "video"}, {"referenceAudios", "audio"}} {
		for _, ref := range creationMaps(refs[media.field]) {
			id := stringValue(ref["id"])
			binding := contract.ReferenceBinding{ID: "node:" + id, NodeID: id, MediaType: media.kind, Role: "reference", Resolution: "latest"}
			if key := stringValue(ref["storageKey"]); strings.HasPrefix(key, "resource:") {
				binding.ResourceID = strings.TrimPrefix(key, "resource:")
			}
			byID[id] = binding
		}
	}
	bindings := []contract.ReferenceBinding{}
	for _, id := range a.ReferenceNodeIDs {
		binding, exists := byID[id]
		if !exists {
			return contract.GenerationSettings{}, BadAuthRequest("生成引用未解析，不能保存不完整生成规格")
		}
		binding.Order = len(bindings)
		bindings = append(bindings, binding)
	}
	for _, id := range a.ReferenceTransientIDs {
		bindings = append(bindings, contract.ReferenceBinding{ID: "transient:" + id, TransientID: id, MediaType: "image", Role: "reference", Order: len(bindings), Resolution: "snapshot"})
	}
	if a.SourceNodeID != "" {
		bindings = append(bindings, contract.ReferenceBinding{ID: "node:" + a.SourceNodeID, NodeID: a.SourceNodeID, MediaType: "text", Role: "source-text", Order: len(bindings), Resolution: "latest"})
	}
	if a.ResolvedBindings != nil {
		bindings = append([]contract.ReferenceBinding{}, a.ResolvedBindings...)
		for i := range bindings {
			if resolved, ok := byID[bindings[i].NodeID]; ok {
				bindings[i].ResourceID = resolved.ResourceID
			}
		}
	}
	spec := contract.GenerationSettings{Version: contract.GenerationVersion, Mode: a.Mode, Prompt: a.Prompt, ModelSelection: selection, Options: options, ReferenceBindings: bindings, TextInputMode: "prompt-only"}
	return spec, spec.Validate()
}

// count 是画布拆单数，由节点 metadata.count 承载：画布按它拆出多个独立 task。
// 它不是模型能力选项，因此不能写进 generationSettings.options —— 前端的合同字段表
// （GENERATION_OPTION_FIELDS）已不含 count，多出的键会让整张节点读取失败。
func cloudAgentApplyImageGenerationOptions(options *contract.Options, a GenerationSettingsInput) {
	if a.Quality != "" {
		options.Quality = &a.Quality
	}
	if resolution := strings.TrimSpace(a.ImageResolution); resolution != "" {
		options.ImageResolution = &resolution
	}
}
