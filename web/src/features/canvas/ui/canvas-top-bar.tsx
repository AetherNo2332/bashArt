import type { ReactNode } from 'react'
import { Check, Coins, Menu, PanelsLeftBottom, Search, Share2, Wifi, WifiOff, Workflow } from 'lucide-react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Dropdown, DropdownItem, DropdownSeparator } from '@/shared/ui/dropdown'
import { Tooltip } from '@/shared/ui/tooltip'
import { cn } from '@/shared/ui/cn'
import { selectSaveState, type SaveState } from '../model/selectors'
import { useCanvasStore, type PerformanceMode } from '../model/store'

const MODES: readonly PerformanceMode[] = ['auto', 'balanced', 'performance']

const MODE_LABEL: Record<PerformanceMode, MessageKey> = {
  auto: 'canvas.toolbar.mode.auto',
  balanced: 'canvas.toolbar.mode.balanced',
  performance: 'canvas.toolbar.mode.performance',
}

const MODE_REASON: Record<PerformanceMode, MessageKey> = {
  auto: 'canvas.toolbar.mode.reason.auto',
  balanced: 'canvas.toolbar.mode.reason.balanced',
  performance: 'canvas.toolbar.mode.reason.performance',
}

const SAVE_DOT: Record<SaveState, string> = {
  local: 'bg-warning',
  syncing: 'bg-warning',
  server: 'bg-success',
  error: 'bg-danger',
}

/**
 * 画布顶栏：三列栅格。左簇菜单 + 标题 + 保存/连接状态，中簇视图胶囊，右簇产品控件占位。
 * 性能档位、保存状态、连接状态只读 store；动作回调由页面编排层传入。
 */
