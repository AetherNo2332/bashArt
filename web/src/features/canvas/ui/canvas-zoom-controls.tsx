import { Check, Focus, Frame, Grid2x2, Minus, Plus } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Dropdown, DropdownItem } from '@/shared/ui/dropdown'
import { Tooltip } from '@/shared/ui/tooltip'
import type { GridMode } from '../model/viewport'
import type { ViewportController } from '../model/viewport-controller'

/**
 * 左下角缩放条：适配内容 / 适配选中 / 网格三档 / 步进缩放 / 百分比复位。
 *
 * 条目口径：recon §4.4（裁剪版，不做 range 面板与快捷键入口）；
 * 百分比点击回到 1:1（`onReset`），步进 0.1 由视口 hook 处理。
 */
export function CanvasZoomControls(props: {
  controller: ViewportController
  gridMode: GridMode
  onZoomIn: () => void
  onZoomOut: () => void
  onReset: () => void
  onFit: () => void
  onFitSelection: () => void
  onGridModeChange: (mode: GridMode) => void
}) {
  const t = useT()
  const initialScale = props.controller.getCommittedPose().scale

  const gridModes: { id: GridMode; label: string }[] = [
    { id: 'dots', label: t('canvas.grid.dots') },
    { id: 'lines', label: t('canvas.grid.lines') },
    { id: 'blank', label: t('canvas.grid.blank') },
  ]

  return (
    <div
      role="toolbar"
      data-canvas-zoom-controls
      aria-label={t('canvas.a11y.zoomControls')}
      className="surface-float absolute bottom-[calc(var(--canvas-inset-y)+var(--space-16))] left-inset-x z-panel flex items-center gap-1 rounded-full px-1.5 py-1.5 lg:bottom-inset-y"
    >
      <Tooltip label={t('canvas.zoom.fit')}>
        <Button
          variant="ghost"
          size="icon"
          onClick={props.onFit}
          aria-label={t('canvas.zoom.fit')}
        >
          <Focus size={15} aria-hidden />
        </Button>
      </Tooltip>

      <Tooltip label={t('canvas.zoom.fitSelection')}>
        <Button
          variant="ghost"
          size="icon"
          onClick={props.onFitSelection}
          aria-label={t('canvas.zoom.fitSelection')}
        >
          <Frame size={15} aria-hidden />
        </Button>
      </Tooltip>

      <Tooltip label={t('canvas.grid.mode')}>
        <Dropdown
          align="start"
          trigger={
            <Button variant="ghost" size="icon" aria-label={t('canvas.grid.mode')}>
              <Grid2x2 size={15} aria-hidden />
            </Button>
          }
        >
          {gridModes.map((mode) => (
            <DropdownItem
              key={mode.id}
              onSelect={() => props.onGridModeChange(mode.id)}
            >
              {props.gridMode === mode.id ? (
                <Check size={14} aria-hidden />
              ) : (
                <span className="w-3.5" aria-hidden />
              )}
              {mode.label}
            </DropdownItem>
          ))}
        </Dropdown>
      </Tooltip>

      <span className="mx-1 h-5 w-px bg-line-subtle" aria-hidden />

      <Tooltip label={t('canvas.zoom.out')}>
        <Button
          variant="ghost"
          size="icon"
          onClick={props.onZoomOut}
          aria-label={t('canvas.zoom.out')}
        >
          <Minus size={15} aria-hidden />
        </Button>
      </Tooltip>

      <Tooltip label={t('canvas.zoom.reset')}>
        <Button
          variant="ghost"
          size="sm"
          onClick={props.onReset}
          aria-label={t('canvas.zoom.level')}
          className="w-14 tabular-nums"
        >
          <span data-viewport-zoom-label>{`${Math.round(initialScale * 100)}%`}</span>
        </Button>
      </Tooltip>

      <Tooltip label={t('canvas.zoom.in')}>
        <Button
          variant="ghost"
          size="icon"
          onClick={props.onZoomIn}
          aria-label={t('canvas.zoom.in')}
        >
          <Plus size={15} aria-hidden />
        </Button>
      </Tooltip>
    </div>
  )
}
