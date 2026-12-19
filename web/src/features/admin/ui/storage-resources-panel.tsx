import { useCallback, useEffect, useMemo, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { MediaImage } from '@/shared/ui/media-image'
import { MediaVideo } from '@/shared/ui/media-video'
import { Select } from '@/shared/ui/select'
import { useResourcePreview } from '../hooks/use-resource-preview'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import { StatCard } from './controls/stat-card'
import { formatBytes } from '../model/format'
import type { AdminPorts } from '../model/ports'
import type { AdminRow, AdminStorageResourceStats } from '../model/types'

/**
 * 后台存储资源面板：统计卡、关键词 / 类型 / 位置筛选、分页、勾选批量删除与文件预览。
 *
 * 数据经 `AdminPorts` 注入；未接通 / 分类化失败时面板保持空态外壳，不造假回执。
 * 预览字节由 `readStorageResourceFile` 端口取回；对象 URL 生命周期收敛在预览 hook（设备下载轴）。
 */

const PAGE_SIZE = 20

interface PanelNotice {
  tone: 'info' | 'warning' | 'danger'
  text: string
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

export function StorageResourcesPanel(props: { ports: AdminPorts }) {
  const t = useT()
  const ports = props.ports

  const [keyword, setKeyword] = useState('')
  const [kind, setKind] = useState('')
  const [location, setLocation] = useState('')
  const [page, setPage] = useState(1)
  const [rows, setRows] = useState<AdminRow[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(false)
  const [stats, setStats] = useState<AdminStorageResourceStats | null>(null)
  const [selected, setSelected] = useState<Record<string, true>>({})
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [notice, setNotice] = useState<PanelNotice | null>(null)
  const [refreshTick, setRefreshTick] = useState(0)
  const { preview, open: openPreview, close: closePreview } = useResourcePreview(ports)

  const loadList = useCallback(async () => {
    setLoading(true)
    const pageResult = await ports.listStorageResources({
      keyword: keyword.trim() || undefined,
      kind: kind || undefined,
      location: location || undefined,
      page,
      pageSize: PAGE_SIZE,
    })
    setRows(pageResult?.rows ?? [])
    setTotal(pageResult?.total ?? 0)
    setLoading(false)
  }, [ports, keyword, kind, location, page])

  useEffect(() => {
    let alive = true
    void loadList()
      .catch(() => {
        if (alive) {
          setRows([])
          setTotal(0)
          setLoading(false)
        }
      })
    return () => {
      alive = false
    }
  }, [loadList, refreshTick])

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
  }, [ports])

  const selectedIds = useMemo(() => Object.keys(selected), [selected])

  const applyKeyword = (value: string) => {
    setKeyword(value)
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

  const allSelected = rows.length > 0 && rows.every((row) => selected[String(row.id)] === true)
  const toggleSelectPage = () => {
    setSelected((current) => {
      const next = { ...current }
      for (const row of rows) {
        const id = String(row.id)
        if (allSelected) {
          delete next[id]
        } else {
          next[id] = true
        }
      }
      return next
    })
  }

  const openPreviewRow = async (row: AdminRow) => {
    const ok = await openPreview(row)
    if (!ok) setNotice({ tone: 'danger', text: t('admin.resources.preview.unavailable') })
  }

  const confirmDeleteResources = async () => {
    const ids = selectedIds
    setConfirmDelete(false)
    if (ids.length === 0) return
    const result = await ports.deleteStorageResources(ids)
    setSelected({})
    setNotice({
      tone: result.failed.length === 0 && result.referenced.length === 0 ? 'info' : 'warning',
      text: t('admin.resources.delete.done', {
        deleted: result.deleted.length,
        failed: result.failed.length,
        referenced: result.referenced.length,
      }),
    })
    setRefreshTick((tick) => tick + 1)
  }

  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE))

  return (
    <div className="flex flex-col gap-4">
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <StatCard
          label={t('admin.resources.stats.total')}
          value={stats ? stats.totalResources : null}
          hint={formatBytes(stats?.totalStoredBytes)}
        />
        <StatCard label={t('admin.resources.stats.pendingOffload')} value={stats ? stats.pendingOffload : null} />
        <StatCard label={t('admin.resources.stats.failedDeletion')} value={stats ? stats.failedDeletion : null} />
        <StatCard label={t('admin.resources.stats.bytes')} value={stats ? formatBytes(stats.totalStoredBytes) : null} />
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <Input
          value={keyword}
          onChange={(event) => applyKeyword(event.target.value)}
          placeholder={t('admin.resources.filter.keyword')}
          aria-label={t('admin.resources.filter.keyword')}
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
        <Button
          variant="danger"
          size="sm"
          disabled={selectedIds.length === 0}
          onClick={() => setConfirmDelete(true)}
        >
          {t('admin.resources.action.deleteSelected', { count: selectedIds.length })}
        </Button>
      </div>

      {notice ? <Notice tone={notice.tone}>{notice.text}</Notice> : null}

      {rows.length === 0 && !loading ? (
        <EmptyState variant="prominent"
          title={t('admin.common.emptyTitle')}
          description={t('admin.common.emptyHint')}
        />
      ) : (
        <div className="overflow-x-auto rounded-md border border-line bg-surface">
          <table className="w-full border-collapse text-ui">
            <thead>
              <tr className="border-b border-line bg-raised">
                <th className="w-10 px-3 py-2">
                  <input
                    type="checkbox"
                    aria-label={t('admin.resources.action.selectPage')}
                    checked={allSelected}
                    onChange={toggleSelectPage}
                  />
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.id')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.user')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.kind')}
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
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => {
                const id = String(row.id)
                const isSelected = selected[id] === true
                return (
                  <tr key={id} className="border-b border-line last:border-b-0 hover:bg-raised">
                    <td className="px-3 py-2">
                      <input
                        type="checkbox"
                        aria-label={t('admin.resources.action.selectRow', { id })}
                        checked={isSelected}
                        onChange={() => toggleSelect(id)}
                      />
                    </td>
                    <td className="max-w-64 truncate px-3 py-2 text-fg">{id}</td>
                    <td className="max-w-40 truncate px-3 py-2 text-fg">{String(row.user ?? '')}</td>
                    <td className="px-3 py-2 text-fg">{String(row.kind ?? '')}</td>
                    <td className="px-3 py-2 text-fg">{String(row.storageLocation ?? '')}</td>
                    <td className="px-3 py-2 text-fg">{formatBytes(typeof row.size === 'number' ? row.size : null)}</td>
                    <td className="px-3 py-2 text-fg">{String(row.time ?? '')}</td>
                    <td className="px-3 py-2 text-right">
                      <Button variant="outline" size="sm" onClick={() => void openPreviewRow(row)}>
                        {t('admin.resources.action.preview')}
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
        open={confirmDelete}
        title={t('admin.resources.delete.confirmTitle')}
        description={t('admin.resources.delete.confirmDescription', { count: selectedIds.length })}
        confirmLabel={t('admin.common.delete')}
        cancelLabel={t('admin.common.cancel')}
        danger
        onConfirm={() => void confirmDeleteResources()}
        onCancel={() => setConfirmDelete(false)}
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
    </div>
  )
}
