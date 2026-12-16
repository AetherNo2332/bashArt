import { GRID_BASE, GRID_BLEED, GRID_OPACITY, gridMetrics } from '../model/viewport'
import type { GridMode, ViewportState } from '../model/viewport'

/**
 * 画布网格：CSS 渐变绘制（非 canvas），三档 dots / lines / blank。
 *
 * 规则来源：recon §4.3（569–596）
 * - dots 24px、lines 32px，间距按 `[2/3 base, 4/3 base)` 翻倍折叠（`gridStep`）；
 * - 出血 64px，避免平移后边缘露出底噪；
 * - opacity dots .62 / lines .4；blank 不渲染。
 */
export function CanvasGrid(props: { mode: GridMode; viewport: ViewportState }) {
  if (props.mode === 'blank') return null

  const base = GRID_BASE[props.mode]
  const { step, offsetX, offsetY } = gridMetrics(props.viewport, base)
  const backgroundImage =
    props.mode === 'dots'
      ? 'radial-gradient(circle, var(--canvas-dot) 1px, transparent 1.4px)'
      : 'linear-gradient(to right, var(--canvas-grid-line) 1px, transparent 1px), linear-gradient(to bottom, var(--canvas-grid-line) 1px, transparent 1px)'

  return (
    <div
      aria-hidden
      className="pointer-events-none absolute"
      style={{
        top: -GRID_BLEED,
        left: -GRID_BLEED,
        right: -GRID_BLEED,
        bottom: -GRID_BLEED,
        backgroundImage,
        backgroundSize: `${step}px ${step}px`,
        backgroundPosition: `${offsetX}px ${offsetY}px`,
        opacity: GRID_OPACITY[props.mode],
      }}
    />
  )
}
