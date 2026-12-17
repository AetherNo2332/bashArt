import { Activity } from 'lucide-react'
import { formatDateTime } from '@/i18n'
import { useT } from '@/i18n/react'
import { formatTokenCount } from '../model/context-usage'
import { useAgentStore } from '../model/store'

/**
 * 上下文轨迹视图：统计卡 + 请求明细壳。
 * 轨迹数据缺口 B-02/B-03；未收到模型请求时显示空态占位。
 */

export function AgentContextTrace() {
  const t = useT()
  const stats = useAgentStore((state) => state.traceStats)
  const rows = useAgentStore((state) => state.traceRows)

  if (stats.requests === 0 && rows.length === 0) {
    return (
      <div className="flex min-h-0 flex-1 flex-col items-center justify-center gap-2 px-6 py-8 text-center">
        <Activity className="size-5 text-faint" />
        <span className="text-caption text-muted">{t('agent.trace.empty')}</span>
      </div>
    )
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-3 py-3">
      <div className="grid grid-cols-3 gap-2">
        <div className="flex flex-col gap-1 rounded-md bg-sunken px-3 py-2">
          <span className="text-caption text-muted">{t('agent.trace.stats.used')}</span>
          <span className="text-ui font-medium text-fg">{formatTokenCount(stats.totalUsed)}</span>
        </div>
        <div className="flex flex-col gap-1 rounded-md bg-sunken px-3 py-2">
          <span className="text-caption text-muted">{t('agent.trace.stats.cache')}</span>
          <span className="text-ui font-medium text-fg">
            {stats.cacheHitRatio === null ? '–' : `${Math.round(stats.cacheHitRatio * 100)}%`}
          </span>
        </div>
        <div className="flex flex-col gap-1 rounded-md bg-sunken px-3 py-2">
          <span className="text-caption text-muted">{t('agent.trace.requests')}</span>
          <span className="text-ui font-medium text-fg">{stats.requests}</span>
        </div>
      </div>

      <div className="flex flex-col gap-1.5">
        {rows.map((row) => (
          <div
            key={row.id}
            className="flex items-center gap-3 rounded-md border border-line-subtle bg-surface px-3 py-2"
          >
            <span className="min-w-0 flex-1 truncate text-ui text-fg">{row.modelId}</span>
            <span className="font-mono text-caption text-muted">{formatTokenCount(row.used)}</span>
            <span className="font-mono text-caption text-faint">{formatTokenCount(row.cached)}</span>
            <span className="text-caption text-faint">{formatDateTime(row.at)}</span>
          </div>
        ))}
      </div>
    </div>
  )
}
