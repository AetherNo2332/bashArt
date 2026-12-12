package canvasruntime

import (
	"encoding/json"
	"testing"
)

// cloudAgentImageSpecOptions 把云端 Agent 的图片生成合同投影成节点实际持久化的形状。
//
// 走的是生产路径：cloudAgentGenerationSettings -> NodeMetadata，不是手拼 map。这样断言的是
// 「后端真正写进 metadata.generationSettings 的 options」。
func cloudAgentImageSpecOptions(t *testing.T, resolvedConfig map[string]any) map[string]any {
	t.Helper()
	spec, err := cloudAgentGenerationSettings(GenerationSettingsInput{
		Mode: "image", Prompt: "draft",
		ChannelID: "channel", ChannelModelKey: "model",
		Size: "1:1", Quality: "high", ImageResolution: "2k",
	}, nil, resolvedConfig)
	if err != nil {
		t.Fatalf("生成合同构建失败: %v", err)
	}
	metadata, err := spec.NodeMetadata()
	if err != nil {
		t.Fatalf("NodeMetadata 失败: %v", err)
	}
	encoded, err := json.Marshal(metadata["generationSettings"])
	if err != nil {
		t.Fatalf("序列化 generationSettings 失败: %v", err)
	}
	var stored struct {
		Options map[string]any `json:"options"`
	}
	if err := json.Unmarshal(encoded, &stored); err != nil {
		t.Fatalf("反序列化 generationSettings 失败: %v", err)
	}
	return stored.Options
}

// TestCloudAgentImageSpecOptionsExcludeCanvasCount 守住跨语言合同口径：count 是画布拆单数，
// 只由节点 metadata.count 承载，绝不进入 generationSettings.options。
//
// 背景：前端合同字段表（GENERATION_OPTION_FIELDS）由后端目录派生，count 已因
// ContractField=false 从该表消失；前端 validateGenerationSettings 对 options 做严格白名单校验，
// 因此后端只要写出 options.count，读到该节点的画布热路径就会整条抛错。
//
// 两条写入路径都要覆盖：本地默认（resolvedConfig 为空）与写回路径（admission 按插件声明的
// 默认值回填 count 后作为 resolvedConfig 传回）。后者是真实写回顺序，只断言前者会漏掉缺陷。
func TestCloudAgentImageSpecOptionsExcludeCanvasCount(t *testing.T) {
	for name, resolved := range map[string]map[string]any{
		"local-default":      nil,
		"resolved-writeback": {"size": "1:1", "quality": "high", "imageResolution": "2k", "count": "1"},
	} {
		t.Run(name, func(t *testing.T) {
			options := cloudAgentImageSpecOptions(t, resolved)
			if _, exists := options["count"]; exists {
				t.Fatalf("count 不应进入 generationSettings.options：%#v", options)
			}
		})
	}
}

// TestCloudAgentImageSpecOptionsKeepModelChoices 与上一条配对：剔除 count 不能顺手清掉真正
// 属于模型能力的选项，否则合同会变成「什么都没存」的另一种错误。
func TestCloudAgentImageSpecOptionsKeepModelChoices(t *testing.T) {
	options := cloudAgentImageSpecOptions(t, map[string]any{"size": "1:1", "quality": "high", "imageResolution": "2k", "count": "1"})
	for key, want := range map[string]any{"size": "1:1", "quality": "high", "imageResolution": "2k"} {
		if options[key] != want {
			t.Fatalf("options[%q] = %#v, 期望 %#v（完整 options：%#v）", key, options[key], want, options)
		}
	}
}
