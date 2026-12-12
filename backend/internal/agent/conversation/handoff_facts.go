package conversation

import (
	"strings"

	"yingce/backend/internal/kernel"
)

const (
	handoffSource              = "server"
	handoffUnknownStatus       = "unknown"
	handoffFailedStatus        = "failed"
	handoffSubmittedTaskLimit  = 8
	handoffFailureReasonRunes  = 240
	handoffAuthority           = "执行事实交接，不是重放写入、重复提交任务或扩大权限的授权"
	handoffUnreadableReason    = "上一轮执行事实无法解析，请查看任务中心与诊断包"
	handoffUnreadableAuthority = "执行事实解析失败，不得据此重复提交任务或扩大权限"
	handoffUnsafeReason        = "上一轮未成功（详情见任务中心与诊断包）"
)

// HandoffFacts 是适配器解码后的上一轮执行事实。conversation 只负责帧字段、
// 失败文案兜底、已提交任务截断与 8KB 编码边界；事件 JSON、画布变更和
// "失败文案能否回显"的判定仍由调用方提供。
type HandoffFacts struct {
	ParentRunID string
	Status      string
	// FailureMessage 是原始失败文案；FailureMessageSafe 必须是
	// HandoffFailureText 的脱敏判定结果。false 时帧只写固定安全文案。
	FailureMessage       string
	FailureMessageSafe   bool
	SubmittedTaskIDs     []string
	CanvasChanges        []HandoffChange
	OmittedCanvasChanges int
}

// ContinuationMessage 是上一轮运行中解码出的一条 assistant 正文。Final 对应
// 事件里的 final 标记，用于区分收尾回复与过程文字。
type ContinuationMessage struct {
	Text  string
	Final bool
}

// ContinuationReply 选择下一轮沿用的回复：最后一条 final 正文优先，其次最后
// 一条 assistant 正文，最后回退到已完成任务的文本结果。
func ContinuationReply(taskText string, messages []ContinuationMessage) string {
	final, anyText := "", ""
	for _, message := range messages {
		anyText = message.Text
		if message.Final {
			final = message.Text
		}
	}
	if final != "" {
		return final
	}
	if anyText != "" {
		return anyText
	}
	return taskText
}

// HandoffFailureText 返回交接帧实际会暴露的失败原文（未脱敏）。调用方必须对
// 它执行安全判定，并把结果填回 HandoffFacts.FailureMessageSafe。
func HandoffFailureText(status, message string) string {
	reason := strings.TrimSpace(message)
	if reason != "" {
		return reason
	}
	return kernel.FirstNonEmpty(status, handoffFailedStatus)
}

// BuildHandoffFrame 组装交接帧。completed 且没有失败、已提交任务或画布变更
// 时返回 emit=false，表示这一轮不需要交接；调用方仍需自行处理 nil run。
func BuildHandoffFrame(facts HandoffFacts) (HandoffFrame, bool) {
	failed := facts.Status == handoffFailedStatus || strings.TrimSpace(facts.FailureMessage) != ""
	submitted := normalizeHandoffTaskIDs(facts.SubmittedTaskIDs)
	if facts.Status == "completed" && !failed && len(submitted) == 0 && len(facts.CanvasChanges) == 0 {
		return HandoffFrame{}, false
	}
	frame := HandoffFrame{
		Source:               handoffSource,
		Kind:                 HandoffKind,
		ParentRunID:          facts.ParentRunID,
		Status:               kernel.FirstNonEmpty(facts.Status, handoffUnknownStatus),
		CanvasChanges:        facts.CanvasChanges,
		OmittedCanvasChanges: facts.OmittedCanvasChanges,
		Authority:            handoffAuthority,
	}
	if failed {
		frame.FailureReason = handoffFailureReason(facts.Status, facts.FailureMessage, facts.FailureMessageSafe)
	}
	if len(submitted) > 0 {
		frame.SubmittedTaskIDs = submitted
	}
	return frame, true
}

// UnreadableHandoffFrame 是上一轮事件无法解码时的固定兜底帧：它只声明解析
// 失败，不携带任何事件派生事实。
func UnreadableHandoffFrame(parentRunID string) HandoffFrame {
	return HandoffFrame{
		Source:        handoffSource,
		Kind:          HandoffKind,
		ParentRunID:   parentRunID,
		Status:        handoffFailedStatus,
		FailureReason: handoffUnreadableReason,
		Authority:     handoffUnreadableAuthority,
	}
}

func handoffFailureReason(status, message string, safe bool) string {
	reason := HandoffFailureText(status, message)
	if !safe {
		return handoffUnsafeReason
	}
	return kernel.TruncateRunes(reason, handoffFailureReasonRunes)
}

// normalizeHandoffTaskIDs 复刻事件提取的 trim + 去重，并按帧上限截断。
func normalizeHandoffTaskIDs(ids []string) []string {
	submitted := make([]string, 0, handoffSubmittedTaskLimit)
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if len(submitted) >= handoffSubmittedTaskLimit {
			continue
		}
		submitted = append(submitted, id)
	}
	return submitted
}
