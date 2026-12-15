import type { KnownNodeType, NodeType } from './types'

/**
 * 画布主题的**唯一映射层**：只给 token 名，不给色值。
 *
 * 纪律（docs §2）：
 * - 色值只有一份，落在 `src/styles.css` 的 `:root` / `.dark` 两档；
 * - 这里只做"节点类型 → token 名"的映射，画布组件不写 `if (type === ...)` 取色；
 * - 明暗切换由 CSS 变量完成，本文件没有任何 theme store 或运行时状态。
 */

/** 节点类型色带 token（主题无关，只有色相差别）。 */
export const NODE_TONE: Record<KnownNodeType, string> = {
  text: 'var(--node-tone-text)',
  draw: 'var(--node-tone-drawing)',
  image: 'var(--node-tone-image)',
  video: 'var(--node-tone-video)',
  audio: 'var(--node-tone-audio)',
  convert: 'var(--node-tone-script)',
  frame: 'var(--node-tone-frame)',
  submap: 'var(--node-tone-frame)',
}

/** 未知类型不猜测，退回文本色带（可观测：节点上会标出 rawType）。 */
export function toneFor(type: NodeType): string {
  return type === 'unknown' ? NODE_TONE.text : NODE_TONE[type]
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

/** 画布网格模式（P2 视口层消费；间距由 `--canvas-grid-size` 注入）。 */
export type CanvasGridMode = 'dots' | 'lines' | 'blank'

export const GRID_MODES: readonly CanvasGridMode[] = ['dots', 'lines', 'blank']

export const GRID_MODE_CLASS: Record<CanvasGridMode, string> = {
  dots: 'canvas-grid-dots',
  lines: 'canvas-grid-lines',
  blank: '',
}