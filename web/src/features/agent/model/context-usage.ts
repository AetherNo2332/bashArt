import type { AgentContextUsage, ContextPhase, ModelRequirements } from './types'

/**
 * 上下文预算纯投影：usage → phase / 环角度 / 可读 token 数。
 * 纯函数，不碰 React、i18n 与服务；phase 到文案 key 的映射在 ui 层经 t() 取值。
 */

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
 * 七档相位：
 * - 未测量 → idle；无有效预算 → unknown；
 * - <0.6 ok；<0.8 watch；<0.95 compress；<1 compacting；≥1 stale。
 */
export function contextPhase(usage: AgentContextUsage): ContextPhase {
  if (!usage.measured) return 'idle'
  if (usage.budget <= 0) return 'unknown'
  const ratio = ratioOf(usage)
  if (ratio >= 1) return 'stale'
  if (ratio >= 0.95) return 'compacting'
  if (ratio >= 0.8) return 'compress'
  if (ratio >= 0.6) return 'watch'
  return 'ok'
}

/** phase → messages key（ui 层 `t(key as MessageKey)`）。 */
export const CONTEXT_PHASE_KEYS: Record<ContextPhase, string> = {
  idle: 'agent.ring.phase.idle',
  unknown: 'agent.ring.phase.unknown',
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

/** 模型需求默认值：文本对话，不强制工具调用 / 视觉。 */
export function baseModelRequirements(): ModelRequirements {
  return { text: true, toolCalling: false, streamOutput: true, vision: false }
}