export function CanvasTopBar(props: {
  canvasId: string
  headerActions?: ReactNode
  onCreateText: () => void
  onDeleteSelected: () => void
  onFitView: () => void
  onRetryConnection: () => void
}) {
  const t = useT()
  const status = useCanvasStore((state) => state.status)
  const revision = useCanvasStore((state) => state.lastRevision)
  const saveState = useCanvasStore(selectSaveState)
  const selectionCount = useCanvasStore((state) => state.selection.length)
  const mode = useCanvasStore((state) => state.performanceMode)
  const setPerformanceMode = useCanvasStore((state) => state.setPerformanceMode)

  const saveLabel = {
    local: t('canvas.save.local'),
    syncing: t('canvas.save.syncing'),
    server: t('canvas.save.server'),
    error: t('canvas.save.error'),
  }[saveState]

  const statusLabel =
    status === 'loading'
      ? t('canvas.status.loading')
      : status === 'error'
        ? t('canvas.status.error')
        : status === 'degraded'
          ? t('canvas.status.degraded')
          : t('canvas.status.live')

  return (
    <header className="pointer-events-none surface-glass absolute inset-x-0 top-0 z-toolbar h-topbar rounded-none border-b border-line px-4 sm:px-5">
      <div className="grid h-full grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-3">
        {/* 左簇：菜单 + 标题 + 状态 */}
        <div className="pointer-events-auto flex min-w-0 items-center gap-2">
          <Dropdown
            align="start"
            trigger={
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={t('canvas.topbar.menu')}
                title={t('canvas.topbar.menu')}
              >
                <Menu size={16} aria-hidden />
              </Button>
            }
          >
            <DropdownItem onSelect={props.onCreateText}>{t('canvas.toolbar.addText')}</DropdownItem>
            <DropdownItem disabled={selectionCount === 0} onSelect={props.onDeleteSelected}>
              {t('canvas.toolbar.delete')}
            </DropdownItem>
            <DropdownItem onSelect={props.onFitView}>{t('canvas.dock.fit')}</DropdownItem>
            <DropdownSeparator />
            {MODES.map((item) => (
              <DropdownItem key={item} onSelect={() => setPerformanceMode(item, 'manual')}>
                <span
                  className="flex items-center gap-2"
                  title={t(MODE_REASON[item])}
                >
                  {mode === item ? (
                    <Check size={14} aria-hidden className="text-accent" />
                  ) : (
                    <span className="w-3.5" aria-hidden />
                  )}
                  {t(MODE_LABEL[item])}
                </span>
              </DropdownItem>
            ))}
          </Dropdown>

          <span className="max-w-[min(280px,42vw)] truncate text-ui font-medium text-fg">
            {t('canvas.title')}
          </span>
          <span className="truncate font-mono text-caption text-faint">{props.canvasId}</span>
          <span className="shrink-0 rounded-xs bg-sunken px-1.5 py-0.5 text-label text-muted">
            {t('canvas.topbar.project')}
          </span>

          <span
            className="ml-auto flex min-w-0 items-center gap-2 text-caption text-muted"
            data-save-state={saveState}
            aria-live="polite"
          >
            <span
              className={cn('h-1.5 w-1.5 shrink-0 rounded-full', SAVE_DOT[saveState])}
              aria-hidden
            />
            <span className="truncate">{saveLabel}</span>
          </span>

          <span
            className="flex shrink-0 items-center gap-1 text-caption text-muted"
            title={statusLabel}
            data-status={status}
          >
            {status === 'error' ? (
              <WifiOff size={13} aria-hidden />
            ) : (
              <Wifi size={13} aria-hidden />
            )}
            <span className="hidden sm:inline">{statusLabel}</span>
          </span>
          {status === 'error' ? (
            <Button variant="ghost" size="sm" onClick={props.onRetryConnection}>
              {t('canvas.status.retry')}
            </Button>
          ) : null}

          <span className="hidden shrink-0 text-caption text-faint md:inline">
            {t('canvas.status.revision', { revision })}
          </span>
        </div>

        {/* 中簇：视图切换胶囊（对齐老 .canvas-topbar-view-switch：浮簇玻璃轨道 + 32px 圆形图标按钮，当前视图反色实心圆） */}
        <nav
          className="surface-topbar-cluster pointer-events-auto hidden items-center gap-1 rounded-full p-1 xl:flex"
          aria-label={t('canvas.topbar.tabs')}
        >
          <Tooltip label={t('canvas.topbar.tabs.canvas')}>
            <button
              type="button"
              aria-label={t('canvas.topbar.tabs.canvas')}
              aria-pressed="true"
              className="grid size-8 place-items-center rounded-full border-0 bg-canvas-view-switch-active-bg p-0 text-canvas-view-switch-active-fg shadow-canvas-view-switch-active outline-none transition-colors duration-[var(--motion-dur-fast)] ease-out-soft focus-visible:ring-2 focus-visible:ring-focus [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:stroke-[1.75]"
            >
              <Workflow aria-hidden />
            </button>
          </Tooltip>
          <Tooltip label={t('canvas.panel.gap.assets')}>
            <button
              type="button"
              disabled
              aria-label={t('canvas.topbar.tabs.assets')}
              className="grid size-8 place-items-center rounded-full border-0 bg-transparent p-0 text-node-muted outline-none transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:bg-canvas-toolbar-item-hover hover:text-node-text disabled:cursor-not-allowed disabled:bg-transparent disabled:text-faint disabled:hover:bg-transparent disabled:hover:text-faint focus-visible:ring-2 focus-visible:ring-focus [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:stroke-[1.75]"
            >
              <PanelsLeftBottom aria-hidden />
            </button>
          </Tooltip>
        </nav>

        {/* 右簇：产品控件 + 占位入口 */}
        <div className="pointer-events-auto flex items-center justify-end gap-1.5">
          {props.headerActions}
          <Tooltip label={t('canvas.dock.pending')}>
            <Button variant="ghost" size="icon-sm" disabled aria-label={t('canvas.topbar.search')}>
              <Search size={16} aria-hidden />
            </Button>
          </Tooltip>
          <Tooltip label={t('canvas.dock.pending')}>
            <Button variant="ghost" size="icon-sm" disabled aria-label={t('canvas.topbar.credits')}>
              <Coins size={16} aria-hidden />
            </Button>
          </Tooltip>
          <Tooltip label={t('canvas.dock.pending')}>
            <Button variant="ghost" size="icon-sm" disabled aria-label={t('canvas.topbar.share')}>
              <Share2 size={16} aria-hidden />
            </Button>
          </Tooltip>
        </div>
      </div>
    </header>
  )
}
