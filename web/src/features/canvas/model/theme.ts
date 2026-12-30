import type { KnownNodeType, NodeType } from './types'

/**
 * 画布主题的**唯一映射层**：只给 token 名，不给色值。
 *
 * 纪律（docs §2）：
 * - 色值只有一份，落在 `src/styles.css` 的 `:root` / `.dark` 两档；
 * - 这里只做"节点类型 → token 名"的映射，画布组件不写 `if (type === ...)` 取色；
 * - 明暗切换由 CSS 变量完成，本文件没有任何 theme store 或运行时状态。
 */

/**
 * 节点类型色带 token（主题无关，只有色相差别）。
 * `Record` 键由 `KnownNodeType` 字面量联合穷尽检查：新增 / 收敛类型漏配即 typecheck 红。
 */
export const NODE_TONE: Record<KnownNodeType, string> = {
  text: 'var(--node-tone-text)',
  draw: 'var(--node-tone-drawing)',
  image: 'var(--node-tone-image)',
  video: 'var(--node-tone-video)',
  audio: 'var(--node-tone-audio)',
  frame: 'var(--node-tone-frame)',
  submap: 'var(--node-tone-frame)',
}

/**
 * 未知 / 未登记类型的回退色带。保留理由：`NodeType` 含真实业务语义 `unknown`
 * （服务端回传未声明类型时保留可观测性，不猜类型），该分支不允许猜色，退回文本色带；
 * 节点上另行标出 rawType。这不是 legacy 兼容兜底。`??` 同时承担 noUncheckedIndexedAccess
 * 下的索引缺省防护。
 */
const FALLBACK_TONE = 'var(--node-tone-text)'

export function toneFor(type: NodeType): string {
  if (type === 'unknown') return FALLBACK_TONE
  return NODE_TONE[type] ?? FALLBACK_TONE
}

/**
 * 连线几何：视觉常量，明暗两档一致，所以不进主题 token。
 * 宽度/命中区/端点半径照抄老项目规则（无箭头、三次贝塞尔）。
 */
export const EDGE_GEOMETRY = {
  strokeWidth: 1.4,
  hitStrokeWidth: 16,
  endpointRadius: 2.5,
  opacity: 0.8,
  /** 曲率下限：`max(|dx| * 0.5, 50)` 里的 50。 */
  minCurvature: 50,
} as const

/**
 * 聚焦 / 拖线时叠加的水滴流光：照抄老 canvas-connections.tsx BEAM_LAYERS（:123-126）。
 * - 两层 dash 长度 36 / 20，opacity 0.35 / 0.7，前缘 offset 0 / -16；
 * - dasharray `${length} ${100 - length}`：周期在 `pathLength=300` 上归一为 100；
 * - 动画在 1.5s 内把 dashoffset 推进一个 100 周期（`canvas-connection-comet`），首尾无缝。
 * 色值走 `--canvas-edge-beam` token，明暗两档由 styles.css 决定。
 */
export const EDGE_BEAM_PATH_LENGTH = 300
export const EDGE_BEAM_DURATION = '1.5s'
export const EDGE_BEAM_LAYERS = [
  { length: 36, offset: 0, width: 0.6, opacity: 0.35 },
  { length: 20, offset: -16, width: EDGE_GEOMETRY.strokeWidth, opacity: 0.7 },
] as const

/** 画布网格模式（P2 视口层消费；间距由 `--canvas-grid-size` 注入）。 */
export type CanvasGridMode = 'dots' | 'lines' | 'blank'

export const GRID_MODES: readonly CanvasGridMode[] = ['dots', 'lines', 'blank']

export const GRID_MODE_CLASS: Record<CanvasGridMode, string> = {
  dots: 'canvas-grid-dots',
  lines: 'canvas-grid-lines',
  blank: '',
}