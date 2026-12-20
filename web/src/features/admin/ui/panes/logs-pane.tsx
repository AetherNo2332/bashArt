import * as Dialog from '@radix-ui/react-dialog'
import { useCallback, useEffect, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { useDevice } from '@/shared/device/device-context'
import { Button } from '@/shared/ui/button'
import type { AdminConfigData } from '../../hooks/use-admin-data'
import type { AdminPorts } from '../../model/ports'
import type {
  AdminConfig,
  AdminRow,
  AnalyticsLogQuery,
  AnalyticsLogStats,
} from '../../model/types'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import { StatCard } from '../controls/stat-card'
import { StatusBadge } from '../controls/status-badge'

/** 列表列：列键与端口投影出的 AdminRow 键一一对应。 */
const COLUMNS: readonly { rowKey: keyof AdminRow; labelKey: MessageKey }[] = [
  { rowKey: 'time', labelKey: 'admin.column.time' },
  { rowKey: 'model', labelKey: 'admin.column.model' },
  { rowKey: 'user', labelKey: 'admin.column.user' },
  { rowKey: 'channel', labelKey: 'admin.column.channel' },
  { rowKey: 'kind', labelKey: 'admin.column.kind' },
  { rowKey: 'status', labelKey: 'admin.column.status' },
]

/** 详情抽屉字段：rowKey 对齐投影；空值渲染占位短横。 */
const DETAIL_FIELDS: readonly { rowKey: keyof AdminRow; labelKey: MessageKey }[] = [
  { rowKey: 'time', labelKey: 'admin.logs.detail.field.time' },
  { rowKey: 'user', labelKey: 'admin.logs.detail.field.user' },
  { rowKey: 'channel', labelKey: 'admin.logs.detail.field.channel' },
  { rowKey: 'model', labelKey: 'admin.logs.detail.field.model' },
  { rowKey: 'protocol', labelKey: 'admin.logs.detail.field.protocol' },
  { rowKey: 'kind', labelKey: 'admin.logs.detail.field.operation' },
  { rowKey: 'method', labelKey: 'admin.logs.detail.field.method' },
  { rowKey: 'endpointPath', labelKey: 'admin.logs.detail.field.path' },
  { rowKey: 'status', labelKey: 'admin.logs.detail.field.status' },
  { rowKey: 'httpStatus', labelKey: 'admin.logs.detail.field.httpStatus' },
  { rowKey: 'latencyMs', labelKey: 'admin.logs.detail.field.latency' },
  { rowKey: 'taskId', labelKey: 'admin.logs.detail.field.taskId' },
  { rowKey: 'providerRequestId', labelKey: 'admin.logs.detail.field.providerRequestId' },
  { rowKey: 'errorSummary', labelKey: 'admin.logs.detail.field.errorSummary' },
]

interface LogsNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
}

function cellText(row: AdminRow, rowKey: keyof AdminRow): string {
  const value = row[rowKey]
  return value === null || value === undefined ? '' : String(value)
}

function rowFallbackKey(row: AdminRow): string {
  return String(row.id ?? row.time ?? '')
}

/**
 * 请求明细看板：上游调用日志列表、聚合统计与单条详情抽屉。
 * 数据经 `AdminPorts` 投影；未接通 / 不可用渲染空态，不造假记录或假导出。
 */
