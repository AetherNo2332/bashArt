import { useState } from 'react'
import type { ButtonHTMLAttributes, Ref } from 'react'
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
import { Dropdown, DropdownItem } from '@/shared/ui/dropdown'
import { cn } from '@/shared/ui/cn'
import { Tooltip } from '@/shared/ui/tooltip'
import type { GridMode } from '../model/viewport'
import type { KnownNodeType } from '../model/types'
import type { ViewportController } from '../model/viewport-controller'
import { useCanvasStore } from '../model/store'
import { CanvasCreateMenu } from './canvas-create-menu'

/**
 * 底部居中胶囊 dock：框选 / 抓手、添加节点、缩放 / 适配、网格、删除选中。
 * 条目高 32（图标），材质走 surface-float；所有按钮带 Tooltip 与 aria-label。
 *
 * 配色对齐老项目 dock 语义（canvas-theme.ts toolbar / canvas-aceternity-style.ts）：
 * - 普通命令：默认 `--canvas-toolbar-item`，hover `--canvas-toolbar-item-hover`，按下/展开 `--canvas-toolbar-active-*`；
 * - 抓手 / 框选：老 `.canvas-dock-switch` 分段开关（role=radio + aria-checked=true），
 *   轨道 `--canvas-toolbar-item-hover`，选中为抬起的实底滑块 `--canvas-toolbar-thumb` + `--canvas-toolbar-thumb-fg`，
 *   不再用反相主按钮实底（bg-accent）表达普通选中态。
 */

const GRID_MODES: ReadonlyArray<{ value: GridMode; labelKey: MessageKey }> = [
  { value: 'dots', labelKey: 'canvas.grid.dots' },
  { value: 'lines', labelKey: 'canvas.grid.lines' },
  { value: 'blank', labelKey: 'canvas.grid.blank' },
]

const TOOL_MODES: ReadonlyArray<{
  value: 'select' | 'hand'
  icon: typeof MousePointer2
  labelKey: MessageKey
}> = [
  { value: 'select', icon: MousePointer2, labelKey: 'canvas.dock.select' },
  { value: 'hand', icon: Hand, labelKey: 'canvas.dock.hand' },
]

type DockButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & {
  ref?: Ref<HTMLButtonElement>
  tone?: 'danger'
}

/** dock 内单条命令：透明底、hover / active 走画布 toolbar 语义色（对齐老 .aceternity-dock-command）。 */
function DockButton({ className, tone, ref, ...rest }: DockButtonProps) {
  return (
    <button
      ref={ref}
      type="button"
      className={cn(
        'inline-flex size-8 shrink-0 items-center justify-center rounded-md border-0 bg-transparent p-0 transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
        'text-canvas-toolbar-item hover:bg-canvas-toolbar-item-hover hover:text-canvas-toolbar-item',
        'active:bg-canvas-toolbar-active-bg active:text-canvas-toolbar-active-fg',
        'data-[state=open]:bg-canvas-toolbar-active-bg data-[state=open]:text-canvas-toolbar-active-fg',
        'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-focus',
        'disabled:cursor-not-allowed disabled:bg-transparent disabled:text-faint disabled:hover:bg-transparent disabled:hover:text-faint disabled:active:bg-transparent disabled:active:text-faint',
        tone === 'danger' && 'text-danger! hover:text-danger! active:text-danger! data-[state=open]:text-danger!',
        '[&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:stroke-[1.75]',
        className,
      )}
      {...rest}
    />
  )
}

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
        className="surface-float pointer-events-auto flex items-center gap-0.5 rounded-lg p-2"
      >
        <div
          role="radiogroup"
          aria-label={t('canvas.dock.group')}
          className="inline-flex items-center gap-0.5 rounded-[10px] bg-canvas-toolbar-item-hover p-0.5"
        >
          {TOOL_MODES.map((option) => {
            const Icon = option.icon
            const checked = props.panMode === option.value
            return (
              <Tooltip key={option.value} label={t(option.labelKey)}>
                <button
                  type="button"
                  role="radio"
                  aria-checked={checked}
                  aria-label={t(option.labelKey)}
                  title={t(option.labelKey)}
                  data-selected={checked ? 'true' : undefined}
                  onClick={() => props.onPanModeChange(option.value)}
                  className={cn(
                    'relative grid size-7 place-items-center rounded-md border-0 bg-transparent p-0 transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
                    '[&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:stroke-[1.75]',
                    'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-focus',
                    checked
                      ? 'bg-canvas-toolbar-thumb text-canvas-toolbar-thumb-fg shadow-canvas-toolbar-thumb opacity-100 [&_svg]:stroke-2'
                      : 'text-canvas-toolbar-item opacity-[0.62] hover:opacity-90',
                  )}
                >
                  <Icon aria-hidden />
                </button>
              </Tooltip>
            )
          })}
        </div>

        <Tooltip label={t('canvas.dock.add')}>
          <CanvasCreateMenu
            open={createOpen}
            onOpenChange={setCreateOpen}
            trigger={
              <DockButton aria-label={t('canvas.dock.add')} title={t('canvas.dock.add')}>
                <Plus aria-hidden />
              </DockButton>
            }
            onPick={props.onCreate}
          />
        </Tooltip>

        <span className="mx-1 h-4 w-px bg-line-subtle" aria-hidden />

        <Tooltip label={t('canvas.zoom.out')}>
          <DockButton
            aria-label={t('canvas.zoom.out')}
            title={t('canvas.zoom.out')}
            onClick={props.onZoomOut}
          >
            <Minus aria-hidden />
          </DockButton>
        </Tooltip>

        <Tooltip label={t('canvas.dock.zoomReset')}>
          <DockButton
            aria-label={t('canvas.dock.zoomReset')}
            title={t('canvas.dock.zoomReset')}
            onClick={props.onReset}
            className="w-12 tabular-nums text-caption"
          >
            <span data-viewport-zoom-label>{`${Math.round(initialScale * 100)}%`}</span>
          </DockButton>
        </Tooltip>

        <Tooltip label={t('canvas.zoom.in')}>
          <DockButton
            aria-label={t('canvas.zoom.in')}
            title={t('canvas.zoom.in')}
            onClick={props.onZoomIn}
          >
            <Plus aria-hidden />
          </DockButton>
        </Tooltip>

        <Tooltip label={t('canvas.zoom.fit')}>
          <DockButton
            aria-label={t('canvas.zoom.fit')}
            title={t('canvas.zoom.fit')}
            onClick={props.onFit}
          >
            <Maximize aria-hidden />
          </DockButton>
        </Tooltip>

        <span className="mx-1 h-4 w-px bg-line-subtle" aria-hidden />

        <Tooltip label={t('canvas.dock.grid')}>
          <Dropdown
            align="start"
            trigger={
              <DockButton aria-label={t('canvas.dock.grid')} title={t('canvas.dock.grid')}>
                <Grid2x2 aria-hidden />
              </DockButton>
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
          <DockButton
            tone="danger"
            disabled={selectionCount === 0}
            aria-label={t('canvas.dock.delete')}
            title={t('canvas.dock.delete')}
            onClick={props.onDeleteSelected}
          >
            <Trash2 aria-hidden />
          </DockButton>
        </Tooltip>
      </div>
    </div>
  )
}