import type { ReactNode } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import { Tag } from '@/shared/ui/tag'
import { useSystemPerformance } from '../hooks/use-system-performance'
import { formatBytes, formatStorageDate, formatUptime } from '../model/format'
import { viewObservabilityStatus } from '../model/observability-view'
import type { AdminPorts } from '../model/ports'
import type { AdminPerformanceSnapshot } from '../model/types'

/**
 * 系统性能只读面板（observability 能力包）。
 *
 * 信息层级：状态徽章 + 采集时刻 + 进程运行时 → 装配摘要 → 数据库连接池 → Redis → 迁移状态。
 * 后端对完整快照的 503 是「某项上游不可用」的事实：此时只展示进程 + 装配摘要两段，
 * 数据库 / Redis 段整段不渲染（不留 0 值卡片），并用 Notice 携带后端 wire code。
 * 刷新失败保留上次成功快照并以 stale 徽标 / Notice 明示非当前状态。
 * 无写动作（后端本就没有缓存清理端点），无自动刷新，只有手工重读。
 */

/** 状态徽标由后端 `snapshot.status` 与本地 stale 事实派生；不重算健康度。 */
function statusBadge(snapshot: AdminPerformanceSnapshot | null, stale: boolean) {
  if (stale) return { tone: 'warning' as const, key: 'admin.systemPerformance.status.stale' as const }
  if (snapshot === null) {
    return { tone: 'warning' as const, key: 'admin.systemPerformance.status.partial' as const }
  }
  const view = viewObservabilityStatus(snapshot)
  if (view.status === 'healthy') {
    return { tone: 'success' as const, key: 'admin.systemPerformance.status.healthy' as const }
  }
  if (view.status === 'degraded') {
    return { tone: 'warning' as const, key: 'admin.systemPerformance.status.degraded' as const }
  }
  return { tone: 'warning' as const, key: 'admin.systemPerformance.status.partial' as const }
}

function Metric(props: { label: string; value: string }) {
  return (
    <div className="flex items-start justify-between gap-2 text-caption">
      <dt className="shrink-0 text-muted">{props.label}</dt>
      <dd className="min-w-0 flex-1 break-words text-right font-mono text-fg">{props.value}</dd>
    </div>
  )
}

function Section(props: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
      <p className="text-caption font-semibold text-muted">{props.title}</p>
      <dl className="grid gap-2 sm:grid-cols-2">{props.children}</dl>
    </section>
  )
}

