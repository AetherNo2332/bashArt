import type { StateCreator } from 'zustand'
import type { MessageKey } from '@/i18n'
import type { VisualEdge } from './ports'
import type { DerivedEdge } from './types'
import type { CanvasStoreState, PerformanceMode } from './store'

/**
 * UI 切片：纯本地投影（视觉边、选中集合、性能档位）。
 * 不入库、不进导出、换设备不保证还原；服务端事实不写这里。
 */

/**
 * 性能档位降级原因码（机器可读；展示文案经 messages/ 映射）。
 * - `default`：初始自动档；
 * - `manual`：用户手动切换（切换后本会话锁定，不再自动降档）；
 * - `degraded_p95`：滑动窗口 P95 连续超阈，系统自动降一档。
 */
export type PerformanceReason = 'default' | 'manual' | 'degraded_p95'

/** 原因码 → 文案 key（展示层经 messages/ 取译文）。 */
export const PERFORMANCE_REASON_KEY: Record<PerformanceReason, MessageKey> = {
  default: 'canvas.perf.reason.default',
  manual: 'canvas.perf.reason.manual',
  degraded_p95: 'canvas.perf.reason.degraded_p95',
}

/** 自动降档顺序：只降不自动升。 */
const DOWNGRADE_ORDER: readonly PerformanceMode[] = ['auto', 'balanced', 'performance']

/** 降级规则（观测阈值，非结构判据）：帧 P95 连续 30 帧超过 20ms → 降一档。 */
export const PERFORMANCE_DOWNGRADE_RULE = { p95Ms: 20, consecutiveFrames: 30 } as const

/** 取下一档（`performance` 已是最低档，保持不变）。纯函数。 */
export function nextLowerMode(current: PerformanceMode): PerformanceMode {
  const index = DOWNGRADE_ORDER.indexOf(current)
  return DOWNGRADE_ORDER[Math.min(DOWNGRADE_ORDER.length - 1, index + 1)] ?? current
}

/** 连续超阈帧计数（会话内由 hook 的 ref 持有，不进 React state / store）。 */
export interface DowngradeTracker {
  consecutive: number
}

export function createDowngradeTracker(): DowngradeTracker {
  return { consecutive: 0 }
}

/**
 * 记录一帧的滑动窗口 P95（来自 perf-metrics 快照）。
 * 连续超阈达到规则帧数 → 返回 `'downgrade'` 并清零计数；中间回落即重置。纯函数。
 */
export function trackDowngradeFrame(
  tracker: DowngradeTracker,
  frameP95: number,
  rule: { p95Ms: number; consecutiveFrames: number } = PERFORMANCE_DOWNGRADE_RULE,
): 'none' | 'downgrade' {
  if (!Number.isFinite(frameP95) || frameP95 <= rule.p95Ms) {
    tracker.consecutive = 0
    return 'none'
  }
  tracker.consecutive += 1
  if (tracker.consecutive >= rule.consecutiveFrames) {
    tracker.consecutive = 0
    return 'downgrade'
  }
  return 'none'
}

export interface UiSlice {
  /** 读面返回的派生边（服务端装配，无 ID 稳定性承诺）。 */
  viewEdges: DerivedEdge[]
  visualEdges: VisualEdge[]
  selection: string[]
  /** 本地选中的连线 id（不落库；只服务于高亮 / 删除入口）。 */
  selectedEdgeId: string | null
  performanceMode: PerformanceMode
  performanceReason: PerformanceReason
  /** 手动切换后置 `true`：本会话不再自动降档。 */
  performanceManualLocked: boolean

  setVisualEdges(edges: VisualEdge[]): void
  setSelection(nodeIds: string[]): void
  setSelectedEdgeId(edgeId: string | null): void
  /** 档位唯一写入口：reason 为 `manual` 时锁定后续自动降级。 */
  setPerformanceMode(mode: PerformanceMode, reason: PerformanceReason): void
}

export const createUiSlice: StateCreator<CanvasStoreState, [], [], UiSlice> = (set) => ({
  viewEdges: [],
  visualEdges: [],
  selection: [],
  selectedEdgeId: null,
  performanceMode: 'auto',
  performanceReason: 'default',
  performanceManualLocked: false,

  setVisualEdges(edges) {
    set({ visualEdges: edges })
  },

  setSelection(nodeIds) {
    set({ selection: nodeIds })
  },

  setSelectedEdgeId(edgeId) {
    set({ selectedEdgeId: edgeId })
  },

  setPerformanceMode(mode, reason) {
    set({
      performanceMode: mode,
      performanceReason: reason,
      performanceManualLocked: reason === 'manual',
    })
  },
})
