import { useMemo, useState } from 'react'
import { Plus, RotateCcw, Search } from 'lucide-react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { createUnavailableCanvasLibraryPorts } from '../api/canvas-library-unavailable'
import { useCanvasLibrary } from '../hooks/use-canvas-library'
import { filterAndSortCanvases, type CanvasSort } from '../model/library'
import type { CanvasLibraryPorts } from '../model/ports'
import { CanvasLibraryCard } from './canvas-library-card'
import {
  LibraryEmptyState,
  LibraryErrorState,
  LibraryLoading,
  LibraryNoResultsState,
  LibraryUnavailableNotice,
} from './canvas-library-states'

/** 缺省回退：模块级稳定常量，避免每次 render 新建端口导致 effect 循环。 */
const UNAVAILABLE_PORTS = createUnavailableCanvasLibraryPorts()

const SORT_OPTIONS: readonly { value: CanvasSort; key: MessageKey }[] = [
  { value: 'updated', key: 'canvas.library.sort.updated' },
  { value: 'name', key: 'canvas.library.sort.name' },
  { value: 'nodes', key: 'canvas.library.sort.nodes' },
]

export interface CanvasLibraryPageProps {
  /** 装配层注入的目录端口；缺省回退未接入占位，页面仍完整渲染外壳与空态。 */
  ports?: CanvasLibraryPorts
  /** 打开画布（路由跳转由装配层接线）。 */
  onOpen?: (canvasId: string) => void
}

export function CanvasLibraryPage({ ports: propPorts, onOpen }: CanvasLibraryPageProps) {
  const t = useT()
  const ports = propPorts ?? UNAVAILABLE_PORTS
  const list = useCanvasLibrary(ports)

  const [keyword, setKeyword] = useState('')
  const [sort, setSort] = useState<CanvasSort>('updated')
  const [creating, setCreating] = useState(false)
  const [pendingDeleteId, setPendingDeleteId] = useState<string | null>(null)
  const [pageAlert, setPageAlert] = useState<string | null>(null)

  const filtered = useMemo(
    () => filterAndSortCanvases(list.canvases, { keyword, sort }),
    [list.canvases, keyword, sort],
  )

  const hasActiveFilter = keyword.trim() !== '' || sort !== 'updated'
  const resetFilters = () => {
    setKeyword('')
    setSort('updated')
  }

  const createNew = async () => {
    if (!list.available || creating) return
    setCreating(true)
    setPageAlert(null)
    const result = await list.createCanvas(t('canvas.library.defaultTitle', { n: list.canvases.length + 1 }))
    setCreating(false)
    if (result.ok) {
      onOpen?.(result.canvasId)
    } else {
      setPageAlert(t('canvas.library.createFailed'))
    }
  }

  const pendingDeleteCanvas = list.canvases.find((canvas) => canvas.id === pendingDeleteId) ?? null

  const confirmDelete = async () => {
    if (pendingDeleteId === null) return
    setPageAlert(null)
    const result = await list.deleteCanvas(pendingDeleteId)
    setPendingDeleteId(null)
    if (!result.ok) setPageAlert(t('canvas.library.deleteFailed'))
  }

  const newButton = (
    <Button
      data-library-new
      variant="default"
      disabled={!list.available || creating}
      onClick={() => void createNew()}
    >
      <Plus aria-hidden />
      {creating ? t('canvas.library.creating') : t('canvas.library.new')}
    </Button>
  )

  return (
    <div className="flex h-full flex-col gap-4 p-4">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <h1 className="text-title font-semibold text-fg">{t('canvas.library.title')}</h1>
            <span className="rounded-md border border-line-subtle bg-surface px-1.5 py-0.5 text-caption text-muted">
              {t('canvas.library.count', { count: list.canvases.length })}
            </span>
          </div>
          <p className="mt-1 text-body text-muted">{t('canvas.library.subtitle')}</p>
        </div>
        {newButton}
      </header>

      {pageAlert ? (
        <div role="alert" data-library-alert className="rounded-lg border border-line-subtle bg-danger-soft p-3 text-caption text-danger">
          {pageAlert}
        </div>
      ) : null}

      {!list.available ? <LibraryUnavailableNotice notice={t('canvas.library.unavailableNotice')} /> : null}

      <section aria-label={t('canvas.library.toolbarLabel')} className="flex flex-wrap items-center gap-2">
        <div className="relative max-w-64 flex-1">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-faint" aria-hidden />
          <Input
            className="pl-8"
            placeholder={t('canvas.library.searchPlaceholder')}
            aria-label={t('canvas.library.searchAria')}
            value={keyword}
            onChange={(event) => setKeyword(event.target.value)}
          />
        </div>
        <Select
          className="max-w-36"
          aria-label={t('canvas.library.sortLabel')}
          value={sort}
          onValueChange={(value) => setSort(value as CanvasSort)}
          options={SORT_OPTIONS.map((option) => ({
            value: option.value,
            label: t(option.key),
          }))}
        />
        {hasActiveFilter ? (
          <Button variant="ghost" size="sm" onClick={resetFilters}>
            <RotateCcw aria-hidden />
            {t('canvas.library.reset')}
          </Button>
        ) : null}
      </section>

      {list.loading && list.canvases.length === 0 ? (
        <LibraryLoading label={t('canvas.library.loading')} />
      ) : list.error && list.canvases.length === 0 ? (
        <LibraryErrorState
          title={t('canvas.library.errorTitle')}
          hint={t('canvas.library.errorHint')}
          retryLabel={t('canvas.library.retry')}
          onRetry={list.reload}
        />
      ) : list.canvases.length === 0 ? (
        <LibraryEmptyState
          title={t('canvas.library.emptyTitle')}
          hint={t('canvas.library.emptyHint')}
          action={newButton}
        />
      ) : filtered.length === 0 ? (
        <LibraryNoResultsState
          title={t('canvas.library.noResults', { keyword: keyword.trim() })}
          hint={t('canvas.library.noResultsHint')}
          clearLabel={t('canvas.library.clearFilters')}
          onClear={resetFilters}
        />
      ) : (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-[repeat(auto-fill,minmax(248px,1fr))]">
          {filtered.map((canvas) => (
            <CanvasLibraryCard
              key={canvas.id}
              canvas={canvas}
              available={list.available}
              onOpen={(id) => onOpen?.(id)}
              onRename={list.renameCanvas}
              onDelete={setPendingDeleteId}
            />
          ))}
        </div>
      )}

      <ConfirmDialog
        open={pendingDeleteId !== null}
        title={t('canvas.library.delete.title')}
        description={t('canvas.library.delete.body', { title: pendingDeleteCanvas?.title ?? '' })}
        confirmLabel={t('canvas.library.delete.confirm')}
        cancelLabel={t('canvas.library.delete.cancel')}
        danger
        onConfirm={() => void confirmDelete()}
        onCancel={() => setPendingDeleteId(null)}
      />
    </div>
  )
}
