import { useState } from 'react'
import {
  Check,
  Grid2x2,
  Hand,
  Maximize,
  Minus,
  MousePointer2,
  Plus,
  Trash2,
} from 'lucide-react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Dropdown, DropdownItem } from '@/shared/ui/dropdown'
import { Tooltip } from '@/shared/ui/tooltip'
import type { GridMode } from '../model/viewport'
import type { KnownNodeType } from '../model/types'
import type { ViewportController } from '../model/viewport-controller'
import { useCanvasStore } from '../model/store'
import { CanvasCreateMenu } from './canvas-create-menu'

/**
 * 底部居中胶囊 dock：框选 / 抓手、添加节点、缩放 / 适配、网格、删除选中。
 * 条目高 32（图标），材质走 surface-float；所有按钮带 Tooltip 与 aria-label。
 */

const GRID_MODES: ReadonlyArray<{ value: GridMode; labelKey: MessageKey }> = [
  { value: 'dots', labelKey: 'canvas.grid.dots' },
  { value: 'lines', labelKey: 'canvas.grid.lines' },
  { value: 'blank', labelKey: 'canvas.grid.blank' },
]

export function CanvasToolbar(props: {
  controller: ViewportController
  panMode: 'select' | 'hand'
  onPanModeChange(mode: 'select' | 'hand'): void
  onCreate(type: KnownNodeType): void
  onDeleteSelected(): void
  onZoomIn(): void
  onZoomOut(): void
  onReset(): void
  onFit(): void
  gridMode: GridMode
  onGridModeChange(mode: GridMode): void
}) {
  const t = useT()
  const [createOpen, setCreateOpen] = useState(false)
  const selectionCount = useCanvasStore((state) => state.selection.length)
  // 初始读数；之后缩放提交只由 viewport surface 直写 [data-viewport-zoom-label] 文本。
  const initialScale = props.controller.getCommittedPose().scale

  return (
    <div className="pointer-events-none absolute inset-x-[var(--canvas-inset-x)] bottom-inset-y z-panel-floating flex justify-center">
      <div
        role="toolbar"
        aria-label={t('canvas.dock.group')}
        className="surface-float pointer-events-auto flex items-center gap-1 rounded-full px-1.5 py-1.5"
      >
      <Tooltip label={t('canvas.dock.select')}>
        <Button
          variant={props.panMode === 'select' ? 'default' : 'ghost'}
          size="icon"
          aria-label={t('canvas.dock.select')}
          title={t('canvas.dock.select')}
          onClick={() => props.onPanModeChange('select')}
        >
          <MousePointer2 size={15} aria-hidden />
        </Button>
      </Tooltip>

      <Tooltip label={t('canvas.dock.hand')}>
        <Button
          variant={props.panMode === 'hand' ? 'default' : 'ghost'}
          size="icon"
          aria-label={t('canvas.dock.hand')}
          title={t('canvas.dock.hand')}
          onClick={() => props.onPanModeChange('hand')}
        >
          <Hand size={15} aria-hidden />
        </Button>
      </Tooltip>

      <Tooltip label={t('canvas.dock.add')}>
        <CanvasCreateMenu
          open={createOpen}
          onOpenChange={setCreateOpen}
          trigger={
            <Button variant="ghost" size="icon" aria-label={t('canvas.dock.add')} title={t('canvas.dock.add')}>
              <Plus size={15} aria-hidden />
            </Button>
          }
          onPick={props.onCreate}
        />
      </Tooltip>

      <span className="mx-1 h-5 w-px bg-line-subtle" aria-hidden />

      <Tooltip label={t('canvas.zoom.out')}>
        <Button
          variant="ghost"
          size="icon"
          aria-label={t('canvas.zoom.out')}
          title={t('canvas.zoom.out')}
          onClick={props.onZoomOut}
        >
          <Minus size={15} aria-hidden />
        </Button>
      </Tooltip>

      <Tooltip label={t('canvas.dock.zoomReset')}>
        <Button
          variant="ghost"
          size="sm"
          aria-label={t('canvas.dock.zoomReset')}
          title={t('canvas.dock.zoomReset')}
          onClick={props.onReset}
          className="w-12 tabular-nums text-caption"
        >
          <span data-viewport-zoom-label>{`${Math.round(initialScale * 100)}%`}</span>
        </Button>
      </Tooltip>

      <Tooltip label={t('canvas.zoom.in')}>
        <Button
          variant="ghost"
          size="icon"
          aria-label={t('canvas.zoom.in')}
          title={t('canvas.zoom.in')}
          onClick={props.onZoomIn}
        >
          <Plus size={15} aria-hidden />
        </Button>
      </Tooltip>

      <Tooltip label={t('canvas.zoom.fit')}>
        <Button
          variant="ghost"
          size="icon"
          aria-label={t('canvas.zoom.fit')}
          title={t('canvas.zoom.fit')}
          onClick={props.onFit}
        >
          <Maximize size={15} aria-hidden />
        </Button>
      </Tooltip>

      <span className="mx-1 h-5 w-px bg-line-subtle" aria-hidden />

      <Tooltip label={t('canvas.dock.grid')}>
        <Dropdown
          align="start"
          trigger={
            <Button
              variant="ghost"
              size="icon"
              aria-label={t('canvas.dock.grid')}
              title={t('canvas.dock.grid')}
            >
              <Grid2x2 size={15} aria-hidden />
            </Button>
          }
        >
          {GRID_MODES.map((mode) => (
            <DropdownItem key={mode.value} onSelect={() => props.onGridModeChange(mode.value)}>
              {props.gridMode === mode.value ? (
                <Check size={14} aria-hidden className="text-accent" />
              ) : (
                <span className="w-3.5" aria-hidden />
              )}
              <span>{t(mode.labelKey)}</span>
            </DropdownItem>
          ))}
        </Dropdown>
      </Tooltip>

      <Tooltip label={t('canvas.dock.delete')}>
        <Button
          variant="ghost"
          size="icon"
          disabled={selectionCount === 0}
          aria-label={t('canvas.dock.delete')}
          title={t('canvas.dock.delete')}
          onClick={props.onDeleteSelected}
        >
          <Trash2 size={15} aria-hidden />
        </Button>
      </Tooltip>
      </div>
    </div>
  )
}

