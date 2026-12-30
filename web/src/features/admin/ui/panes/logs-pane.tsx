import * as Dialog from '@radix-ui/react-dialog'
import { useCallback, useEffect, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { useDevice } from '@/shared/device/device-context'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Segmented } from '@/shared/ui/segmented'
import { Select } from '@/shared/ui/select'
import { ConfirmDialog } from '@/shared/ui/dialog'
import type { AdminConfigData } from '../../hooks/use-admin-data'
import { useLogMedia } from '../../hooks/use-log-media'
import { CALL_LOG_OPERATIONS, LOG_PAGE_SIZE, emptyLogQuery } from '../../model/log-query'
import type { AdminPorts } from '../../model/ports'
import type {
  AdminConfig,
  AdminRow,
  AnalyticsLogQuery,
  AnalyticsLogStats,
  CallLogRecoveryBatchResult,
  CallLogRecoveryDraft,
  CallLogRecoveryReceipt,
  CallLogUpstreamTaskBatchResult,
  CallLogUpstreamTaskDraft,
  CallLogUpstreamTaskOutcome,
  CallLogUrlRecoveryDraft,
} from '../../model/types'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import { StatCard } from '../controls/stat-card'
import { StatusBadge } from '../controls/status-badge'
import {
  CallLogBatchQueryDialog,
  CallLogBatchRecoveryDialog,
  CallLogQueryTaskDialog,
  CallLogRecoveryDialog,
  CallLogUrlRecoveryDialog,
} from './call-log-recovery-dialog'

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
  { rowKey: 'modelCode', labelKey: 'admin.logs.detail.field.modelCode' },
  { rowKey: 'modelName', labelKey: 'admin.logs.detail.field.modelName' },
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
  { rowKey: 'userDisplayName', labelKey: 'admin.logs.detail.field.userDisplayName' },
  { rowKey: 'channelName', labelKey: 'admin.logs.detail.field.channelName' },
  { rowKey: 'billingOrderId', labelKey: 'admin.logs.detail.field.billingOrderId' },
  { rowKey: 'reservedMicrocredits', labelKey: 'admin.logs.detail.field.reservedMicrocredits' },
  { rowKey: 'actualMicrocredits', labelKey: 'admin.logs.detail.field.actualMicrocredits' },
  { rowKey: 'costMicrocredits', labelKey: 'admin.logs.detail.field.costMicrocredits' },
  { rowKey: 'billingStatus', labelKey: 'admin.logs.detail.field.billingStatus' },
  { rowKey: 'usageAvailable', labelKey: 'admin.logs.detail.field.usageAvailable' },
  { rowKey: 'inputTokens', labelKey: 'admin.logs.detail.field.inputTokens' },
  { rowKey: 'outputTokens', labelKey: 'admin.logs.detail.field.outputTokens' },
  { rowKey: 'cachedTokens', labelKey: 'admin.logs.detail.field.cachedTokens' },
  { rowKey: 'cacheWriteTokens', labelKey: 'admin.logs.detail.field.cacheWriteTokens' },
  { rowKey: 'taskStatus', labelKey: 'admin.logs.detail.field.taskStatus' },
  { rowKey: 'mediaStage', labelKey: 'admin.logs.detail.field.mediaStage' },
  { rowKey: 'providerStatus', labelKey: 'admin.logs.detail.field.providerStatus' },
  { rowKey: 'pollCount', labelKey: 'admin.logs.detail.field.pollCount' },
  { rowKey: 'upstreamBaseUrl', labelKey: 'admin.logs.detail.field.upstreamBaseUrl' },
  { rowKey: 'id', labelKey: 'admin.logs.detail.field.id' },
  { rowKey: 'capability', labelKey: 'admin.logs.detail.field.capability' },
  { rowKey: 'traceId', labelKey: 'admin.logs.detail.field.traceId' },
  { rowKey: 'requestId', labelKey: 'admin.logs.detail.field.requestId' },
  { rowKey: 'mediaResourceId', labelKey: 'admin.logs.detail.field.mediaResourceId' },
  { rowKey: 'mediaKind', labelKey: 'admin.logs.detail.field.mediaKind' },
  { rowKey: 'mediaName', labelKey: 'admin.logs.detail.field.mediaName' },
]

