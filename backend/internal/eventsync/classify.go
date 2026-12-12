package eventsync

// PageHasGap 是"本页与游标之间是否缺行"的唯一定义，供事件层两个真实消费者
// 共用：公共读面 canvas/commands 的 canvasEventCatchUpState 与 L3 适配器
// canvas.CanvasEventSyncLog.ReadAfter。规则一旦在两侧各写一遍就会漂移，同一
// 份数据可能被两条路径判成不同结果（设计 docs/design/event-layer-contract.md
// §4 四态与铁律、§11 准入判据：≥2 个真实消费者才进 L2）。
//
// 判定与 canvas/commands 公共读面同源：
//   - 零行但权威 head 已越过游标（headSeq > after）→ 缺口：查询之后没有任何
//     可回放行，却还有未安装的进度；
//   - 本页首行 sequence 越过游标下一位（firstRowSeq > after+1）→ 缺口：
//     (after, firstRowSeq) 区间缺行；
//   - 其余 → 连续。
//
// 纯函数：只看 seq，不依赖任何域类型、不 import repository、不做 I/O。epoch
// 判定不在本函数内——世代属于调用方的前置步骤（四态判定顺序 epochMismatch
// 先于 missingOrStale），这里不接收也不比较 epoch。after==0 的冷启动同样
// 适用：起点 0 时首行必须是 1，否则就是从序列起点就缺行。
//
// headSeq < after（游标越过权威水位）是异常输入，这里判为"非缺口"，与两处
// 既有实现逐字一致：零行分支只比较 headSeq > after，有行分支只比较首行。
// 保持等价的原因是该输入本就不该由本函数裁决——"非缺口"不等于"已追平"，
// 调用方必须自行核对 HeadSeq（eventsync.CaughtUp / 客户端 target 比较）。
// 若在此处改判缺口，会同时改变公共读面与适配器的既有可观测行为。
func PageHasGap(after, headSeq int64, rowCount int, firstRowSeq int64) bool {
	if rowCount == 0 {
		return headSeq > after
	}
	return firstRowSeq > after+1
}
