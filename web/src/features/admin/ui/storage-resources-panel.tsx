import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useT } from '@/i18n/react'
import { X } from 'lucide-react'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { MediaImage } from '@/shared/ui/media-image'
import { MediaVideo } from '@/shared/ui/media-video'
import { Select } from '@/shared/ui/select'
import { useDevice } from '@/shared/device/device-context'
import { useResourcePreview } from '../hooks/use-resource-preview'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import { StatCard } from './controls/stat-card'
import { StatusBadge } from './controls/status-badge'
import { StorageJobsSection } from './storage-jobs-section'
import { formatBytes, formatDurationMillis } from '../model/format'
import { buildStorageResourceQuery, scopeFilterIncomplete } from '../model/resource-query'
import { clampBatchSelection, isResourceReady } from '../model/storage-validation'
import { useAdminAction } from '../hooks/use-admin-action'
import type { AdminDeleteSummary, AdminPorts } from '../model/ports'
import type {
  AdminOutboxSummary,
  AdminReference,
  AdminResourceStat,
  AdminRow,
  AdminStorageResourceStats,
} from '../model/types'

/**
 * 后台存储资源面板：统计卡、关键词 / 类型 / 位置筛选、分页、勾选批量删除与文件预览。
 *
 * 数据经 `AdminPorts` 注入；未接通 / 分类化失败时面板保持空态外壳，不造假回执。
 * 批量删除经 `use-admin-action` 调真实端口，如实展示 deleted / failed / referenced 仲裁摘要；
 * 预览字节由 `readStorageResourceFile` 端口取回，对象 URL 生命周期收敛在预览 hook（设备下载轴）。
 */

const PAGE_SIZES = [20, 50, 100] as const
const DEFAULT_PAGE_SIZE = 20
/** 引用方明细截断：每组最多展示前 N 条，超出部分折叠为「等 N 处」。 */
const REFERENCE_PREVIEW_LIMIT = 4

interface PanelNotice {
  tone: 'info' | 'warning' | 'danger'
  text: string
}

interface FilterChip {
  id: string
  label: string
  onRemove: () => void
}

function kindOptions(t: ReturnType<typeof useT>) {
  return [
    { value: '', label: t('admin.resources.kind.all') },
    { value: 'image', label: t('admin.resources.kind.image') },
    { value: 'video', label: t('admin.resources.kind.video') },
    { value: 'audio', label: t('admin.resources.kind.audio') },
    { value: 'file', label: t('admin.resources.kind.file') },
  ]
}

function locationOptions(t: ReturnType<typeof useT>) {
  return [
    { value: '', label: t('admin.resources.location.all') },
    { value: 'local', label: t('admin.resources.location.local') },
    { value: 'object_storage', label: t('admin.resources.location.objectStorage') },
  ]
}

/** 资源状态选项：缺省（空）由后端管理面默认列出全部状态；active / trashed 为显式收窄。 */
function stateOptions(t: ReturnType<typeof useT>) {
  return [
    { value: '', label: t('admin.resources.state.all') },
    { value: 'active', label: t('admin.resources.state.active') },
    { value: 'trashed', label: t('admin.resources.state.trashed') },
  ]
}

/** 就绪状态选项：值逐字取自后端 `ResourceStatus*` 常量；空串由后端管理面默认列出全部。 */
function readinessOptions(t: ReturnType<typeof useT>) {
  return [
    { value: '', label: t('admin.resources.status.all') },
    { value: 'ready', label: t('admin.resources.status.ready') },
    { value: 'uploading', label: t('admin.resources.status.uploading') },
    { value: 'blocked', label: t('admin.resources.status.blocked') },
  ]
}

/** 排序选项：值逐字取自后端资源排序白名单（assets ASSETS_RESOURCE_SORTS）。 */
function sortOptions(t: ReturnType<typeof useT>) {
  return [
    { value: '', label: t('admin.resources.sort.default') },
    { value: 'created_at_desc', label: t('admin.resources.sort.createdAtDesc') },
    { value: 'created_at_asc', label: t('admin.resources.sort.createdAtAsc') },
    { value: 'stored_bytes_desc', label: t('admin.resources.sort.sizeDesc') },
    { value: 'stored_bytes_asc', label: t('admin.resources.sort.sizeAsc') },
  ]
}

