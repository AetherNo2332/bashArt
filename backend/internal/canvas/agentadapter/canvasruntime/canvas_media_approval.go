package canvasruntime

import (
	"fmt"
	"strings"
)

func MediaApprovalPreview(input MediaApprovalInput, modelName string) cloudAgentApprovalPreview {
	args := input
	descriptor, _ := cloudAgentNodeCapabilityForGenerationMode(args.Mode)
	nodeTitle := truncateRunes(strings.TrimSpace(args.Title), 120)
	if input.CurrentTitle != "" {
		nodeTitle = truncateRunes(input.CurrentTitle, 120)
	}
	if nodeTitle == "" {
		nodeTitle = "未命名" + descriptor.Label
	}
	details := make([]string, 0, 6)
	if modelName != "" {
		details = append(details, "模型："+truncateRunes(modelName, 120))
	}
	if len(args.ReferenceNodeIDs) > 0 {
		details = append(details, fmt.Sprintf("参考素材：%d 个", len(args.ReferenceNodeIDs)))
	} else {
		details = append(details, "不引用画布媒体资产")
	}
	if args.Duration > 0 {
		details = append(details, fmt.Sprintf("时长：%d 秒", args.Duration))
	}
	if args.Size != "" {
		details = append(details, "画幅："+truncateRunes(args.Size, 40))
	}
	if args.Quality != "" {
		details = append(details, "质量："+truncateRunes(args.Quality, 40))
	}
	if args.VideoGenerateAudio != nil {
		value := "关闭"
		if *args.VideoGenerateAudio {
			value = "开启"
		}
		details = append(details, "音频："+value)
	}
	title, description, summary := "确认生成"+descriptor.Label, descriptor.Label+"草稿已准备。批准后提交生成，完成后显示结果。", "生成"+descriptor.Label+"《"+nodeTitle+"》"
	if args.Intent == "new_version" {
		title = "确认生成新版本"
		description = "生成期间继续使用旧版本。完成后采用新版本；期间的手动选择优先。"
		details = append([]string{input.CurrentVersion + " → 新版本"}, details...)
		if len(input.Consumers) > 0 {
			details = append(details, "后续引用："+strings.Join(input.Consumers, "、"))
		}
		summary = "为《" + nodeTitle + "》生成新版本"
	}
	return cloudAgentApprovalPreview{
		Kind: "media_generation", Title: title,
		Description: description,
		Items: []cloudAgentApprovalPreviewItem{{
			Operation: "generate_media", NodeID: args.NodeID, NodeTitle: nodeTitle,
			NodeType: descriptor.Type, NodeTypeLabel: descriptor.Label, Details: details,
			Summary: summary,
		}},
	}
}
