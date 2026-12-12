package eventsync

import (
	"strconv"
	"strings"

	"yingce/backend/internal/eventbus/contract"
)

const cursorRevisionSeparator = ':'

// cursorPosition 是 cursor 的归一化结构：seq 优先、revision 次之。
// 非法输入一律归零，不向上传播解析错误（与前端 lib/event-bus/cursor.ts 一致）。
type cursorPosition struct {
	seq      int64
	revision int64
}

// parseCursor 接受 "<seq>" 或 "<seq>:<revision>"；seq 非法则整体归零，
// revision 非法只把 revision 归零，等价于前端 normalizeCursor 的行为。
func parseCursor(raw string) cursorPosition {
	if raw == "" {
		return cursorPosition{}
	}
	seqText, revisionText, hasRevision := strings.Cut(raw, string(cursorRevisionSeparator))
	seq, ok := contract.ParseCursorNumber(seqText)
	if !ok {
		return cursorPosition{}
	}
	position := cursorPosition{seq: seq}
	if hasRevision && revisionText != "" {
		if revision, valid := contract.ParseCursorNumber(revisionText); valid {
			position.revision = revision
		}
	}
	return position
}

func (p cursorPosition) cursor() Cursor {
	if p.seq == 0 && p.revision == 0 {
		return ""
	}
	if p.revision == 0 {
		return Cursor(strconv.FormatInt(p.seq, 10))
	}
	return Cursor(strconv.FormatInt(p.seq, 10) + string(cursorRevisionSeparator) + strconv.FormatInt(p.revision, 10))
}

func comparePosition(left, right cursorPosition) int {
	if left.seq != right.seq {
		if left.seq < right.seq {
			return -1
		}
		return 1
	}
	if left.revision == right.revision {
		return 0
	}
	if left.revision < right.revision {
		return -1
	}
	return 1
}

// NormalizeCursor 把不透明 cursor 归一化为 "<seq>" 或 "<seq>:<revision>"；
// 非法 cursor 归零为空串（等价于 seq/revision 全为 0 的起点）。
func NormalizeCursor(cursor Cursor) Cursor {
	return parseCursor(string(cursor)).cursor()
}

// CompareCursor 先比 seq 再比 revision：负数表示 a 更旧，正数表示 a 更新。
func CompareCursor(a, b Cursor) int {
	return comparePosition(parseCursor(string(a)), parseCursor(string(b)))
}

// MergeCursorMax 取两个 cursor 中较新的归一化形态，保证续传不倒退。
func MergeCursorMax(a, b Cursor) Cursor {
	left, right := parseCursor(string(a)), parseCursor(string(b))
	if comparePosition(left, right) >= 0 {
		return left.cursor()
	}
	return right.cursor()
}

// CursorFromEnvelope 从 Envelope 生成对齐 cursor：seq>0 时带上 revision；
// seq<=0 时退化为 eventbus 的不透明 ID cursor（归一化后归零）。
func CursorFromEnvelope(envelope Envelope) Cursor {
	if envelope.Seq <= 0 {
		return contract.CursorForEnvelope(envelope)
	}
	revision := envelope.Revision
	if revision < 0 {
		revision = 0
	}
	return cursorPosition{seq: envelope.Seq, revision: revision}.cursor()
}

// HasGap 报告 cursor 是否落后于可追溯下界：cursor < EarliestSeq-1 即为缺口，
// 与 eventbus.ErrReplayGap 及既有 CatchUpState 的 missingOrStale 判定对齐。
// EarliestSeq<=0 表示没有已知下界，不凭空制造 gap；Watermark.Gap 是适配器
// 显式给出的缺口信号（例如“无事件但 head 已越过 cursor”）。
func HasGap(cursor Cursor, watermark Watermark) bool {
	if watermark.Gap {
		return true
	}
	if watermark.EarliestSeq <= 0 {
		return false
	}
	return parseCursor(string(cursor)).seq < watermark.EarliestSeq-1
}

// CaughtUp 判断 cursor 是否已覆盖权威 head。世代不一致或存在 gap 时一律
// 返回 false，绝不假装追平；epoch 只做等值比较。
func CaughtUp(epoch string, cursor Cursor, watermark Watermark) bool {
	if epoch != "" && epoch != watermark.Epoch {
		return false
	}
	if HasGap(cursor, watermark) {
		return false
	}
	return parseCursor(string(cursor)).seq >= watermark.HeadSeq
}

// ClassifyCatchUp 对一次读取做追赶分类：世代不等值优先判 epochMismatch，
// 缺口判 missingOrStale（消费端必须走 snapshot reset），否则 contiguous。
// resetRequired 只保留枚举位，本门面不实现“变更过大”触发。
func ClassifyCatchUp(epoch string, cursor Cursor, watermark Watermark) CatchUpState {
	if epoch != "" && epoch != watermark.Epoch {
		return CatchUpEpochMismatch
	}
	if HasGap(cursor, watermark) {
		return CatchUpMissingOrStale
	}
	return CatchUpContiguous
}