function optionLabel(options: readonly { value: string; label: string }[], value: string): string {
  return options.find((option) => option.value === value)?.label ?? value
}

/** 规格：图片 width × height；音视频时长；其余占位为 `—`。 */
function resourceSpec(row: AdminRow): string {
  const width = typeof row.width === 'number' && row.width > 0 ? row.width : 0
  const height = typeof row.height === 'number' && row.height > 0 ? row.height : 0
  if (width > 0 && height > 0) return `${width} × ${height}`
  return formatDurationMillis(typeof row.durationMillis === 'number' ? row.durationMillis : 0)
}

function objectFileName(objectKey: string): string {
  return objectKey.split('/').filter(Boolean).at(-1) ?? ''
}

function StatGroup(props: { label: string; entries: AdminResourceStat[] }) {
  if (props.entries.length === 0) return null
  return (
    <div className="rounded-md border border-line bg-surface px-3 py-2">
      <p className="text-caption font-semibold text-muted">{props.label}</p>
      <div className="mt-1 flex flex-wrap gap-x-4 gap-y-1">
        {props.entries.map((entry) => (
          <span key={entry.key} className="text-caption text-fg">
            {entry.key}：{entry.resources} · {formatBytes(entry.storedBytes)}
          </span>
        ))}
      </div>
    </div>
  )
}

/** 告警明细：基础条数 + 待处理字节 / 最早待处理 / 最近错误码；缺失段不补造。 */
function outboxAlertText(
  t: ReturnType<typeof useT>,
  kind: 'offload' | 'deletion',
  summary: AdminOutboxSummary,
): string {
  const alertKey = kind === 'offload' ? 'admin.resources.alert.offload' : 'admin.resources.alert.deletion'
  const parts: string[] = []
  parts.push(t(alertKey, { pending: summary.pending, failed: summary.failed }))
  if (summary.pendingBytes > 0) {
    parts.push(t('admin.resources.alert.pendingBytes', { bytes: formatBytes(summary.pendingBytes) }))
  }
  if (summary.oldestPending) {
    parts.push(t('admin.resources.alert.oldestPending', { time: summary.oldestPending }))
  }
  if (summary.lastErrorCode) {
    parts.push(t('admin.resources.alert.lastError', { code: summary.lastErrorCode }))
  }
  return parts.join('；')
}

