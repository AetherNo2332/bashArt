package mediaflow

import (
	"fmt"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/kernel"
)

func validateMediaShape(a Args) error {
	if a.Intent != "" && a.Intent != "create" && a.Intent != "new_version" {
		return kernel.BadAuthRequest("intent 必须是 create 或 new_version")
	}
	a.Mode = strings.ToLower(strings.TrimSpace(a.Mode))
	if !cloudAgentGenerationModeSupported(a.Mode) {
		return kernel.BadAuthRequest("生成模式当前不受 Agent 支持")
	}
	for _, check := range []func(Args) error{validateSnapshot, validateMediaIDs, validateMediaPrompt, validateMediaMode, validateMediaReferenceIDs} {
		if err := check(a); err != nil {
			return err
		}
	}
	return nil
}

func validateSnapshot(a Args) error {
	if a.SnapshotHash == "" {
		return kernel.BadAuthRequest("缺少画布快照，请先读取当前画布")
	}
	if len(a.SnapshotHash) != 64 {
		return kernel.BadAuthRequest("画布快照无效，请重新读取当前画布")
	}
	for _, r := range a.SnapshotHash {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return kernel.BadAuthRequest("画布快照无效，请重新读取当前画布")
		}
	}
	return nil
}
func validateMediaIDs(a Args) error {
	if err := validateCloudAgentID(a.NodeID, "生成节点 ID", 80); err != nil {
		return err
	}
	if a.SourceNodeID != "" {
		if err := validateCloudAgentID(a.SourceNodeID, "来源节点 ID", 80); err != nil {
			return err
		}
	}
	for _, id := range a.ReferenceNodeIDs {
		if err := validateCloudAgentID(id, "参考节点 ID", 80); err != nil {
			return err
		}
	}
	if len(a.ReferenceTransientIDs) > 4 {
		return kernel.BadAuthRequest("临时参考图最多 4 个")
	}
	for _, id := range a.ReferenceTransientIDs {
		if err := validateCloudAgentID(id, "临时参考图 ID", 120); err != nil {
			return err
		}
	}
	return nil
}
func validateMediaPrompt(a Args) error {
	if strings.TrimSpace(a.Prompt) == "" {
		return kernel.BadAuthRequest("生成提示词不能为空")
	}
	if strings.TrimSpace(a.Title) == "" || utf8.RuneCountInString(a.Title) > 240 {
		return kernel.BadAuthRequest("生成节点标题不能为空且不能超过 240 个字符")
	}
	if utf8.RuneCountInString(a.Prompt) > 16000 {
		return kernel.BadAuthRequest(fmt.Sprintf("提示词共%d字符，超过16000字符上限；请先告知用户，不要擅自删改关键内容", utf8.RuneCountInString(a.Prompt)))
	}
	return nil
}
func validateMediaMode(a Args) error {
	mode := a.Mode
	if (mode == "image" || mode == "video") && strings.TrimSpace(a.Size) == "" {
		return kernel.BadAuthRequest("请填写模型支持的具体画幅；用户授权默认时沿用参考图比例或目录默认画幅，无需重复询问")
	}
	if a.Duration < 0 {
		return kernel.BadAuthRequest("生成时长不能为负数")
	}
	switch mode {
	case "video":
		if a.Duration == 0 {
			return kernel.BadAuthRequest("视频生成必须明确 durationSeconds")
		}
	case "image", "audio":
		if a.Duration != 0 {
			return kernel.BadAuthRequest("只有视频生成允许设置 durationSeconds")
		}
		if a.VideoGenerateAudio != nil {
			return kernel.BadAuthRequest("videoGenerateAudio 仅适用于视频生成")
		}
	}
	return nil
}
func validateMediaReferenceIDs(a Args) error {
	if len(a.ReferenceNodeIDs) > 16 {
		return kernel.BadAuthRequest("参考节点最多 16 个")
	}
	if a.SourceNodeID != "" {
		for _, id := range a.ReferenceNodeIDs {
			if id == a.SourceNodeID {
				return kernel.BadAuthRequest("sourceNodeId 与 referenceNodeIds 不能重复；参考图片、视频、音频请仅保留在 referenceNodeIds 并清空 sourceNodeId，文本镜头节点则仅放 sourceNodeId")
			}
		}
	}
	return nil
}

func validateCloudAgentMediaArgs(a Args, state *mediaState) error {
	if err := validateMediaShape(a); err != nil {
		return err
	}
	mode := strings.ToLower(strings.TrimSpace(a.Mode))
	if state == nil {
		return kernel.BadAuthRequest("Agent 状态无效")
	}
	if state.Request.Budget.MaxGenerationTasks > 0 && (state.Request.Budget.MaxGenerationTasks-state.Generations) <= 0 {
		return kernel.BadAuthRequest("已达到本轮媒体生成次数上限")
	}
	if mode == "video" && state.Request.Budget.MaxVideoSeconds > 0 && state.VideoSeconds > state.Request.Budget.MaxVideoSeconds-a.Duration {
		return kernel.BadAuthRequest("已超过本轮视频时长预算")
	}
	return nil
}