export function LogsPane(props: { config: AdminConfig; data: AdminConfigData; ports: AdminPorts }) {
  const t = useT()
  const device = useDevice()
  const { data, ports } = props

  const [stats, setStats] = useState<AnalyticsLogStats | null>(null)
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [detail, setDetail] = useState<AdminRow | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [notice, setNotice] = useState<LogsNotice | null>(null)
  const [exporting, setExporting] = useState(false)

  const query: AnalyticsLogQuery = { page: data.page ?? 1, status: null, model: null, user: null }

  useEffect(() => {
    let alive = true
    void ports
      .getCallLogStats(query)
      .then((result) => {
        if (alive) setStats(result)
      })
      .catch(() => {
        if (alive) setStats(null)
      })
    return () => {
      alive = false
    }
    // query 由当前列表页派生；ports 引用稳定，空依赖避免重复拉取。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ports, data.page])

  useEffect(() => {
    if (selectedId === null) {
      setDetail(null)
      return
    }
    let alive = true
    setDetailLoading(true)
    void ports
      .getCallLogDetail(selectedId)
      .then((record) => {
        if (alive) {
          setDetail(record)
          setDetailLoading(false)
        }
      })
      .catch(() => {
        if (alive) {
          setDetail(null)
          setDetailLoading(false)
        }
      })
    return () => {
      alive = false
    }
  }, [ports, selectedId])

  const onExport = useCallback(async () => {
    setExporting(true)
    setNotice(null)
    const blob = await ports.exportCallLogsCsv(query)
    setExporting(false)
    if (blob === null) {
      setNotice({ tone: 'warning', messageKey: 'admin.logs.notice.unavailable' })
      return
    }
    const url = device.download.createObjectUrl(blob)
    try {
      device.download.triggerDownload(url, 'api-call-logs.csv')
    } finally {
      device.download.revokeObjectUrl(url)
    }
    setNotice({ tone: 'info', messageKey: 'admin.logs.notice.done' })
  }, [device, ports, query])

  const unavailable = data.status === 'unavailable'

  return (
    <div className="flex flex-col gap-4">
      {stats !== null ? (
        <div className="grid gap-4 sm:grid-cols-4">
          <StatCard label={t('admin.logs.stat.total')} value={stats.total} />
          <StatCard label={t('admin.logs.stat.succeeded')} value={stats.succeeded} />
          <StatCard label={t('admin.logs.stat.failed')} value={stats.failed} />
          <StatCard label={t('admin.logs.stat.avgLatency')} value={stats.avgLatencyMs} />
        </div>
      ) : null}

      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-caption text-muted">{t('admin.config.logs.description')}</p>
        <Button variant="outline" size="sm" disabled={unavailable || exporting} onClick={() => void onExport()}>
          {t('admin.action.exportLogsCsv')}
        </Button>
      </div>

      {notice ? <Notice tone={notice.tone}>{t(notice.messageKey)}</Notice> : null}

      {data.rows.length === 0 ? (
        <EmptyState variant="prominent"
          title={t('admin.common.emptyTitle')}
          description={t('admin.common.emptyHint')}
        />
      ) : (
        <div className="overflow-x-auto rounded-md border border-line bg-surface">
          <table className="w-full border-collapse text-ui">
            <thead>
              <tr className="border-b border-line bg-raised">
                {COLUMNS.map((column) => (
                  <th
                    key={column.rowKey}
                    className="px-3 py-2 text-left text-caption font-semibold text-muted"
                  >
                    {t(column.labelKey)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {data.rows.map((row) => {
                const rowId = cellText(row, 'id')
                return (
                  <tr
                    key={rowFallbackKey(row)}
                    className="h-11 cursor-pointer border-b border-line last:border-b-0 hover:bg-raised"
                    onClick={() => setSelectedId(rowId)}
                  >
                    {COLUMNS.map((column) => {
                      const text = cellText(row, column.rowKey)
                      return (
                        <td key={column.rowKey} className="max-w-64 truncate px-3 py-2 text-fg">
                          {column.rowKey === 'status' ? <StatusBadge status={text} /> : text}
                        </td>
                      )
                    })}
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}

      <Dialog.Root
        open={selectedId !== null}
        onOpenChange={(next) => {
          if (!next) setSelectedId(null)
        }}
      >
        <Dialog.Portal>
          <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
          <Dialog.Content className="fixed left-1/2 top-1/2 z-modal flex w-[min(var(--modal-width-wide),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 flex-col gap-3 rounded-2xl border border-line bg-elevated shadow-xl">
            <header className="flex items-start justify-between gap-3 px-4 pt-3">
              <Dialog.Title className="text-heading font-semibold text-fg">
                {t('admin.logs.detail.title')}
              </Dialog.Title>
              <Button variant="ghost" size="sm" onClick={() => setSelectedId(null)}>
                {t('admin.common.close')}
              </Button>
            </header>
            {detailLoading ? (
              <p className="px-4 py-6 text-caption text-muted">{t('admin.common.loading')}</p>
            ) : detail === null ? (
              <p className="px-4 py-6 text-caption text-muted">{t('admin.logs.detail.unavailable')}</p>
            ) : (
              <dl className="grid min-h-0 gap-2 overflow-y-auto px-4 pb-3 sm:grid-cols-2">
                {DETAIL_FIELDS.map((field) => (
                  <div key={field.rowKey} className="flex items-start justify-between gap-2 text-caption">
                    <dt className="shrink-0 text-muted">{t(field.labelKey)}</dt>
                    <dd className="min-w-0 flex-1 break-words text-right font-mono text-fg">
                      {cellText(detail, field.rowKey) || '—'}
                    </dd>
                  </div>
                ))}
              </dl>
            )}
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>
    </div>
  )
}
