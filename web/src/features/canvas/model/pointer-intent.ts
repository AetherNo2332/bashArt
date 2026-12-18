/**
 * 画布指针意图分流：把一次背景/节点上的 pointerdown 判成 ignore / pan / select。
 *
 * 行为口径逐行对齐老项目 `open-ai-canvas-pr3/web/src/lib/canvas/canvas-selection.ts`
 * 的 `resolveCanvasPointerIntent`（:26-34）：
 * - touch → 背景 pan、节点 ignore；
 * - 中键(button 1) → pan；非左键 → ignore；
 * - 空格按住 → pan；
 * - 命中节点(非背景) → ignore（交互交给节点自己）；
 * - box-select 工具开启，或按住 alt/ctrl/meta/shift → select（拖出选框）；
 * - 其余（hand 工具下无修饰空白左键）→ pan。
 *
 * `boxSelectEnabled` 由装配层从工具模式派生（select 工具=true，hand 工具=false）。
 * 老项目 `canvasTool` 默认 `"box-select"`（project.tsx:410），故默认 select 工具下
 * 空白左键即框选，与现状一致；切到 hand 工具后无修饰空白左键平移。
 *
 * 本文件是纯函数，不依赖 React / DOM。
 */

export type PointerIntent = 'ignore' | 'pan' | 'select'

export interface PointerIntentInput {
  button: number
  pointerType: string
  /** 是否点在画布空白（非节点 / 非连线）。 */
  background: boolean
  /** select 工具=true；hand 工具=false。 */
  boxSelectEnabled: boolean
  spacePressed: boolean
  altKey: boolean
  ctrlKey: boolean
  metaKey: boolean
  shiftKey: boolean
}

export function resolvePointerIntent(input: PointerIntentInput): PointerIntent {
  if (input.pointerType === 'touch') return input.background ? 'pan' : 'ignore'
  if (input.button === 1) return 'pan'
  if (input.button !== 0) return 'ignore'
  if (input.spacePressed) return 'pan'
  if (!input.background) return 'ignore'
  if (
    input.boxSelectEnabled ||
    input.altKey ||
    input.ctrlKey ||
    input.metaKey ||
    input.shiftKey
  ) {
    return 'select'
  }
  return 'pan'
}
