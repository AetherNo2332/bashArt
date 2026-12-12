package pi

import (
	"unicode/utf8"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/kernel"
)

type NativeCheckpointPorts struct {
	Fallback func() agentcontext.Checkpoint
	Bound    func(agentcontext.Checkpoint) agentcontext.Checkpoint
}

func BuildNativeCheckpoint(prep NativePreparation, texts map[string]string, failed bool, input NativeComplete, turns int, userPrompt string, p NativeCheckpointPorts) (agentcontext.Checkpoint, string, string, error) {
	if p.Fallback == nil || p.Bound == nil {
		return agentcontext.Checkpoint{}, "", "", ErrOwnerUnavailable
	}
	checkpoint := p.Fallback()
	mode, reason := "pi-native", ""
	if failed {
		if !input.Fallback {
			return checkpoint, mode, reason, kernel.BadAuthRequest("Pi 摘要结果不完整")
		}
		mode, reason = "fallback", "原生摘要未成功，已使用服务端保底检查点"
	} else {
		if input.Fallback {
			return checkpoint, mode, reason, kernel.BadAuthRequest("成功摘要不能被未验证的降级请求替代")
		}
		expected := texts["history"]
		if prep.IsSplitTurn && len(prep.Prefix) > 0 {
			if len(prep.Messages) == 0 {
				expected = prep.PreviousSummary
				if expected == "" {
					expected = "No prior history."
				}
			}
			expected += "\n\n---\n\n**Turn Context (split turn):**\n\n" + texts["turnPrefix"]
		}
		expected += NativeFileSuffix(prep)
		if input.Summary != expected || !utf8.ValidString(input.Summary) {
			return checkpoint, mode, reason, kernel.BadAuthRequest("Pi 合并摘要与模型子调用结果不一致或超限")
		}
		if len(input.Summary) > 32<<10 {
			mode, reason = "fallback", "原生摘要超过检查点预算，已使用服务端保底检查点"
		} else {
			checkpoint.HistorySummary = input.Summary
		}
	}
	checkpoint.CompactedTurnCount = turns
	checkpoint = p.Bound(checkpoint)
	if mode == "pi-native" {
		checkpoint.HistorySummary = input.Summary
		checkpoint.ScriptDesign = kernel.TruncateRunes(userPrompt, 1500)
	}
	return checkpoint, mode, reason, nil
}