export function SystemPerformancePane(props: { ports: AdminPorts }) {
  const t = useT()
  const ctrl = useSystemPerformance(props.ports)
  const { status, snapshot, process, notice, refreshing, stale } = ctrl

  if (status === 'loading' || process === null) {
    return (
      <EmptyState
        variant="muted"
        title={t('admin.systemPerformance.unavailable')}
        description={t('admin.systemPerformance.description')}
      />
    )
  }

  const runtime = process.process
  const build = process.build
  const badge = statusBadge(snapshot, stale)

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <Tag tone={badge.tone}>{t(badge.key)}</Tag>
          <Tag tone="default">
            {t('admin.systemPerformance.collectedAt', {
              time: formatStorageDate(process.collected_at),
            })}
          </Tag>
          <Tag tone="info">{t('admin.systemPerformance.readonly')}</Tag>
        </div>
        <Button variant="ghost" size="sm" disabled={refreshing} onClick={ctrl.reload}>
          {refreshing ? t('admin.systemPerformance.refreshing') : t('admin.systemPerformance.refresh')}
        </Button>
      </div>

      {notice ? (
        <Notice tone={notice.tone}>{t(notice.messageKey, notice.params)}</Notice>
      ) : null}

      <Section title={t('admin.systemPerformance.section.process')}>
        <Metric label={t('admin.systemPerformance.uptime')} value={formatUptime(runtime.uptime_seconds)} />
        <Metric label={t('admin.systemPerformance.goVersion')} value={runtime.go_version || '—'} />
        <Metric
          label={t('admin.systemPerformance.platform')}
          value={`${runtime.os || '—'} / ${runtime.arch || '—'}`}
        />
        <Metric label={t('admin.systemPerformance.numCpu')} value={String(runtime.num_cpu)} />
        <Metric label={t('admin.systemPerformance.gomaxprocs')} value={String(runtime.gomaxprocs)} />
        <Metric label={t('admin.systemPerformance.goroutines')} value={String(runtime.goroutines)} />
        <Metric
          label={t('admin.systemPerformance.heapAlloc')}
          value={formatBytes(runtime.heap_alloc_bytes)}
        />
        <Metric label={t('admin.systemPerformance.heapSys')} value={formatBytes(runtime.heap_sys_bytes)} />
        <Metric
          label={t('admin.systemPerformance.heapObjects')}
          value={String(runtime.heap_objects)}
        />
        <Metric label={t('admin.systemPerformance.sysBytes')} value={formatBytes(runtime.sys_bytes)} />
        <Metric label={t('admin.systemPerformance.gcCount')} value={String(runtime.gc_count)} />
        <Metric
          label={t('admin.systemPerformance.lastGcAt')}
          value={formatStorageDate(runtime.last_gc_at ?? '')}
        />
      </Section>

      <Section title={t('admin.systemPerformance.section.build')}>
        <Metric label={t('admin.systemPerformance.version')} value={build.version || '—'} />
        <Metric label={t('admin.systemPerformance.revision')} value={build.revision || '—'} />
        <Metric
          label={t('admin.systemPerformance.databaseDriver')}
          value={build.database_driver || '—'}
        />
      </Section>

      {snapshot !== null ? (
        <>
          <Section title={t('admin.systemPerformance.section.database')}>
            <Metric
              label={t('admin.systemPerformance.db.pingLatency')}
              value={`${snapshot.database.ping_latency_ms} ms`}
            />
            <Metric
              label={t('admin.systemPerformance.db.maxOpen')}
              value={String(snapshot.database.max_open_connections)}
            />
            <Metric
              label={t('admin.systemPerformance.db.open')}
              value={String(snapshot.database.open_connections)}
            />
            <Metric
              label={t('admin.systemPerformance.db.inUse')}
              value={String(snapshot.database.in_use)}
            />
            <Metric label={t('admin.systemPerformance.db.idle')} value={String(snapshot.database.idle)} />
            <Metric
              label={t('admin.systemPerformance.db.waitCount')}
              value={String(snapshot.database.wait_count)}
            />
            <Metric
              label={t('admin.systemPerformance.db.waitDuration')}
              value={`${snapshot.database.wait_duration_ms} ms`}
            />
            <Metric
              label={t('admin.systemPerformance.db.maxIdleClosed')}
              value={String(snapshot.database.max_idle_closed)}
            />
            <Metric
              label={t('admin.systemPerformance.db.maxLifetimeClosed')}
              value={String(snapshot.database.max_lifetime_closed)}
            />
            <Metric
              label={t('admin.systemPerformance.db.databaseBytes')}
              value={formatBytes(snapshot.database.database_bytes)}
            />
          </Section>

          <Section title={t('admin.systemPerformance.section.redis')}>
            <Metric
              label={t('admin.systemPerformance.redis.latency')}
              value={`${snapshot.redis.latency_ms} ms`}
            />
            <Metric label={t('admin.systemPerformance.redis.keys')} value={String(snapshot.redis.keys)} />
            {/* 以下 6 项是本站 go-redis 客户端连接池的本地读数，不是 Redis 服务端指标。 */}
            <Metric
              label={t('admin.systemPerformance.redis.pool.total')}
              value={String(snapshot.redis.pool.total_conns)}
            />
            <Metric
              label={t('admin.systemPerformance.redis.pool.idle')}
              value={String(snapshot.redis.pool.idle_conns)}
            />
            <Metric
              label={t('admin.systemPerformance.redis.pool.pending')}
              value={String(snapshot.redis.pool.pending_requests)}
            />
            <Metric
              label={t('admin.systemPerformance.redis.pool.hits')}
              value={String(snapshot.redis.pool.hits)}
            />
            <Metric
              label={t('admin.systemPerformance.redis.pool.misses')}
              value={String(snapshot.redis.pool.misses)}
            />
            <Metric
              label={t('admin.systemPerformance.redis.pool.timeouts')}
              value={String(snapshot.redis.pool.timeouts)}
            />
            <Metric label={t('admin.systemPerformance.redis.version')} value={snapshot.redis.version || '—'} />
            <Metric
              label={t('admin.systemPerformance.redis.uptime')}
              value={formatUptime(snapshot.redis.uptime_seconds)}
            />
            <Metric
              label={t('admin.systemPerformance.redis.usedMemory')}
              value={formatBytes(snapshot.redis.used_memory_bytes)}
            />
            <Metric
              label={t('admin.systemPerformance.redis.peakMemory')}
              value={formatBytes(snapshot.redis.peak_memory_bytes)}
            />
            {/* 后端约定 max_memory_bytes=0 表示服务端未设内存上限，故不退化成 `0 B`。 */}
            <Metric
              label={t('admin.systemPerformance.redis.maxMemory')}
              value={
                snapshot.redis.max_memory_bytes === 0 ? '—' : formatBytes(snapshot.redis.max_memory_bytes)
              }
            />
            <Metric
              label={t('admin.systemPerformance.redis.maxMemoryPolicy')}
              value={snapshot.redis.max_memory_policy || '—'}
            />
            <Metric
              label={t('admin.systemPerformance.redis.connectedClients')}
              value={String(snapshot.redis.connected_clients)}
            />
            <Metric
              label={t('admin.systemPerformance.redis.blockedClients')}
              value={String(snapshot.redis.blocked_clients)}
            />
            <Metric
              label={t('admin.systemPerformance.redis.opsPerSecond')}
              value={String(snapshot.redis.ops_per_second)}
            />
            <Metric
              label={t('admin.systemPerformance.redis.keyspaceHits')}
              value={String(snapshot.redis.keyspace_hits)}
            />
            <Metric
              label={t('admin.systemPerformance.redis.keyspaceMisses')}
              value={String(snapshot.redis.keyspace_misses)}
            />
            <Metric
              label={t('admin.systemPerformance.redis.hitRate')}
              value={`${snapshot.redis.hit_rate_percent}%`}
            />
            <Metric
              label={t('admin.systemPerformance.redis.expiredKeys')}
              value={String(snapshot.redis.expired_keys)}
            />
            <Metric
              label={t('admin.systemPerformance.redis.evictedKeys')}
              value={String(snapshot.redis.evicted_keys)}
            />
          </Section>

          <Section title={t('admin.systemPerformance.section.schema')}>
            <Metric
              label={t('admin.systemPerformance.schema.current')}
              value={snapshot.schema.current || '—'}
            />
            <Metric
              label={t('admin.systemPerformance.schema.expected')}
              value={snapshot.schema.expected || '—'}
            />
            <Metric
              label={t('admin.systemPerformance.schema.ready')}
              value={snapshot.schema.ready ? t('admin.common.yes') : t('admin.common.no')}
            />
            {/* 后端约定 pending 永远是列表：空列表渲染占位，不臆造「无待应用」。 */}
            <Metric
              label={t('admin.systemPerformance.schema.pending')}
              value={snapshot.schema.pending.length === 0 ? '—' : snapshot.schema.pending.join(', ')}
            />
          </Section>
        </>
      ) : null}
    </div>
  )
}
