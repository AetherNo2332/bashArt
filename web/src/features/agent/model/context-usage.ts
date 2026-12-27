import type {
  AgentContextUsage,
  ContextPhase as SharedContextPhase,
  ModelRequirements,
} from './types'

/**
 * 上下文预算纯投影：usage → phase / 环角度 / 可读 token 数。
 * 纯函数，不碰 React、i18n 与服务；phase 到文案 key 的映射在 ui 层经 t() 取值。
 *
 * 估算态与真实压缩运行态是两条不同的信号：
 * - `source === 'estimate'`（缺省也按估算展示，见 `AgentContextUsage.source` 注释）是读数来源，
 *   优先于比例分档，环不展示可被误读为精确占用的百分比；
 * - `compacting` 只来自真实运行状态（`conversation.runStatus === 'compacting'`），
 *   绝不按 ratio 阈值推导。接近上限只提示“接近上限”，不宣称即将压缩。
 */

/** 领域相位：共享七档 + UI 估算态（估算期不按比例分档）。 */
export type ContextPhase = SharedContextPhase | 'estimated'

export interface ContextPhaseOptions {
  /** 真实运行状态是否正在压缩；由 workspace 传 `conversation.runStatus === 'compacting'`。 */
  compacting?: boolean
}

/** 环比例夹取：0..1。 */
export function ratioOf(usage: AgentContextUsage): number {
  if (usage.budget <= 0) return 0
  return Math.min(1, Math.max(0, usage.used / usage.budget))
}

/** 比例 → conic-gradient 角度（0..360）。 */
export function contextRingDeg(ratio: number): number {
  const clamped = Math.min(1, Math.max(0, ratio))
  return Math.round(clamped * 360)
}

/**
 * 相位判定（顺序即优先级）：
 * - 未测量 → idle；无有效预算 → unknown；
 * - 真实运行状态 compacting → compacting（唯一来源，不看比例）；
 * - source 非 provider（estimate 或缺省）→ estimated（不按比例分档）；
 * - provider 实测：<0.6 ok；<0.8 watch；<1 compress（接近上限）；≥1 stale。
 */
export function contextPhase(usage: AgentContextUsage, options: ContextPhaseOptions = {}): ContextPhase {
  if (!usage.measured) return 'idle'
  if (usage.budget <= 0) return 'unknown'
  if (options.compacting === true) return 'compacting'
  if (usage.source !== 'provider') return 'estimated'
  const ratio = ratioOf(usage)
  if (ratio >= 1) return 'stale'
  if (ratio >= 0.8) return 'compress'
  if (ratio >= 0.6) return 'watch'
  return 'ok'
}

/** phase → messages key（ui 层 `t(key as MessageKey)`）。 */
export const CONTEXT_PHASE_KEYS: Record<ContextPhase, string> = {
  idle: 'agent.ring.phase.idle',
  unknown: 'agent.ring.phase.unknown',
  estimated: 'agent.ring.phase.estimated',
  ok: 'agent.ring.phase.ok',
  watch: 'agent.ring.phase.watch',
  compress: 'agent.ring.phase.compress',
  compacting: 'agent.ring.phase.compacting',
  stale: 'agent.ring.phase.stale',
}

/** 可读 token 数：≥1M 折 M，≥1K 折 K，否则原样（负值按绝对值展示）。 */
export function formatTokenCount(value: number): string {
  if (!Number.isFinite(value)) return '0'
  const abs = Math.abs(value)
  if (abs >= 1_000_000) return `${trimZero(abs / 1_000_000)}M`
  if (abs >= 1_000) return `${trimZero(abs / 1_000)}K`
  return String(Math.round(abs))
}

function trimZero(n: number): string {
  return n.toFixed(1).replace(/\.0$/, '')
}

/** 空态 usage：尚未测量，环与明细走占位文案。 */
export function emptyContextUsage(): AgentContextUsage {
  return {
    measured: false,
    used: 0,
    budget: 0,
    remaining: 0,
    cacheHitRatio: null,
    breakdown: [],
  }
}

/** 模型需求默认值：只声明文本对话；工具调用 / 视觉等没有数据源，不声明（不是 false）。 */
export function baseModelRequirements(): ModelRequirements {
  return { text: true }
}
