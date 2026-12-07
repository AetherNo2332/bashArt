// Package agentcontext 是 internal/agent/context 的兼容门面。
//
// 检查点与持久化窗口规则已迁入 internal/agent/context；本包只保留旧导入面的
// 常量、类型别名与单 return 转发，保证既有调用方编译，不再承载实现。
// 新代码应直接使用 internal/agent/context。
package agentcontext

import agentctx "yingce/backend/internal/agent/context"

const (
	// Version 是检查点的结构版本。
	Version = agentctx.Version
	// ThresholdBytes 是渠道未配置上下文窗口时的字节兜底线。
	ThresholdBytes = agentctx.ThresholdBytes
	// ThresholdHistoryMessages 是渠道未配置上下文窗口时的消息条数兜底线。
	ThresholdHistoryMessages = agentctx.ThresholdHistoryMessages
	// MaxCheckpointBytes 是检查点正文的上限。
	MaxCheckpointBytes = agentctx.MaxCheckpointBytes
	// Acknowledgement 是检查点入历史后紧跟的 assistant 回执。
	Acknowledgement = agentctx.Acknowledgement
)

// Checkpoint 是压缩后的记忆内容。
type Checkpoint = agentctx.Checkpoint

// JournalEvent 是持久化事件窗口与执行行对账所需的最小身份投影。
type JournalEvent = agentctx.JournalEvent

// ShouldCompact 是渠道未配置模型上下文窗口时的兜底判据。
func ShouldCompact(historyMessages, encodedBytes, maxMessages, maxBytes int) bool {
	return agentctx.ShouldCompact(historyMessages, encodedBytes, maxMessages, maxBytes)
}

// Parse 解析压缩模型输出。
func Parse(raw string) (Checkpoint, error) {
	return agentctx.Parse(raw)
}

// ParseFrame 解析检查点进入会话历史时的信封。
func ParseFrame(raw string) (Checkpoint, error) {
	return agentctx.ParseFrame(raw)
}

// Frame 把检查点编码成会话历史信封。
func Frame(checkpoint Checkpoint) (string, error) {
	return agentctx.Frame(checkpoint)
}

// ValidateMessageCount 校验已载入 transcript 是否覆盖执行行声明的水位。
func ValidateMessageCount(rows, count int) error {
	return agentctx.ValidateMessageCount(rows, count)
}

// ValidateJournalEvent 校验单条持久化事件的身份是否自洽。
func ValidateJournalEvent(runID string, event JournalEvent) error {
	return agentctx.ValidateJournalEvent(runID, event)
}

// ValidateJournalWindow 校验已载入事件窗口的身份、尾序号与水位。
func ValidateJournalWindow(runID string, eventCount int, events []JournalEvent) (int, error) {
	return agentctx.ValidateJournalWindow(runID, eventCount, events)
}

// JournalWatermark 校验窗口尾序号与声明水位，并返回窗口起始水位。
func JournalWatermark(eventCount int, events []JournalEvent) (int, error) {
	return agentctx.JournalWatermark(eventCount, events)
}

// ValidateJournalSequence 校验待保存窗口从既有水位开始连续编号。
func ValidateJournalSequence(runID string, eventSeqBase int, events []JournalEvent) error {
	return agentctx.ValidateJournalSequence(runID, eventSeqBase, events)
}
