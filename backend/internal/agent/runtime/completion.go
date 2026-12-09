package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const (
	// CompletionNudgeLimit 是**同一个阻塞原因**允许的收尾催办次数：
	// 到达上限仍不通过就停止自动重试。每一次重试都是真实计费的模型调用，所以不能只靠
	// "催办"这一个动作兜底。
	CompletionNudgeLimit = 2
	// CompletionNudgeCeiling 限制阻塞原因变化时的累计重试。
	CompletionNudgeCeiling = 6
	// CompletionBlockedReason 是终止时的 run_failed.reason。
	// 复用 failed 状态而不是新增 blocked 终态：不动运行状态机与前端状态映射，原因放在 reason。
	CompletionBlockedReason = "completion_blocked"
	// CompletionTruncatedKind 是"候选正文被上游输出上限截断"这条阻塞的 kind。
	// 这一步的正文确实不完整，不能作为最终答复发布。
	CompletionTruncatedKind = "truncated_output"
)

// CompletionBlocker 是一条机器可读的阻塞原因（kind）+ 给人看的细节（detail）。
type CompletionBlocker struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
}

// CompletionBlock 是一次"候选收尾"的闸门结论。
type CompletionBlock struct {
	// Final 表示闸门通过，这段正文可以当本轮最终答复发布。
	Final bool `json:"final"`
	// Blockers 是未通过时的阻塞原因（为空表示通过，或是"用户刚插话"这类软阻塞）。
	Blockers []CompletionBlocker `json:"blockers,omitempty"`
	// Fingerprint 是本次阻塞原因的指纹：原因不变才算"重复同一个错误"。
	Fingerprint string `json:"fingerprint,omitempty"`
	// Attempt / MaxAttempts 是同一指纹下第几次被拦、上限多少。
	Attempt     int `json:"attempt,omitempty"`
	MaxAttempts int `json:"maxAttempts,omitempty"`
	// Interjected 表示只是"用户刚插话"，下一步它就会进上下文：不需要催办，也不计额度。
	Interjected bool `json:"interjected,omitempty"`
}

func BlockTruncatedCompletion(block CompletionBlock, truncated bool) CompletionBlock {
	if !truncated {
		return block
	}
	for _, existing := range block.Blockers {
		if existing.Kind == CompletionTruncatedKind {
			return block
		}
	}
	block.Blockers = append(block.Blockers, CompletionBlocker{Kind: CompletionTruncatedKind})
	block.Final = false
	// 截断与"用户刚插话"无关：这条阻塞要走催办计数，不能被当成软阻塞放行。
	block.Interjected = false
	block.Fingerprint = CompletionFingerprint(block.Blockers)
	block.MaxAttempts = CompletionNudgeLimit
	return block
}

func CompletionHasBlocker(block CompletionBlock, kind string) bool {
	for _, blocker := range block.Blockers {
		if blocker.Kind == kind {
			return true
		}
	}
	return false
}

func CompletionFingerprint(blockers []CompletionBlocker) string {
	if len(blockers) == 0 {
		return ""
	}
	parts := make([]string, 0, len(blockers))
	for _, blocker := range blockers {
		parts = append(parts, blocker.Kind+"\n"+blocker.Detail)
	}
	sort.Strings(parts)
	raw, _ := json.Marshal(strings.Join(parts, "\n"))
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func CompletionBlockerText(block CompletionBlock) string {
	parts := make([]string, 0, len(block.Blockers))
	for _, blocker := range block.Blockers {
		switch blocker.Kind {
		case "pending_interjection":
			parts = append(parts, "用户刚发来插话，还没送进上下文")
		case "pending_images":
			parts = append(parts, blocker.Detail)
		case CompletionTruncatedKind:
			parts = append(parts, "上一步正文被输出上限截断，不是完整答复")
		default:
			parts = append(parts, blocker.Kind)
		}
	}
	return strings.Join(parts, "；")
}

func CompletionExhaustedMessage(block CompletionBlock) string {
	if block.Attempt == 0 {
		return fmt.Sprintf("本轮已停止：%s。本轮已经没有下一次模型调用的预算，先把结果交回给你；可以继续对话让它接着做。",
			CompletionBlockerText(block))
	}
	if CompletionHasBlocker(block, CompletionTruncatedKind) {
		return fmt.Sprintf("本轮已停止：%s。已重试 %d 次仍被截断；可以继续对话让它接着写，或在管理端调高单步输出上限。",
			CompletionBlockerText(block), block.Attempt)
	}
	return fmt.Sprintf("本轮已停止：%s。已连续 %d 次尝试处理收尾阻塞，仍未通过；可以继续对话或重新发起。",
		CompletionBlockerText(block), block.Attempt)
}

type CompletionFacts struct {
	PendingImages       bool
	PendingInterjection bool
}

func CompletionBlockers(facts CompletionFacts) []CompletionBlocker {
	result := make([]CompletionBlocker, 0, 2)
	if facts.PendingImages {
		result = append(result, CompletionBlocker{Kind: "pending_images", Detail: "还有图片批次待处理"})
	}
	if facts.PendingInterjection {
		result = append(result, CompletionBlocker{Kind: "pending_interjection"})
	}
	return result
}
func EvaluateCompletion(facts CompletionFacts) CompletionBlock {
	blockers := CompletionBlockers(facts)
	if len(blockers) == 0 {
		return CompletionBlock{Final: true}
	}
	return CompletionBlock{Blockers: blockers, Fingerprint: CompletionFingerprint(blockers), MaxAttempts: CompletionNudgeLimit,
		Interjected: len(blockers) == 1 && blockers[0].Kind == "pending_interjection"}
}

type CompletionNudgeState struct {
	Fingerprint string
	Attempt     int
	Total       int
}

func (state *CompletionNudgeState) NoteBlocked(fingerprint string) (int, bool) {
	if state.Fingerprint != fingerprint {
		state.Fingerprint = fingerprint
		state.Attempt = 0
	}
	state.Attempt++
	state.Total++
	return state.Attempt, state.Attempt > CompletionNudgeLimit || state.Total > CompletionNudgeCeiling
}
