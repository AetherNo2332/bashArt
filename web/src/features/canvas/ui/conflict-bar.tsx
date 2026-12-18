import { useState } from 'react'
import { X } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import type { ConflictActionId } from '../model/conflicts'
import { CONFLICT_ACTION_LABELS, describeConflict, reasonLabel } from '../model/conflicts'
import { useCanvasStore, type ConflictEntry } from '../model/store'

type ConflictActions = {
  acceptServer: (conflict: { id: string; nodeId: string; path?: string }) => Promise<void>
  reread: (conflict: { id: string }) => Promise<void>
  retryDraft: (conflict: { id: string; nodeId: string; path?: string }) => Promise<void>
  forceRetry: (conflict: { id: string; nodeId: string }) => Promise<void>
  exportDraft: (conflict: { id: string }) => Promise<void>
}

/**
 * 冲突条：每类冲突都给三项明确动作，全部二次确认，
 * 动作经 flight ref 防重复提交（在 useConflictActions 内）。
 */
export function ConflictBar({ conflicts }: { conflicts: ConflictActions }) {
  const t = useT()
  const entries = useCanvasStore((state) => state.conflicts)
  const dismiss = useCanvasStore((state) => state.dismissConflict)
  const [pending, setPending] = useState<{
    entry: ConflictEntry
    action: ConflictActionId
  } | null>(null)

  if (entries.length === 0) return null

  const execute = async (entry: ConflictEntry, action: ConflictActionId) => {
    switch (action) {
      case 'accept-server':
        await conflicts.acceptServer(entry)
        return
      case 'reread':
        await conflicts.reread(entry)
        return
      case 'retry-draft':
        await conflicts.retryDraft(entry)
        return
      case 'force-retry':
        await conflicts.forceRetry(entry)
        return
      case 'export-draft':
        await conflicts.exportDraft(entry)
        return
      default:
        return
    }
  }

  return (
    <section
      className="absolute bottom-[calc(var(--canvas-inset-y)+var(--space-16))] left-1/2 z-panel flex w-80 -translate-x-1/2 flex-col gap-2"
      aria-label={t('canvas.a11y.conflict')}
    >
      <div className="text-caption font-medium text-node-muted">{t('canvas.conflict.title')}</div>
      {entries.map((entry) => {
        const view = describeConflict(entry)
        const message =
          entry.kind === 'superseded'
            ? t(view.messageKey)
            : t(view.messageKey, { reason: t(reasonLabel(entry.reason)) })
        return (
          <article
            key={entry.id}
            className="rounded-lg border border-line bg-canvas-panel p-2.5 shadow-[var(--canvas-panel-shadow)] backdrop-blur-[var(--canvas-dock-blur)]"
            data-conflict-kind={entry.kind}
          >
            <div className="flex items-start gap-2">
              <p className="min-w-0 flex-1 text-caption leading-[var(--lh-body)] text-fg">
                {message}
                {entry.path ? (
                  <span className="ml-1 font-mono text-label text-faint">{entry.path}</span>
                ) : null}
              </p>
              <button
                type="button"
                className="rounded p-0.5 text-faint transition-colors duration-[var(--motion-dur-fast)] hover:text-fg"
                aria-label={t('canvas.conflict.actions.dismiss')}
                onClick={() => dismiss(entry.id)}
              >
                <X size={12} aria-hidden />
              </button>
            </div>
            <div className="mt-2 flex flex-wrap gap-1.5">
              {view.actions.map((action) => (
                <Button
                  key={action}
                  size="sm"
                  variant={action === 'accept-server' || action === 'reread' ? 'default' : 'ghost'}
                  onClick={() => setPending({ entry, action })}
                >
                  {t(CONFLICT_ACTION_LABELS[action])}
                </Button>
              ))}
            </div>
          </article>
        )
      })}

      <ConfirmDialog
        open={pending !== null}
        title={t('canvas.conflict.confirmTitle')}
        description={t('canvas.conflict.confirmBody')}
        confirmLabel={t('canvas.conflict.confirm')}
        cancelLabel={t('canvas.conflict.cancel')}
        danger={pending?.action === 'force-retry'}
        onCancel={() => setPending(null)}
        onConfirm={() => {
          const next = pending
          setPending(null)
          if (next) void execute(next.entry, next.action)
        }}
      />
    </section>
  )
}