/** 能力筛选项：与后端 capability 词汇对齐；列表项可按需增补。 */
const CAPABILITY_OPTIONS = [
  { value: 'text', labelKey: 'admin.logs.capability.text' },
  { value: 'image', labelKey: 'admin.logs.capability.image' },
  { value: 'video', labelKey: 'admin.logs.capability.video' },
  { value: 'audio', labelKey: 'admin.logs.capability.audio' },
] as const

/** 调用日志操作枚举唯一真源＝生成物 `CALL_LOG_OPERATIONS`；此处只做文案映射，不另立字符串清单。 */
const OPERATION_LABEL_KEYS: Record<(typeof CALL_LOG_OPERATIONS)[number], MessageKey> = {
  create: 'admin.logs.filter.operation.create',
  poll: 'admin.logs.filter.operation.poll',
  agent: 'admin.logs.filter.operation.agent',
  text: 'admin.logs.filter.operation.text',
}
const OPERATION_OPTIONS = CALL_LOG_OPERATIONS.map((operation) => ({
  value: operation,
  labelKey: OPERATION_LABEL_KEYS[operation],
}))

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

/** 模型列展示：优先模型名 → 模型编码 → provider model key；缺失回退短横，不造值。 */
function modelCellText(row: AdminRow): string {
  const name = cellText(row, 'modelName')
  if (name !== '') return name
  const code = cellText(row, 'modelCode')
  if (code !== '') return code
  return cellText(row, 'model')
}

/** 列表列展示：展示名优先，缺失回落裸标识；不造值。 */
function rowCellText(row: AdminRow, rowKey: keyof AdminRow): string {
  if (rowKey === 'user') {
    const name = cellText(row, 'userDisplayName')
    return name !== '' ? name : cellText(row, 'user')
  }
  if (rowKey === 'channel') {
    const name = cellText(row, 'channelName')
    return name !== '' ? name : cellText(row, 'channel')
  }
  return cellText(row, rowKey)
}

/** RFC3339 → `<input type="datetime-local">` 的本地时间值；非法 / 空返回空串。 */
function toLocalInputValue(value: string | null | undefined): string {
  if (value === null || value === undefined || value.trim() === '') return ''
  const parsed = new Date(value)
  if (Number.isNaN(parsed.getTime())) return ''
  const pad = (part: number) => String(part).padStart(2, '0')
  return `${parsed.getFullYear()}-${pad(parsed.getMonth() + 1)}-${pad(parsed.getDate())}T${pad(parsed.getHours())}:${pad(parsed.getMinutes())}`
}

/** 本地 datetime-local 值 → RFC3339（UTC ISO）；空 / 非法返回 null（不下发该筛选）。 */
function toRfc3339(value: string): string | null {
  if (value.trim() === '') return null
  const parsed = new Date(value)
  return Number.isNaN(parsed.getTime()) ? null : parsed.toISOString()
}

/**
 * 请求明细看板：上游调用日志列表、聚合统计与单条详情抽屉。
 * 筛选 / 分页由外壳持有并传入（真实 query 交给 `useAdminConfigData` 与能力包读轴）；
 * 数据经 `AdminPorts` 投影；未接通 / 不可用渲染空态，不造假记录或假导出。
 */
