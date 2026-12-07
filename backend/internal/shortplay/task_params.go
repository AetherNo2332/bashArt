package shortplay

import (
	"sort"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

// 任务参数组装：短剧 job 提交给任务控制面的 prompt / config / input / metadata 形状。
//
// 只组装短剧私有内容；任务提交、准入、计费、渠道选择与唤醒执行器仍由调用方的
// 任务服务完成。渠道选择写进 config 的键名与准入侧约定一致。

// TaskMetadata 是短剧任务 input.metadata 的固定字段。
type TaskMetadata struct {
	Source          string
	DomainProjectID string
	ShortplayID     string
	JobID           string
	AssetID         int
}

// Map 输出 metadata 对象；空字段不写入，避免把空身份当成可信绑定。
func (m TaskMetadata) Map() map[string]any {
	value := map[string]any{}
	if source := strings.TrimSpace(m.Source); source != "" {
		value["source"] = source
	}
	if projectID := strings.TrimSpace(m.DomainProjectID); projectID != "" {
		value["domainProjectId"] = projectID
	}
	if shortplayID := strings.TrimSpace(m.ShortplayID); shortplayID != "" {
		value["shortplayId"] = shortplayID
	}
	if jobID := strings.TrimSpace(m.JobID); jobID != "" {
		value["shortplayJobId"] = jobID
	}
	if m.AssetID > 0 {
		value["assetId"] = m.AssetID
	}
	return value
}

// ExtractTaskInput 组装资产提取的 input。config 同时写 systemPrompt 与渠道选择：
// 渠道模型只有 channelId + modelKey，缺了准入会判「必须指定系统渠道和模型」。
func ExtractTaskInput(choice ModelChoice, metadata TaskMetadata, thinkingLevel string, maxOutputTokens int) map[string]any {
	config := map[string]any{"systemPrompt": ExtractSystemPrompt}
	ApplyChannelSelection(config, choice)
	return map[string]any{
		"config": config,
		"mode":   "text",
		// 资产提取要一次读完整部正文，固定高档位思考。
		"textOptions": map[string]any{
			"stream":          true,
			"thinkingLevel":   thinkingLevel,
			"maxOutputTokens": maxOutputTokens,
		},
		"metadata": metadata.Map(),
	}
}

// AssetImageTaskInput 组装参考图任务的 input。config 由调用方按图片模型规格算好
// （count / ratio / resolution），这里只补渠道选择与短剧身份。
func AssetImageTaskInput(choice ModelChoice, prompt string, config map[string]any, metadata TaskMetadata) map[string]any {
	if config == nil {
		config = map[string]any{}
	}
	ApplyChannelSelection(config, choice)
	return map[string]any{
		"config": config, "mode": "image", "prompt": prompt,
		"metadata": metadata.Map(),
	}
}

// AssetAudioTaskInput 组装音色样本任务的 input。
func AssetAudioTaskInput(choice ModelChoice, prompt string, metadata TaskMetadata) map[string]any {
	config := map[string]any{"audioFormat": "mp3"}
	ApplyChannelSelection(config, choice)
	return map[string]any{
		"config": config, "mode": "audio", "prompt": prompt,
		"metadata": metadata.Map(),
	}
}

// AssetHints 把现有资产压成提示词清单身份行（id/kind/name/aliases）。
func AssetHints(rows []model.ShortplayAsset) []AssetHint {
	hints := make([]AssetHint, 0, len(rows))
	for _, row := range rows {
		hints = append(hints, AssetHint{
			ID:      row.ID,
			Kind:    row.Kind,
			Name:    row.Name,
			Aliases: SplitAliasesJSON(row.AliasesJSON),
		})
	}
	return hints
}

// EpisodeAssetIDs 取出「这一集绑定了」的资产序号：按计划行里的分集绑定判断。
func EpisodeAssetIDs(rows []model.ShortplayAsset, episodeNumber int) []int {
	ids := make([]int, 0, len(rows))
	for _, row := range rows {
		for _, number := range SplitEpisodeNumbersJSON(row.EpisodeNumbersJSON) {
			if number == episodeNumber {
				ids = append(ids, row.ID)
				break
			}
		}
	}
	return MergeInts(nil, ids)
}

// MergeInts 合并两组项目内整数序号：去重、丢非正数、升序。
func MergeInts(existing, incoming []int) []int {
	seen := make(map[int]struct{}, len(existing)+len(incoming))
	result := make([]int, 0, len(existing)+len(incoming))
	for _, group := range [][]int{existing, incoming} {
		for _, value := range group {
			if value <= 0 {
				continue
			}
			if _, ok := seen[value]; ok {
				continue
			}
			seen[value] = struct{}{}
			result = append(result, value)
		}
	}
	sort.Ints(result)
	return result
}

// EncodeInts 把项目内整数序号列表编码成 JSON 文本；失败时返回 []。
func EncodeInts(values []int) string {
	return encodeInts(values)
}

// ExtractTaskSettings 返回提取任务实际使用的设置快照：归一后的 production 设置与模型选择。
func ExtractTaskSettings(settings Settings) (production.Settings, ModelChoice) {
	normalized := settings.Normalized()
	return normalized.Settings, normalized.Models.ExtractText()
}
