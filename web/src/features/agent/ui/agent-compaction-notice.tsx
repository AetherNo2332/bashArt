import { CheckCircle2, CircleAlert, LoaderCircle, XCircle } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { cn } from '@/shared/ui/cn'
import type { CompactionState } from '../model/types'

/**
 * 上下文压缩提示：进行中 / 已确认 / 失败 / 已取消四态。
 * - 宿主自动压缩（automatic）只展示状态元数据与中性的自动压缩徽章，绝不渲染摘要 / 内部提示词；
 * - 旧 demo（未设 automatic）保留结构化 / 保底检查点徽章与演示文案。
 * 纯展示状态行：失败用 `role="alert"`，其余 `role="status"` + `aria-live`。
 */

const TITLE_KEYS: Record<CompactionState['status'], MessageKey> = {
  running: 'agent.message.compaction.running',
  done: 'agent.message.compaction.done',
  failed: 'agent.message.compaction.failed',
  cancelled: 'agent.message.compaction.cancelled',
}

export function AgentCompactionNotice({ compaction }: { compaction: CompactionState }) {
  const t = useT()
  const { status } = compaction
  const automatic = compaction.automatic === true
  const running = status === 'running'
  const failed = status === 'failed'
  const cancelled = status === 'cancelled'

  const badgeKey: MessageKey = automatic
    ? 'agent.message.compaction.autoBadge'
    : running
      ? 'agent.message.compaction.runningBadge'
      : failed
        ? 'agent.message.compaction.failedBadge'
        : cancelled
          ? 'agent.message.compaction.cancelledBadge'
          : compaction.mode === 'fallback'
            ? 'agent.message.compaction.fallback'
            : 'agent.message.compaction.structured'

  const badgeClass = running
    ? 'bg-accent-soft text-accent'
    : failed
      ? 'bg-danger-soft text-danger'
      : 'bg-sunken text-muted'

  const titleClass = failed ? 'text-danger' : cancelled ? 'text-muted' : 'text-fg'

  return (
    <div
      className="flex items-start gap-3 text-caption leading-5"
      role={failed ? 'alert' : 'status'}
      aria-live={failed ? 'assertive' : 'polite'}
      aria-atomic="true"
      data-agent-compaction-notice=""
      data-compaction-status={status}
      data-compaction-automatic={automatic ? 'true' : undefined}
    >
      {running ? (
        <LoaderCircle aria-hidden="true" className="mt-[1px] size-5 shrink-0 animate-spin text-accent" />
      ) : failed ? (
        <CircleAlert aria-hidden="true" className="mt-[1px] size-5 shrink-0 text-danger" />
      ) : cancelled ? (
        <XCircle aria-hidden="true" className="mt-[1px] size-5 shrink-0 text-faint" />
      ) : (
        <CheckCircle2 aria-hidden="true" className="mt-[1px] size-5 shrink-0 text-muted" />
      )}
      <div className="min-w-0 flex-1 flex flex-col gap-0.5 py-0.5">
        <div className={cn('flex flex-wrap items-center gap-2 text-ui font-medium', titleClass)}>
          <span>{t(TITLE_KEYS[status])}</span>
          <span className={cn('rounded-full px-2 py-0.5 text-label', badgeClass)}>{t(badgeKey)}</span>
        </div>
        {/* 自动压缩只带状态元数据；即便误带 text/meta 也不展示（摘要 / 内部提示词不外露）。 */}
        {!automatic && compaction.text ? <p className="text-muted">{compaction.text}</p> : null}
        {!automatic && compaction.meta ? <div className="text-label text-muted">{compaction.meta}</div> : null}
      </div>
    </div>
  )
}
