import { useState } from 'react'
import { ChevronDown, Layers } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import type { MediaBatch, MediaBatchItem } from '../model/types'

/**
 * 批量生成进度条：折叠行计数 + 进度条 + 状态格网格 + 失败清单。
 * 格子定位走注入端口；无端口时 disabled 占位。
 */

const CELL_TONE: Record<MediaBatchItem['status'], string> = {
  pending: 'bg-control-surface-hover',
  submitted: 'bg-accent animate-agent-progress',
  succeeded: 'bg-success',
  failed: 'bg-danger',
  cancelled: 'bg-line-strong',
}

const CELL_KEY: Record<MediaBatchItem['status'], string> = {
  pending: 'agent.message.batch.pending',
  submitted: 'agent.message.batch.submitted',
  succeeded: 'agent.message.batch.succeeded',
  failed: 'agent.message.batch.failedStatus',
  cancelled: 'agent.message.batch.cancelled',
}

interface AgentMediaBatchBarProps {
  batch: MediaBatch
  onFocusNode?: (nodeId: string) => void
}

export function AgentMediaBatchBar({ batch, onFocusNode }: AgentMediaBatchBarProps) {
  const t = useT()
  const [expanded, setExpanded] = useState(false)

  const succeeded = batch.items.filter((item) => item.status === 'succeeded').length
  const submitted = batch.items.filter((item) => item.status === 'submitted').length
  const failed = batch.items.filter((item) => item.status === 'failed').length
  const finished = succeeded + failed
  const ratio = batch.total > 0 ? Math.min(1, finished / batch.total) : 0

  return (
    <section className="flex flex-col gap-1.5 rounded-xl bg-control-surface px-3 py-2" aria-label={t('agent.message.batch.title')}>
      <button
        type="button"
        aria-expanded={expanded}
        onClick={() => setExpanded((value) => !value)}
        className="flex w-full items-center gap-2 px-1 py-1.5 text-left text-caption"
      >
        <Layers className="size-3.5 text-accent" />
        <span className="font-semibold text-fg">{t('agent.message.batch.title')}</span>
        <span className="text-label tabular-nums text-muted">
          {t('agent.message.batch.done', { succeeded, total: batch.total })}
        </span>
        {submitted > 0 ? (
          <span className="text-label tabular-nums text-muted">{t('agent.message.batch.submitted', { count: submitted })}</span>
        ) : null}
        {failed > 0 ? (
          <span className="text-label tabular-nums text-danger">{t('agent.message.batch.failed', { count: failed })}</span>
        ) : null}
        <ChevronDown className={`size-3.5 text-faint transition-transform ${expanded ? 'rotate-90' : ''}`} />
      </button>

      <div
        className="h-1 overflow-hidden rounded-full bg-control-surface"
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={batch.total}
        aria-valuenow={finished}
      >
        <div className="h-full rounded-full bg-accent" style={{ width: `${ratio * 100}%` }} />
      </div>

      <div className="mt-2 grid gap-1" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(14px, 1fr))' }}>
        {batch.items.map((item) => (
          <button
            key={item.index}
            type="button"
            disabled={!onFocusNode || !item.nodeId}
            aria-label={t('agent.message.batch.cellAria', {
              index: item.index + 1,
              title: item.title,
              status: t(CELL_KEY[item.status] as MessageKey),
            })}
            onClick={() => onFocusNode?.(item.nodeId ?? '')}
            className={`h-2.5 rounded-sm ${CELL_TONE[item.status]} disabled:cursor-not-allowed`}
          />
        ))}
      </div>

      {expanded && failed > 0 ? (
        <ul className="flex flex-col gap-1 text-label text-muted">
          {batch.items
            .filter((item) => item.status === 'failed')
            .map((item) => (
              <li key={item.index}>
                #{item.index + 1} {item.title}
                {item.error ? `：${item.error}` : ''}
              </li>
            ))}
        </ul>
      ) : null}
    </section>
  )
}