export function StorageResourcesPanel(props: { ports: AdminPorts }) {
  const t = useT()
  const ports = props.ports
  const actionApi = useAdminAction(ports)

  const [keyword, setKeyword] = useState('')
  const [kind, setKind] = useState('')
  const [location, setLocation] = useState('')
  const [stateFilter, setStateFilter] = useState('')
  const [sort, setSort] = useState('')
  const [userId, setUserId] = useState('')
  const [projectId, setProjectId] = useState('')
  const [canvasId, setCanvasId] = useState('')
  const [scopeType, setScopeType] = useState('')
  const [scopeId, setScopeId] = useState('')
  const [provider, setProvider] = useState('')
  const [bucket, setBucket] = useState('')
  const [readiness, setReadiness] = useState('')
  const [userQuery, setUserQuery] = useState('')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState<number>(DEFAULT_PAGE_SIZE)
  const [rows, setRows] = useState<AdminRow[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(false)
  const [loadFailed, setLoadFailed] = useState(false)
  const [stats, setStats] = useState<AdminStorageResourceStats | null>(null)
  const [selected, setSelected] = useState<Record<string, true>>({})
  // 待确认删除的资源 ID：批量选择或单行删除共用同一二次确认弹窗。
  const [pendingDeleteIds, setPendingDeleteIds] = useState<string[] | null>(null)
  const [deleting, setDeleting] = useState(false)
  // 仲裁摘要 + 引用方明细：删除完成后弹窗逐条展开被拦资源与引用方。
  const [referenceSummary, setReferenceSummary] = useState<AdminDeleteSummary | null>(null)
  const [downloadingId, setDownloadingId] = useState('')
  const [notice, setNotice] = useState<PanelNotice | null>(null)
  const [refreshTick, setRefreshTick] = useState(0)
  const device = useDevice()
  const { preview, open: openPreview, close: closePreview } = useResourcePreview(ports)
  const pageCheckboxRef = useRef<HTMLInputElement | null>(null)

  // 后端要求 scope_type 与 scope_id 成对出现；只填一半时不发请求，明确提示补齐。
  const scopeIncomplete = scopeFilterIncomplete(scopeType, scopeId)

  const loadList = useCallback(async () => {
    if (scopeIncomplete) {
      setRows([])
      setTotal(0)
      setLoading(false)
      setLoadFailed(false)
      return
    }
    setLoading(true)
    setLoadFailed(false)
    try {
      const pageResult = await ports.listStorageResources(
        buildStorageResourceQuery({
          keyword,
          userQuery,
          kind,
          location,
          state: stateFilter,
          sort,
          userId,
          projectId,
          canvasId,
          scopeType,
          scopeId,
          provider,
          bucket,
          status: readiness,
          page,
          pageSize,
        }),
      )
      // 列表读轴恒返回分页（真实实现失败即抛错，未接通回退给空页），不返回 null；
      // 读取失败统一由下方 catch 落失败态，不显示假空列表。
      setRows(pageResult.rows)
      setTotal(pageResult.total)
    } catch {
      // 后端拒绝非法筛选组合（400）或网络失败：保留失败提示与空表，不伪造数据。
      setRows([])
      setTotal(0)
      setLoadFailed(true)
    } finally {
      setLoading(false)
    }
  }, [
    ports,
    keyword,
    kind,
    location,
    stateFilter,
    sort,
    userId,
    userQuery,
    projectId,
    canvasId,
    scopeType,
    scopeId,
    provider,
    bucket,
    readiness,
    page,
    pageSize,
    scopeIncomplete,
  ])

  useEffect(() => {
    void loadList()
  }, [loadList, refreshTick])

  // 删除成功 / 部分失败后重读统计；失败抛错路径不刷新，保留选择供重试。
  useEffect(() => {
    let alive = true
    void ports
      .storageStats()
      .then((result) => {
        if (alive) setStats(result)
      })
      .catch(() => {
        if (alive) setStats(null)
      })
    return () => {
      alive = false
    }
  }, [ports, refreshTick])

  const selectedIds = useMemo(() => Object.keys(selected), [selected])
  const selectedCount = selectedIds.length

  // 引用方按被拦资源分组；`referenceTotal` 为全量，`references` 为截断明细。
  const referenceGroups = useMemo(() => {
    const summary = referenceSummary
    if (!summary) return []
    const byResource = new Map<string, AdminReference[]>()
    for (const ref of summary.references) {
      const list = byResource.get(ref.resourceId) ?? []
      list.push(ref)
      byResource.set(ref.resourceId, list)
    }
    return Array.from(byResource, ([resourceId, refs]) => ({ resourceId, refs }))
  }, [referenceSummary])

  const pageSelected = rows.length > 0 && rows.every((row) => selected[String(row.id)] === true)
  const pageIndeterminate = !pageSelected && rows.some((row) => selected[String(row.id)] === true)

  useEffect(() => {
    if (pageCheckboxRef.current) {
      pageCheckboxRef.current.indeterminate = pageIndeterminate
    }
  }, [pageIndeterminate])

  const applyKeyword = (value: string) => {
    setKeyword(value)
    setPage(1)
  }
  const applyUserQuery = (value: string) => {
    setUserQuery(value)
    setPage(1)
  }
  const applyKind = (value: string) => {
    setKind(value)
    setPage(1)
  }
  const applyLocation = (value: string) => {
    setLocation(value)
    setPage(1)
  }
  const applyFilter = (setter: (value: string) => void, value: string) => {
    setter(value)
    setPage(1)
  }
  const applyState = (value: string) => applyFilter(setStateFilter, value)
  const applySort = (value: string) => applyFilter(setSort, value)
  const applyProvider = (value: string) => applyFilter(setProvider, value)
  const applyBucket = (value: string) => applyFilter(setBucket, value)
  const applyReadiness = (value: string) => applyFilter(setReadiness, value)

  const applyPageSize = (value: string) => {
    setPageSize(Number(value))
    setPage(1)
  }

  const toggleSelect = (id: string) => {
    setSelected((current) => {
      const next = { ...current }
      if (next[id]) {
        delete next[id]
      } else {
        next[id] = true
      }
      return next
    })
  }

  const toggleSelectPage = () => {
    setSelected((current) => {
      const next = { ...current }
      for (const row of rows) {
        const id = String(row.id)
        if (pageSelected) {
          delete next[id]
        } else {
          next[id] = true
        }
      }
      return next
    })
  }

  const openPreviewRow = async (row: AdminRow) => {
    if (!isResourceReady(row)) {
      setNotice({ tone: 'warning', text: t('admin.resources.action.notReady') })
      return
    }
    const ok = await openPreview(row)
    if (!ok) setNotice({ tone: 'danger', text: t('admin.resources.preview.unavailable') })
  }

  const downloadRow = async (row: AdminRow) => {
    const id = String(row.id)
    if (!isResourceReady(row)) {
      setNotice({ tone: 'warning', text: t('admin.resources.action.notReady') })
      return
    }
    setDownloadingId(id)
    try {
      const blob = await ports.readStorageResourceFile(id)
      if (blob === null) {
        setNotice({ tone: 'danger', text: t('admin.resources.preview.unavailable') })
        return
      }
      const url = device.download.createObjectUrl(blob)
      try {
        device.download.triggerDownload(url, objectFileName(String(row.objectKey ?? '')) || id)
      } finally {
        device.download.revokeObjectUrl(url)
      }
    } catch {
      setNotice({ tone: 'danger', text: t('admin.resources.preview.unavailable') })
    } finally {
      setDownloadingId('')
    }
  }

  const openDelete = (ids: string[]) => {
    if (ids.length === 0 || deleting) return
    setPendingDeleteIds(ids)
  }

  const confirmDeleteResources = async () => {
    const { ids: rawIds, truncated } = clampBatchSelection(pendingDeleteIds ?? [])
    if (rawIds.length === 0 || deleting) return
    setPendingDeleteIds(null)
    setDeleting(true)
    setNotice(null)
    if (truncated) {
      // 批量上限 100（N7）：超出部分未纳入本次删除，先按上限提交，避免后端 fail-closed 拒绝。
      setNotice({ tone: 'warning', text: t('admin.resources.delete.batchLimit') })
    }
    let summary: AdminDeleteSummary
    try {
      summary = await actionApi.deleteResources(rawIds)
    } catch {
      setDeleting(false)
      // 端口调用失败：所选资源未被移除，保留选择以便重试，不伪造成功。
      setNotice({ tone: 'danger', text: t('admin.resources.delete.requestFailed') })
      return
    }
    setDeleting(false)
    setSelected({})
    const failedCount = summary.failed.length
    const referencedCount = summary.referenced.length
    setNotice({
      tone: failedCount === 0 && referencedCount === 0 ? 'info' : 'warning',
      text: t('admin.resources.delete.done', {
        deleted: summary.deleted.length,
        failed: failedCount,
        referenced: referencedCount,
      }),
    })
    // 引用方明细随摘要带出；逐条展开在弹窗内，标题缺失留空不编造。
    setReferenceSummary(summary)
    setRefreshTick((tick) => tick + 1)
  }

  // 当前生效的筛选条件以显式条目构成芯片；移除某一条即复位对应字段并回到第 1 页。
  const chips: FilterChip[] = useMemo(() => {
    const entries: FilterChip[] = []
    if (keyword.trim()) {
      entries.push({ id: 'keyword', label: keyword.trim(), onRemove: () => applyKeyword('') })
    }
    if (userQuery.trim()) {
      entries.push({ id: 'userQuery', label: userQuery.trim(), onRemove: () => applyUserQuery('') })
    }
    if (kind) {
      entries.push({ id: 'kind', label: optionLabel(kindOptions(t), kind), onRemove: () => applyKind('') })
    }
    if (location) {
      entries.push({
        id: 'location',
        label: optionLabel(locationOptions(t), location),
        onRemove: () => applyLocation(''),
      })
    }
    if (stateFilter) {
      entries.push({
        id: 'state',
        label: optionLabel(stateOptions(t), stateFilter),
        onRemove: () => applyState(''),
      })
    }
    if (readiness) {
      entries.push({
        id: 'readiness',
        label: optionLabel(readinessOptions(t), readiness),
        onRemove: () => applyReadiness(''),
      })
    }
    if (provider.trim()) {
      entries.push({ id: 'provider', label: provider.trim(), onRemove: () => applyProvider('') })
    }
    if (bucket.trim()) {
      entries.push({ id: 'bucket', label: bucket.trim(), onRemove: () => applyBucket('') })
    }
    if (userId.trim()) {
      entries.push({ id: 'userId', label: userId.trim(), onRemove: () => applyFilter(setUserId, '') })
    }
    if (projectId.trim()) {
      entries.push({ id: 'projectId', label: projectId.trim(), onRemove: () => applyFilter(setProjectId, '') })
    }
    if (canvasId.trim()) {
      entries.push({ id: 'canvasId', label: canvasId.trim(), onRemove: () => applyFilter(setCanvasId, '') })
    }
    if (scopeType.trim() && scopeId.trim()) {
      entries.push({
        id: 'scope',
        label: `${scopeType.trim()}:${scopeId.trim()}`,
        onRemove: () => {
          applyFilter(setScopeType, '')
          applyFilter(setScopeId, '')
        },
      })
    }
    return entries
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [t, keyword, userQuery, kind, location, stateFilter, readiness, provider, bucket, userId, projectId, canvasId, scopeType, scopeId])

  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const offloadAlert = stats !== null && (stats.offload.pending > 0 || stats.offload.failed > 0)
  const deletionAlert = stats !== null && (stats.deletion.pending > 0 || stats.deletion.failed > 0)

  return (
    <div className="flex flex-col gap-4">
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <StatCard
          label={t('admin.resources.stats.total')}
          value={stats ? stats.totalResources : null}
          hint={formatBytes(stats?.totalStoredBytes)}
        />
        <StatCard label={t('admin.resources.stats.readyCount')} value={stats ? stats.readyCount : null} />
        <StatCard label={t('admin.resources.stats.logicalBytes')} value={stats ? formatBytes(stats.logicalBytes) : null} />
        <StatCard label={t('admin.resources.stats.physicalBytes')} value={stats ? formatBytes(stats.physicalBytes) : null} />
        <StatCard label={t('admin.resources.stats.localBytes')} value={stats ? formatBytes(stats.localBytes) : null} />
        <StatCard label={t('admin.resources.stats.remoteBytes')} value={stats ? formatBytes(stats.remoteBytes) : null} />
        <StatCard label={t('admin.resources.stats.pendingOffload')} value={stats ? stats.pendingOffload : null} />
        <StatCard label={t('admin.resources.stats.failedDeletion')} value={stats ? stats.failedDeletion : null} />
      </div>

      {stats ? (
        <div className="grid gap-3 lg:grid-cols-3">
          <StatGroup label={t('admin.resources.stats.byKind')} entries={stats.byKind} />
          <StatGroup label={t('admin.resources.stats.byLocation')} entries={stats.byLocation} />
          <StatGroup label={t('admin.resources.stats.byProvider')} entries={stats.byProvider} />
        </div>
      ) : null}

      {offloadAlert ? <Notice tone="warning">{outboxAlertText(t, 'offload', stats!.offload)}</Notice> : null}
      {deletionAlert ? <Notice tone="warning">{outboxAlertText(t, 'deletion', stats!.deletion)}</Notice> : null}

      <StorageJobsSection ports={ports} />

      <div className="flex flex-wrap items-center gap-2">
        <Input
          value={keyword}
          onChange={(event) => applyKeyword(event.target.value)}
          placeholder={t('admin.resources.filter.keyword')}
          aria-label={t('admin.resources.filter.keyword')}
          className="max-w-64"
        />
        <Input
          value={userQuery}
          onChange={(event) => applyUserQuery(event.target.value)}
          placeholder={t('admin.resources.filter.userQuery')}
          aria-label={t('admin.resources.filter.userQuery')}
          className="max-w-64"
        />
        <Select
          value={kind}
          onValueChange={applyKind}
          options={kindOptions(t)}
          aria-label={t('admin.resources.filter.kind')}
          className="max-w-40"
        />
        <Select
          value={location}
          onValueChange={applyLocation}
          options={locationOptions(t)}
          aria-label={t('admin.resources.filter.location')}
          className="max-w-44"
        />
        <Select
          value={stateFilter}
          onValueChange={applyState}
          options={stateOptions(t)}
          aria-label={t('admin.resources.filter.state')}
          className="max-w-36"
        />
        <Select
          value={readiness}
          onValueChange={applyReadiness}
          options={readinessOptions(t)}
          aria-label={t('admin.resources.filter.status')}
          className="max-w-40"
        />
        <Select
          value={sort}
          onValueChange={applySort}
          options={sortOptions(t)}
          aria-label={t('admin.resources.filter.sort')}
          className="max-w-40"
        />
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <Input
          value={userId}
          onChange={(event) => applyFilter(setUserId, event.target.value)}
          placeholder={t('admin.resources.filter.userId')}
          aria-label={t('admin.resources.filter.userId')}
          className="max-w-48"
        />
        <Input
          value={projectId}
          onChange={(event) => applyFilter(setProjectId, event.target.value)}
          placeholder={t('admin.resources.filter.projectId')}
          aria-label={t('admin.resources.filter.projectId')}
          className="max-w-48"
        />
        <Input
          value={canvasId}
          onChange={(event) => applyFilter(setCanvasId, event.target.value)}
          placeholder={t('admin.resources.filter.canvasId')}
          aria-label={t('admin.resources.filter.canvasId')}
          className="max-w-48"
        />
        <Input
          value={scopeType}
          onChange={(event) => applyFilter(setScopeType, event.target.value)}
          placeholder={t('admin.resources.filter.scopeType')}
          aria-label={t('admin.resources.filter.scopeType')}
          className="max-w-56"
        />
        <Input
          value={scopeId}
          onChange={(event) => applyFilter(setScopeId, event.target.value)}
          placeholder={t('admin.resources.filter.scopeId')}
          aria-label={t('admin.resources.filter.scopeId')}
          className="max-w-48"
        />
        <Input
          value={provider}
          onChange={(event) => applyProvider(event.target.value)}
          placeholder={t('admin.resources.filter.provider')}
          aria-label={t('admin.resources.filter.provider')}
          className="max-w-48"
        />
        <Input
          value={bucket}
          onChange={(event) => applyBucket(event.target.value)}
          placeholder={t('admin.resources.filter.bucket')}
          aria-label={t('admin.resources.filter.bucket')}
          className="max-w-48"
        />
      </div>

      {chips.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2">
          {chips.map((chip) => (
            <span
              key={chip.id}
              className="inline-flex items-center gap-1 rounded-full border border-line bg-raised px-2 py-1 text-caption text-fg"
            >
              {chip.label}
              <Button
                variant="ghost"
                size="sm"
                aria-label={t('admin.resources.filter.chipRemove')}
                className="h-4 w-4 p-0"
                onClick={chip.onRemove}
              >
                <X className="h-3 w-3" />
              </Button>
            </span>
          ))}
        </div>
      ) : null}

      <div className="flex flex-wrap items-center gap-2">
        <Button
          variant="danger"
          size="sm"
          disabled={selectedCount === 0 || deleting}
          onClick={() => openDelete(selectedIds)}
        >
          {t('admin.resources.action.deleteSelected', { count: selectedCount })}
        </Button>
        {selectedCount > 0 ? (
          <Button variant="ghost" size="sm" disabled={deleting} onClick={() => setSelected({})}>
            {t('admin.resources.action.clearSelection')}
          </Button>
        ) : null}
      </div>

      {scopeIncomplete ? (
        <Notice tone="warning">{t('admin.resources.scope.incomplete')}</Notice>
      ) : loadFailed ? (
        <Notice tone="danger">{t('admin.resources.loadFailed')}</Notice>
      ) : null}
      {notice ? <Notice tone={notice.tone}>{notice.text}</Notice> : null}

      {rows.length === 0 && !loading ? (
        loadFailed || scopeIncomplete ? null : (
          <EmptyState variant="prominent"
            title={t('admin.common.emptyTitle')}
            description={t('admin.common.emptyHint')}
          />
        )
      ) : (
        <div className="overflow-x-auto rounded-md border border-line bg-surface">
          <table className="w-full border-collapse text-ui">
            <thead>
              <tr className="border-b border-line bg-raised">
                <th className="w-10 px-3 py-2">
                  <input
                    ref={pageCheckboxRef}
                    type="checkbox"
                    aria-label={t('admin.resources.action.selectPage')}
                    checked={pageSelected}
                    onChange={toggleSelectPage}
                  />
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.id')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.objectKey')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.user')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.kind')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.spec')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.status')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.provider')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.bucket')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.mimeType')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.location')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.size')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.time')}
                </th>
                <th className="px-3 py-2 text-right text-caption font-semibold text-muted">
                  {t('admin.resources.action.preview')}
                </th>
                <th className="px-3 py-2 text-right text-caption font-semibold text-muted">
                  {t('admin.resources.action.download')}
                </th>
                <th className="px-3 py-2 text-right text-caption font-semibold text-muted">
                  {t('admin.resources.action.deleteRow')}
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => {
                const id = String(row.id)
                const isSelected = selected[id] === true
                return (
                  <tr key={id} className="h-11 border-b border-line last:border-b-0 hover:bg-raised">
                    <td className="px-3 py-2">
                      <input
                        type="checkbox"
                        aria-label={t('admin.resources.action.selectRow', { id })}
                        checked={isSelected}
                        onChange={() => toggleSelect(id)}
                      />
                    </td>
                    <td className="max-w-64 truncate px-3 py-2 text-fg">{id}</td>
                    <td className="max-w-64 truncate px-3 py-2 text-fg" title={String(row.objectKey ?? '')}>
                      {String(row.objectKey ?? '')}
                    </td>
                    <td className="max-w-40 truncate px-3 py-2 text-fg">
                      {String(row.userName ?? row.user ?? '')}
                    </td>
                    <td className="px-3 py-2 text-fg">{String(row.kind ?? '')}</td>
                    <td className="px-3 py-2 text-fg">{resourceSpec(row)}</td>
                    <td className="px-3 py-2 text-fg">
                      <StatusBadge status={String(row.status ?? '')} />
                    </td>
                    <td className="px-3 py-2 text-fg">{String(row.provider ?? '')}</td>
                    <td className="max-w-40 truncate px-3 py-2 text-fg">{String(row.bucket ?? '')}</td>
                    <td className="max-w-40 truncate px-3 py-2 text-fg">{String(row.mimeType ?? '')}</td>
                    <td className="px-3 py-2 text-fg">{String(row.storageLocation ?? '')}</td>
                    <td className="px-3 py-2 text-fg">
                      {formatBytes(typeof row.sizeBytes === 'number' && row.sizeBytes > 0 ? row.sizeBytes : typeof row.size === 'number' ? row.size : null)}
                    </td>
                    <td className="px-3 py-2 text-fg">{String(row.time ?? '')}</td>
                    <td className="px-3 py-2 text-right">
                      <Button
                        variant="outline"
                        size="sm"
                        disabled={!isResourceReady(row)}
                        title={isResourceReady(row) ? undefined : t('admin.resources.action.notReady')}
                        onClick={() => void openPreviewRow(row)}
                      >
                        {t('admin.resources.action.preview')}
                      </Button>
                    </td>
                    <td className="px-3 py-2 text-right">
                      <Button
                        variant="outline"
                        size="sm"
                        disabled={!isResourceReady(row) || downloadingId !== ''}
                        title={isResourceReady(row) ? undefined : t('admin.resources.action.notReady')}
                        onClick={() => void downloadRow(row)}
                      >
                        {t('admin.resources.action.download')}
                      </Button>
                    </td>
                    <td className="px-3 py-2 text-right">
                      <Button
                        variant="danger"
                        size="sm"
                        disabled={deleting}
                        onClick={() => openDelete([id])}
                      >
                        {t('admin.resources.action.deleteRow')}
                      </Button>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}

      <div className="flex items-center justify-between gap-2">
        <span className="text-caption text-muted">
          {t('admin.resources.pagination.page', { page, total: totalPages, totalItems: total })}
        </span>
        <div className="flex items-center gap-2">
          <Select
            value={String(pageSize)}
            onValueChange={applyPageSize}
            options={PAGE_SIZES.map((size) => ({
              value: String(size),
              label: t('admin.resources.pagination.pageSize', { size }),
            }))}
            aria-label={t('admin.resources.pagination.pageSize', { size: pageSize })}
            className="max-w-40"
          />
          <Button variant="outline" size="sm" disabled={page <= 1} onClick={() => setPage((p) => Math.max(1, p - 1))}>
            {t('admin.resources.pagination.prev')}
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={page >= totalPages}
            onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
          >
            {t('admin.resources.pagination.next')}
          </Button>
        </div>
      </div>

      <ConfirmDialog
        open={pendingDeleteIds !== null}
        title={t('admin.resources.delete.confirmTitle')}
        description={t('admin.resources.delete.confirmDescription', { count: pendingDeleteIds?.length ?? 0 })}
        confirmLabel={t('admin.common.delete')}
        cancelLabel={t('admin.common.cancel')}
        danger
        onConfirm={() => void confirmDeleteResources()}
        onCancel={() => setPendingDeleteIds(null)}
      />

      {preview ? (
        <ConfirmDialog
          open
          title={preview.id}
          confirmLabel={t('admin.common.close')}
          cancelLabel={t('admin.common.close')}
          onConfirm={closePreview}
          onCancel={closePreview}
        >
          <div className="flex flex-col items-center gap-3 px-4 pb-4">
            {preview.kind === 'image' ? (
              <MediaImage src={preview.url} alt={preview.filename} className="max-h-96 max-w-full" />
            ) : preview.kind === 'video' ? (
              <MediaVideo src={preview.url} controls preload="metadata" className="max-h-96 max-w-full" />
            ) : preview.kind === 'audio' ? (
              <audio controls src={preview.url} className="w-full" />
            ) : (
              <a href={preview.url} download={preview.filename} className="text-info underline">
                {t('admin.resources.action.download')}
              </a>
            )}
            <a href={preview.url} download={preview.filename} className="text-caption text-muted underline">
              {t('admin.resources.action.download')}
            </a>
          </div>
        </ConfirmDialog>
      ) : null}

      <ConfirmDialog
        open={referenceGroups.length > 0}
        title={t('admin.resources.delete.referencesTitle')}
        confirmLabel={t('admin.common.close')}
        cancelLabel={t('admin.common.close')}
        onConfirm={() => setReferenceSummary(null)}
        onCancel={() => setReferenceSummary(null)}
      >
        <div className="flex max-h-96 flex-col gap-3 overflow-y-auto px-4 pb-4">
          {referenceGroups.map((group) => (
            <div key={group.resourceId} className="rounded-md border border-line bg-surface px-3 py-2">
              <p className="text-caption font-semibold text-fg">{group.resourceId}</p>
              <div className="mt-1 flex flex-wrap gap-x-3 gap-y-1">
                {group.refs.slice(0, REFERENCE_PREVIEW_LIMIT).map((ref) => (
                  <span key={ref.id} className="text-caption text-muted">
                    {t('admin.resources.delete.referenceItem', { kind: ref.kind, title: ref.title || ref.id })}
                  </span>
                ))}
                {group.refs.length > REFERENCE_PREVIEW_LIMIT ? (
                  <span className="text-caption text-muted">
                    {t('admin.resources.delete.referenceMore', { count: group.refs.length })}
                  </span>
                ) : null}
              </div>
            </div>
          ))}
        </div>
      </ConfirmDialog>
    </div>
  )
}