export function LogsPane(props: {
  config: AdminConfig
  data: AdminConfigData
  ports: AdminPorts
  query: AnalyticsLogQuery
  onQueryChange: (next: AnalyticsLogQuery) => void
}) {
  const t = useT()
  const device = useDevice()
  const { data, ports, query, onQueryChange } = props

  const [stats, setStats] = useState<AnalyticsLogStats | null>(null)
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [detail, setDetail] = useState<AdminRow | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [notice, setNotice] = useState<LogsNotice | null>(null)
  const [exporting, setExporting] = useState(false)
  const [recoveryTarget, setRecoveryTarget] = useState<AdminRow | null>(null)
  const [recoveryReceipt, setRecoveryReceipt] = useState<CallLogRecoveryReceipt | null>(null)
  const [recovering, setRecovering] = useState(false)
  const [batchOpen, setBatchOpen] = useState(false)
  const [selectedIds, setSelectedIds] = useState<ReadonlySet<string>>(new Set())
  const [batchResult, setBatchResult] = useState<CallLogRecoveryBatchResult | null>(null)
  const [batchSubmitting, setBatchSubmitting] = useState(false)
  const [urlRecoveryTarget, setUrlRecoveryTarget] = useState<AdminRow | null>(null)
  const [urlRecoveryReceipt, setUrlRecoveryReceipt] = useState<CallLogRecoveryReceipt | null>(null)
  const [urlRecovering, setUrlRecovering] = useState(false)
  const [queryTarget, setQueryTarget] = useState<AdminRow | null>(null)
  const [queryResult, setQueryResult] = useState<CallLogUpstreamTaskOutcome | null>(null)
  const [querySubmitting, setQuerySubmitting] = useState(false)
  const [batchQueryOpen, setBatchQueryOpen] = useState(false)
  const [querySelectedIds, setQuerySelectedIds] = useState<ReadonlySet<string>>(new Set())
  const [queryBatchResult, setQueryBatchResult] = useState<CallLogUpstreamTaskBatchResult | null>(null)
  const [queryBatchSubmitting, setQueryBatchSubmitting] = useState(false)
  const [refreshTick, setRefreshTick] = useState(0)
  const media = useLogMedia(ports)

  // 筛选草稿：输入期间不请求；点“应用筛选”才提交并回到第一页。
  const [statusDraft, setStatusDraft] = useState(query.status ?? '')
  const [modelDraft, setModelDraft] = useState(query.model ?? '')
  const [userDraft, setUserDraft] = useState(query.user ?? '')
  const [channelDraft, setChannelDraft] = useState(query.channel ?? '')
  const [capabilityDraft, setCapabilityDraft] = useState(query.capability ?? '')
  const [keywordDraft, setKeywordDraft] = useState(query.keyword ?? '')
  const [operationDraft, setOperationDraft] = useState(query.operation ?? '')
  const [fromDraft, setFromDraft] = useState(() => toLocalInputValue(query.from))
  const [toDraft, setToDraft] = useState(() => toLocalInputValue(query.to))
  const [channelOptions, setChannelOptions] = useState<{ value: string; label: string }[]>([])

  useEffect(() => {
    setStatusDraft(query.status ?? '')
    setModelDraft(query.model ?? '')
    setUserDraft(query.user ?? '')
    setChannelDraft(query.channel ?? '')
    setCapabilityDraft(query.capability ?? '')
    setKeywordDraft(query.keyword ?? '')
    setOperationDraft(query.operation ?? '')
    setFromDraft(toLocalInputValue(query.from))
    setToDraft(toLocalInputValue(query.to))
  }, [query])

  // 渠道选项来自渠道目录；加载失败 / 空目录仅保留“全部渠道”，不阻断页面。
  useEffect(() => {
    let alive = true
    void ports
      .listChannels()
      .then((page) => {
        if (!alive || page === null) return
        setChannelOptions(
          page.rows.map((row) => ({
            value: String(row.id ?? ''),
            label: String(row.name ?? row.id ?? ''),
          })),
        )
      })
      .catch(() => {
        if (alive) setChannelOptions([])
      })
    return () => {
      alive = false
    }
  }, [ports])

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
  }, [ports, query, refreshTick])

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
  }, [ports, selectedId, refreshTick])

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

  const handlePreview = async () => {
    if (detail === null) return
    const ok = await media.openPreview(detail)
    if (!ok) setNotice({ tone: 'warning', messageKey: 'admin.logs.media.unavailable' })
  }

  const handleDownload = async () => {
    if (detail === null) return
    const ok = await media.download(detail)
    if (!ok) setNotice({ tone: 'warning', messageKey: 'admin.logs.media.unavailable' })
  }

  const openRecovery = () => {
    setRecoveryReceipt(null)
    setRecoveryTarget(detail)
  }

  // 成功 / 有结果后手工刷新：列表经外壳 reload 递增 reloadKey 重取；统计 / 详情经 refreshTick 重取。
  // 不引入定时器或轮询；失败 / 错误不刷新。
  const refreshAfterSuccess = () => {
    data.reload?.()
    setRefreshTick((tick) => tick + 1)
  }

  const submitRecovery = async (draft: CallLogRecoveryDraft) => {
    setRecovering(true)
    setNotice(null)
    const receipt = await ports.recoverCallLogMedia(draft)
    setRecovering(false)
    if (receipt === null) {
      setNotice({ tone: 'warning', messageKey: 'admin.logs.recover.unavailable' })
      return
    }
    setRecoveryReceipt(receipt)
    setNotice({ tone: 'info', messageKey: 'admin.logs.recover.done' })
    refreshAfterSuccess()
  }

  const openUrlRecovery = () => {
    setUrlRecoveryReceipt(null)
    setUrlRecoveryTarget(detail)
  }

  // URL 转存门禁：仅当日志带 task_id，且任务状态为 failed / succeeded 时可用；其余（含空状态）禁用。
  const urlRecoveryEligible =
    detail !== null &&
    cellText(detail, 'taskId') !== '' &&
    (cellText(detail, 'taskStatus') === 'failed' || cellText(detail, 'taskStatus') === 'succeeded')

  // 媒体恢复 / 上游任务查询门禁：仅当日志带 task_id 时可用；URL 转存在此之上再加状态门禁。
  const taskRecoveryEligible = detail !== null && cellText(detail, 'taskId') !== ''

  const submitUrlRecovery = async (draft: CallLogUrlRecoveryDraft) => {
    setUrlRecovering(true)
    setNotice(null)
    const receipt = await ports.recoverCallLogUrl(draft)
    setUrlRecovering(false)
    if (receipt === null) {
      setNotice({ tone: 'warning', messageKey: 'admin.logs.recover.unavailable' })
      return
    }
    setUrlRecoveryReceipt(receipt)
    setNotice({ tone: 'info', messageKey: 'admin.logs.recover.done' })
    refreshAfterSuccess()
  }

  const openQuery = () => {
    setQueryResult(null)
    setQueryTarget(detail)
  }

  const submitQuery = async (draft: CallLogUpstreamTaskDraft) => {
    setQuerySubmitting(true)
    setNotice(null)
    const result = await ports.queryCallLogUpstreamTask(draft)
    setQuerySubmitting(false)
    setQueryResult(result)
    if (result.ok) {
      setNotice({ tone: 'info', messageKey: 'admin.logs.queryTask.done' })
      refreshAfterSuccess()
    } else {
      // 分类原因由弹窗按 reason 显式展示；顶层保留通用不可用提示。
      setNotice({ tone: 'warning', messageKey: 'admin.logs.queryTask.unavailable' })
    }
  }

  const openBatchQuery = () => {
    setQueryBatchResult(null)
    setQuerySelectedIds(new Set())
    setBatchQueryOpen(true)
  }

  const toggleBatchQuery = (id: string, checked: boolean) => {
    setQuerySelectedIds((current) => {
      const next = new Set(current)
      if (checked) next.add(id)
      else next.delete(id)
      return next
    })
  }

  const submitBatchQuery = async (drafts: CallLogUpstreamTaskDraft[]) => {
    setQueryBatchSubmitting(true)
    setNotice(null)
    const result = await ports.queryCallLogUpstreamTaskBatch(drafts)
    setQueryBatchSubmitting(false)
    if (result === null) {
      setNotice({ tone: 'warning', messageKey: 'admin.logs.queryTask.unavailable' })
      return
    }
    setQueryBatchResult(result)
    setNotice({ tone: 'info', messageKey: 'admin.logs.queryTask.done' })
    refreshAfterSuccess()
  }

  const openBatch = () => {
    setBatchResult(null)
    setSelectedIds(new Set())
    setBatchOpen(true)
  }

  const toggleBatch = (id: string, checked: boolean) => {
    setSelectedIds((current) => {
      const next = new Set(current)
      if (checked) next.add(id)
      else next.delete(id)
      return next
    })
  }

  const submitBatch = async (drafts: CallLogRecoveryDraft[]) => {
    setBatchSubmitting(true)
    setNotice(null)
    const result = await ports.recoverCallLogMediaBatch(drafts)
    setBatchSubmitting(false)
    if (result === null) {
      setNotice({ tone: 'warning', messageKey: 'admin.logs.recover.unavailable' })
      return
    }
    setBatchResult(result)
    setNotice({ tone: 'info', messageKey: 'admin.logs.recover.done' })
    refreshAfterSuccess()
  }

  const applyFilters = () => {
    onQueryChange({
      ...query,
      page: 1,
      status: statusDraft || null,
      model: modelDraft.trim() || null,
      user: userDraft.trim() || null,
      channel: channelDraft || null,
      capability: capabilityDraft || null,
      keyword: keywordDraft.trim() || null,
      operation: operationDraft.trim() || null,
      from: toRfc3339(fromDraft),
      to: toRfc3339(toDraft),
    })
  }

  const resetFilters = () => {
    setStatusDraft('')
    setModelDraft('')
    setUserDraft('')
    setChannelDraft('')
    setCapabilityDraft('')
    setKeywordDraft('')
    setOperationDraft('')
    setFromDraft('')
    setToDraft('')
    onQueryChange(emptyLogQuery())
  }

  const page = query.page
  const pageSize = query.pageSize ?? LOG_PAGE_SIZE
  const total = data.total ?? data.rows.length
  const totalPages = Math.max(1, Math.ceil(Math.max(0, total) / Math.max(1, pageSize)))
  const loading = data.status === 'loading'
  const goPage = (next: number) => {
    if (loading || next < 1 || next > totalPages || next === page) return
    onQueryChange({ ...query, page: next })
  }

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
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" disabled={unavailable} onClick={openBatch}>
            {t('admin.logs.batchRecover')}
          </Button>
          <Button variant="outline" size="sm" disabled={unavailable} onClick={openBatchQuery}>
            {t('admin.logs.batchQueryTask')}
          </Button>
          <Button variant="outline" size="sm" disabled={unavailable || exporting} onClick={() => void onExport()}>
            {t('admin.action.exportLogsCsv')}
          </Button>
        </div>
      </div>

      <div className="flex flex-wrap items-end gap-2 rounded-md border border-line bg-surface p-3">
        <label className="flex flex-col gap-1.5">
          <span className="text-caption text-muted">{t('admin.logs.filter.status')}</span>
          <Segmented
            aria-label={t('admin.logs.filter.status')}
            value={statusDraft || 'all'}
            onValueChange={(next) => setStatusDraft(next === 'all' ? '' : next)}
            options={[
              { value: 'all', label: t('admin.filter.all') },
              { value: 'succeeded', label: t('admin.logs.stat.succeeded') },
              { value: 'failed', label: t('admin.logs.stat.failed') },
            ]}
          />
        </label>

        <label className="flex flex-col gap-1.5">
          <span className="text-caption text-muted">{t('admin.logs.filter.model')}</span>
          <Input
            aria-label={t('admin.logs.filter.model')}
            value={modelDraft}
            onChange={(event) => setModelDraft(event.target.value)}
            className="w-36"
          />
        </label>

        <label className="flex flex-col gap-1.5">
          <span className="text-caption text-muted">{t('admin.logs.filter.user')}</span>
          <Input
            aria-label={t('admin.logs.filter.user')}
            value={userDraft}
            onChange={(event) => setUserDraft(event.target.value)}
            className="w-36"
          />
        </label>

        <label className="flex flex-col gap-1.5">
          <span className="text-caption text-muted">{t('admin.logs.filter.channel')}</span>
          <Select
            aria-label={t('admin.logs.filter.channel')}
            value={channelDraft || ''}
            onValueChange={(next) => setChannelDraft(next)}
            options={[
              { value: '', label: t('admin.filter.all') },
              ...channelOptions,
            ]}
            className="w-36"
          />
        </label>

        <label className="flex flex-col gap-1.5">
          <span className="text-caption text-muted">{t('admin.logs.filter.capability')}</span>
          <Select
            aria-label={t('admin.logs.filter.capability')}
            value={capabilityDraft || ''}
            onValueChange={(next) => setCapabilityDraft(next)}
            options={[
              { value: '', label: t('admin.filter.all') },
              ...CAPABILITY_OPTIONS.map((option) => ({
                value: option.value,
                label: t(option.labelKey),
              })),
            ]}
            className="w-36"
          />
        </label>

        <label className="flex flex-col gap-1.5">
          <span className="text-caption text-muted">{t('admin.logs.filter.keyword')}</span>
          <Input
            aria-label={t('admin.logs.filter.keyword')}
            value={keywordDraft}
            onChange={(event) => setKeywordDraft(event.target.value)}
            placeholder={t('admin.logs.filter.keywordPlaceholder')}
            className="w-56"
          />
        </label>

        <label className="flex flex-col gap-1.5">
          <span className="text-caption text-muted">{t('admin.logs.filter.operation')}</span>
          <Select
            aria-label={t('admin.logs.filter.operation')}
            value={operationDraft}
            onValueChange={(next) => setOperationDraft(next)}
            options={[
              { value: '', label: t('admin.filter.all') },
              ...OPERATION_OPTIONS.map((option) => ({
                value: option.value,
                label: t(option.labelKey),
              })),
            ]}
            className="w-36"
          />
        </label>

        <label className="flex flex-col gap-1.5">
          <span className="text-caption text-muted">{t('admin.logs.filter.from')}</span>
          <Input
            type="datetime-local"
            aria-label={t('admin.logs.filter.from')}
            value={fromDraft}
            onChange={(event) => setFromDraft(event.target.value)}
            className="w-48"
          />
        </label>

        <label className="flex flex-col gap-1.5">
          <span className="text-caption text-muted">{t('admin.logs.filter.to')}</span>
          <Input
            type="datetime-local"
            aria-label={t('admin.logs.filter.to')}
            value={toDraft}
            onChange={(event) => setToDraft(event.target.value)}
            className="w-48"
          />
        </label>

        <div className="flex items-center gap-2">
          <Button variant="default" size="sm" disabled={unavailable} onClick={applyFilters}>
            {t('admin.logs.filter.apply')}
          </Button>
          <Button variant="ghost" size="sm" onClick={resetFilters}>
            {t('admin.common.reset')}
          </Button>
        </div>
      </div>

      {notice ? <Notice tone={notice.tone}>{t(notice.messageKey)}</Notice> : null}

      {loading ? (
        <p className="text-caption text-muted">{t('admin.common.loading')}</p>
      ) : data.rows.length === 0 ? (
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
                      const text =
                        column.rowKey === 'model' ? modelCellText(row) : rowCellText(row, column.rowKey)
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

      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-caption text-muted">
          {t('admin.pagination.summary', {
            page: String(page),
            pages: String(totalPages),
            total: String(total),
          })}
        </p>
        <div className="flex items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            disabled={loading || page <= 1}
            onClick={() => goPage(page - 1)}
          >
            {t('admin.pagination.prev')}
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={loading || page >= totalPages}
            onClick={() => goPage(page + 1)}
          >
            {t('admin.pagination.next')}
          </Button>
        </div>
      </div>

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
              <div className="flex min-h-0 flex-col gap-3 overflow-y-auto px-4 pb-3">
                {cellText(detail, 'mediaKind') !== '' ? (
                  <div className="flex items-center gap-2">
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={media.loading}
                      onClick={() => void handlePreview()}
                    >
                      {t('admin.logs.media.preview')}
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      disabled={media.loading}
                      onClick={() => void handleDownload()}
                    >
                      {t('admin.logs.media.download')}
                    </Button>
                  </div>
                ) : null}
                <div className="flex flex-wrap items-center gap-2">
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={!taskRecoveryEligible}
                    onClick={openRecovery}
                  >
                    {t('admin.logs.recover.title')}
                  </Button>
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={!urlRecoveryEligible}
                    onClick={openUrlRecovery}
                  >
                    {t('admin.logs.recoverUrl.title')}
                  </Button>
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={!taskRecoveryEligible}
                    onClick={openQuery}
                  >
                    {t('admin.logs.queryTask')}
                  </Button>
                </div>
                {!taskRecoveryEligible ? (
                  <p className="text-caption text-muted">{t('admin.logs.recover.gateHint')}</p>
                ) : !urlRecoveryEligible ? (
                  <p className="text-caption text-muted">{t('admin.logs.recoverUrl.gateHint')}</p>
                ) : null}
                <dl className="grid gap-2 sm:grid-cols-2">
                  {DETAIL_FIELDS.map((field) => (
                    <div key={field.rowKey} className="flex items-start justify-between gap-2 text-caption">
                      <dt className="shrink-0 text-muted">{t(field.labelKey)}</dt>
                      <dd className="min-w-0 flex-1 break-words text-right font-mono text-fg">
                        {cellText(detail, field.rowKey) || '—'}
                      </dd>
                    </div>
                  ))}
                </dl>
              </div>
            )}
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>

      <ConfirmDialog
        open={media.preview !== null}
        title={media.preview?.filename ?? ''}
        confirmLabel={t('admin.logs.media.download')}
        cancelLabel={t('admin.logs.media.close')}
        onConfirm={() => {
          if (media.preview) {
            void media.download({ id: media.preview.id, mediaName: media.preview.filename })
          }
        }}
        onCancel={media.close}
      >
        {media.preview ? <LogMediaContent media={media.preview} /> : null}
      </ConfirmDialog>

      <CallLogRecoveryDialog
        open={recoveryTarget !== null}
        target={recoveryTarget}
        submitting={recovering}
        receipt={recoveryReceipt}
        onClose={() => setRecoveryTarget(null)}
        onSubmit={(draft) => void submitRecovery(draft)}
      />

      <CallLogUrlRecoveryDialog
        open={urlRecoveryTarget !== null}
        target={urlRecoveryTarget}
        submitting={urlRecovering}
        receipt={urlRecoveryReceipt}
        onClose={() => setUrlRecoveryTarget(null)}
        onSubmit={(draft) => void submitUrlRecovery(draft)}
      />

      <CallLogBatchRecoveryDialog
        open={batchOpen}
        rows={data.rows}
        selectedIds={selectedIds}
        submitting={batchSubmitting}
        result={batchResult}
        onToggle={toggleBatch}
        onClose={() => setBatchOpen(false)}
        onSubmit={(drafts) => void submitBatch(drafts)}
      />

      <CallLogQueryTaskDialog
        open={queryTarget !== null}
        target={queryTarget}
        submitting={querySubmitting}
        outcome={queryResult}
        onClose={() => setQueryTarget(null)}
        onSubmit={(draft) => void submitQuery(draft)}
      />

      <CallLogBatchQueryDialog
        open={batchQueryOpen}
        rows={data.rows}
        selectedIds={querySelectedIds}
        submitting={queryBatchSubmitting}
        result={queryBatchResult}
        onToggle={toggleBatchQuery}
        onClose={() => setBatchQueryOpen(false)}
        onSubmit={(drafts) => void submitBatchQuery(drafts)}
      />
    </div>
  )
}

/** 预览媒体元素：按媒体类型分派；不夹带下载 / 关闭逻辑。 */
function LogMediaContent({ media }: { media: { kind: string; url: string; filename: string } }) {
  if (media.kind === 'image') {
    return <img src={media.url} alt={media.filename} className="max-h-[60vh] max-w-full rounded-md" />
  }
  if (media.kind === 'video') {
    return <video src={media.url} controls className="max-h-[60vh] max-w-full" />
  }
  return <audio src={media.url} controls className="w-full" />
}
