package mediaflow

import (
	"encoding/json"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/kernel"
)

func validateCloudAgentMediaReferences(mode string, refs map[string]any) error {
	imageCount := lenAnySlice(refs["referenceImages"])
	videoCount := lenAnySlice(refs["referenceVideos"])
	audioCount := lenAnySlice(refs["referenceAudios"])
	switch mode {
	case "image":
		if videoCount > 0 || audioCount > 0 {
			return kernel.BadAuthRequest("图片生成仅支持图片参考资产")
		}
	case "audio":
		if videoCount > 0 {
			return kernel.BadAuthRequest("音频生成不能使用参考视频")
		}
		if imageCount > 0 && audioCount > 0 {
			return kernel.BadAuthRequest("参考图片和参考音频不能同时使用")
		}
		if imageCount > 1 {
			return kernel.BadAuthRequest("音频生成最多使用 1 张参考图片")
		}
		if audioCount > 3 {
			return kernel.BadAuthRequest("音频生成最多使用 3 段参考音频")
		}
	case "video":
		// Video reference admission is completed against the selected model's
		// capability contract by CreateTask. Do not guess a provider operation here.
	default:
		return kernel.BadAuthRequest("生成模式尚未实现媒体任务适配器")
	}
	return nil
}

func lenAnySlice(value any) int {
	switch items := value.(type) {
	case []any:
		return len(items)
	case []map[string]any:
		return len(items)
	default:
		return 0
	}
}

func cloudAgentMediaOperation(mode string, refs map[string]any) string {
	return cp.DeriveOperation(cp.Capability(mode), "", cp.ReferencesFromTaskInput(refs))
}

type ReferenceAdapter struct {
	PayloadField string
	MIMEMajor    string
}

func ReferenceDescriptor(raw json.RawMessage) (json.RawMessage, ReferenceAdapter, error) {
	node, err := object(raw)
	if err != nil {
		return nil, ReferenceAdapter{}, err
	}
	descriptor, known := cloudAgentNodeCapabilityForNode(node)
	if !known || !descriptor.Connection.CanReference || descriptor.InputKind == "" {
		return nil, ReferenceAdapter{}, kernel.BadAuthRequest("该节点不能作为媒体参考资产")
	}
	descriptorRaw, err := json.Marshal(descriptor)
	if err != nil {
		return nil, ReferenceAdapter{}, err
	}
	switch descriptor.InputKind {
	case "image":
		return descriptorRaw, ReferenceAdapter{PayloadField: "referenceImages", MIMEMajor: "image"}, nil
	case "video":
		return descriptorRaw, ReferenceAdapter{PayloadField: "referenceVideos", MIMEMajor: "video"}, nil
	case "audio":
		return descriptorRaw, ReferenceAdapter{PayloadField: "referenceAudios", MIMEMajor: "audio"}, nil
	default:
		return nil, ReferenceAdapter{}, kernel.BadAuthRequest("该节点的参考输入类型尚未接入媒体生成")
	}
}
