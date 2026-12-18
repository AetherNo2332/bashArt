import type { RefObject } from 'react'
import { GRID_BLEED, GRID_OPACITY } from '../model/viewport'
import type { GridMode } from '../model/viewport'

/**
 * 画布网格：CSS 渐变绘制（非 canvas），三档 dots / lines / blank。
 *
 * 规则来源：recon §4.3（569–596）
 * - dots 24px、lines 32px，间距按 `[2/3 base, 4/3 base)` 翻倍折叠（`gridStep`）；
 * - 出血 64px，避免平移后边缘露出底噪；
 * - opacity dots .62 / lines .4；blank 不渲染背景图。
 *
 * 本组件只换模式相关的静态样式（背景图 / 透明度）；尺寸与偏移由 `use-viewport-surface`
 * 在帧内写 `backgroundSize / backgroundPosition`，不依赖 React 重渲染跟随视口。
 */

const GRID_IMAGE: Record<'dots' | 'lines', string> = {
  dots: 'radial-gradient(circle, var(--canvas-dot) 1px, transparent 1.4px)',
  lines:
    'linear-gradient(to right, var(--canvas-grid-line) 1px, transparent 1px), linear-gradient(to bottom, var(--canvas-grid-line) 1px, transparent 1px)',
}

export function CanvasGrid(props: { mode: GridMode; gridRef?: RefObject<HTMLDivElement | null> }) {
  const { mode, gridRef } = props
  return (
    <div
      ref={gridRef}
      data-canvas-grid={mode}
      aria-hidden
      className="pointer-events-none absolute"
      style={{
        top: -GRID_BLEED,
        left: -GRID_BLEED,
        right: -GRID_BLEED,
        bottom: -GRID_BLEED,
        backgroundImage: mode === 'blank' ? undefined : GRID_IMAGE[mode],
        opacity: mode === 'blank' ? 0 : GRID_OPACITY[mode],
      }}
    />
  )
}