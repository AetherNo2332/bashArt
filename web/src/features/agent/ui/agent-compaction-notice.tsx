import { CheckCircle2, LoaderCircle } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import type { CompactionState } from '../model/types'

/**
 * 上下文压缩提示：运行中 / 完成双态；胶囊按结构化 / 保底检查点切换。
 * 纯展示状态行，`role="status"` + `aria-live="polite"`。
 */

export function AgentCompactionNotice({ compaction }: { compaction: CompactionState }) {
  const t = useT()
  const running = compaction.status === 'running'
  const badgeKey = running
    ? 'agent.message.compaction.runningBadge'
    : compaction.mode === 'fallback'
      ? 'agent.message.compaction.fallback'
      : 'agent.message.compaction.structured'

  return (
    <div className="flex items-start gap-3 text-caption leading-5" role="status" aria-live="polite">
      {running ? (
        <LoaderCircle className="mt-[1px] size-5 animate-spin text-accent" />
      ) : (
        <CheckCircle2 className="mt-[1px] size-5 text-muted" />
      )}
      <div className="min-w-0 flex-1 flex flex-col gap-0.5 py-0.5">
        <div className="flex flex-wrap items-center gap-2 text-ui font-medium text-fg">
          <span>
            {t(running ? 'agent.message.compaction.running' : 'agent.message.compaction.done')}
          </span>
          <span
            className={`rounded-full px-2 py-0.5 text-label ${
              running ? 'bg-accent-soft text-accent' : 'bg-sunken text-muted'
            }`}
          >
            {t(badgeKey as MessageKey)}
          </span>
        </div>
        {compaction.text ? <p className="text-muted">{compaction.text}</p> : null}
        {compaction.meta ? <div className="text-label text-muted">{compaction.meta}</div> : null}
      </div>
    </div>
  )
}
