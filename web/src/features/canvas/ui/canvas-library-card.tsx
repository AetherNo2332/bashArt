import { useRef, useState } from 'react'
import { Clock3, Frame, Layers3, MoreHorizontal, Shapes } from 'lucide-react'
import { formatDateTime } from '@/i18n'
import { useT } from '@/i18n/react'
import { Dropdown, DropdownItem } from '@/shared/ui/dropdown'
import { Input } from '@/shared/ui/input'
import type { CanvasSummary, CanvasWriteResult } from '../model/library'

export interface CanvasLibraryCardProps {
  canvas: CanvasSummary
  available: boolean
  onOpen: (canvasId: string) => void
  onRename: (canvasId: string, title: string) => Promise<CanvasWriteResult>
  onDelete: (canvasId: string) => void
}

/** 画布目录卡片：预览占位 / 节点数角标 / 标题 / 归属与更新时间 / 重命名与删除菜单。 */
export function CanvasLibraryCard({ canvas, available, onOpen, onRename, onDelete }: CanvasLibraryCardProps) {
  const t = useT()
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState(canvas.title)
  const [saving, setSaving] = useState(false)
  const [renameError, setRenameError] = useState(false)
  const cancelRef = useRef(false)
  // 菜单关闭后 Radix 会把焦点还回触发器，与刚挂载输入框的 autoFocus 抢占，
  // 会在进入编辑态的第一帧触发一次伪 blur；跳过这一次，避免误退出编辑。
  const skipNextBlurRef = useRef(false)

  const startEdit = () => {
    cancelRef.current = false
    skipNextBlurRef.current = true
    setDraft(canvas.title)
    setRenameError(false)
    setEditing(true)
  }

  const cancelEdit = () => {
    cancelRef.current = true
    setEditing(false)
  }

  const commitEdit = async () => {
    if (!editing || saving) return
    const trimmed = draft.trim()
    if (!trimmed || trimmed === canvas.title) {
      setEditing(false)
      return
    }
    setSaving(true)
    const result = await onRename(canvas.id, trimmed)
    setSaving(false)
    if (result.ok) {
      setEditing(false)
    } else {
      setRenameError(true)
    }
  }

  const handleBodyClick = (event: React.MouseEvent<HTMLDivElement>) => {
    if (editing || saving) return
    const target = event.target as HTMLElement
    if (target.closest('button, input, a, [data-card-menu]')) return
    onOpen(canvas.id)
  }

  const handleBodyKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    if (editing || saving) return
    if (event.target !== event.currentTarget) return
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault()
      onOpen(canvas.id)
    }
  }

  return (
    <article
      data-canvas-id={canvas.id}
      className="group relative flex flex-col gap-3 rounded-lg border border-line bg-surface p-4 shadow-xs transition-colors hover:border-line-strong"
    >
      <div
        role="button"
        tabIndex={0}
        aria-label={t('canvas.library.card.open', { title: canvas.title })}
        onClick={handleBodyClick}
        onKeyDown={handleBodyKeyDown}
        className="flex flex-1 flex-col gap-3"
      >
        <div className="relative flex aspect-video items-center justify-center rounded-md bg-sunken">
          <Frame className="size-8 text-faint" aria-hidden />
          <span
            className="absolute left-2 top-2 inline-flex items-center gap-1 rounded-md border border-line-subtle bg-raised px-1.5 py-0.5 text-caption text-muted"
            aria-label={t('canvas.library.card.nodes', { count: canvas.nodeCount })}
          >
            <Layers3 aria-hidden />
            <span>{canvas.nodeCount}</span>
            <span className="sr-only">{t('canvas.library.card.nodesAria')}</span>
          </span>
        </div>

        <div className="flex flex-col gap-1">
          {editing ? (
            <Input
              autoFocus
              aria-label={t('canvas.library.card.nameAria')}
              disabled={saving}
              value={draft}
              onChange={(event) => setDraft(event.target.value)}
              onBlur={() => {
                if (skipNextBlurRef.current) {
                  skipNextBlurRef.current = false
                  return
                }
                if (!cancelRef.current) void commitEdit()
              }}
              onKeyDown={(event) => {
                if (event.key === 'Enter') {
                  event.preventDefault()
                  void commitEdit()
                }
                if (event.key === 'Escape') {
                  event.preventDefault()
                  cancelEdit()
                }
              }}
            />
          ) : (
            <span title={canvas.title} className="truncate text-ui font-medium text-fg">
              {canvas.title}
            </span>
          )}
          {renameError ? (
            <p role="alert" className="text-caption text-danger">
              {t('canvas.library.renameFailed')}
            </p>
          ) : null}
        </div>

        <div className="mt-auto flex items-center justify-between gap-2">
          <span className="inline-flex items-center gap-1 text-caption text-muted">
            <Shapes aria-hidden />
            <span>{t('canvas.library.card.free')}</span>
          </span>
          <time
            dateTime={canvas.updatedAt}
            title={t('canvas.library.card.updatedAt', { time: formatDateTime(new Date(canvas.updatedAt)) })}
            className="inline-flex items-center gap-1 text-caption text-muted"
          >
            <Clock3 aria-hidden />
            <span>{t('canvas.library.card.updatedAt', { time: formatDateTime(new Date(canvas.updatedAt)) })}</span>
          </time>
        </div>
      </div>

      <div data-card-menu className="absolute right-2 top-2">
        <Dropdown
          trigger={
            <button
              type="button"
              aria-label={t('canvas.library.card.menu', { title: canvas.title })}
              disabled={!available}
              className="inline-flex h-8 w-8 items-center justify-center rounded-md text-faint hover:bg-line-subtle hover:text-fg disabled:cursor-not-allowed disabled:text-muted"
            >
              <MoreHorizontal aria-hidden />
            </button>
          }
          align="end"
        >
          <DropdownItem onSelect={startEdit}>
            {t('canvas.library.card.rename')}
          </DropdownItem>
          <DropdownItem destructive disabled={!available} onSelect={() => onDelete(canvas.id)}>
            {t('canvas.library.card.delete')}
          </DropdownItem>
        </Dropdown>
      </div>
    </article>
  )
}
