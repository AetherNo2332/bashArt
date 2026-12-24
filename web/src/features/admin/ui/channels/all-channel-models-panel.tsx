import { useEffect, useMemo, useState } from 'react'
import { useT } from '@/i18n/react'
import { Search, Trash2, X } from 'lucide-react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import type { ChannelWorkspaceController } from '../../hooks/use-channel-workspace'
import {
  ALL_MODELS_PAGE_SIZE,
  CAPABILITY_OPTIONS,
  MAX_BATCH_SELECTION,
  selectVisibleModels,
} from '../../model/channel-workspace'
import { selectBatchModels } from '../../model/batch-ops'
import {
  CAPABILITY_FILTER_KEYS,
  MODEL_STATUS_FILTER_KEYS,
} from '../../model/channel-workspace-labels'
import type { CapabilityFilter, ModelStatusFilter } from '../../model/channel-workspace'
import type { AdminChannelModelRecord } from '../../model/types'
import { BatchProtocolDialog } from './batch-protocol-dialog'
import { BatchRepriceDialog } from './batch-reprice-dialog'
import { ResultFailureNotice, WorkspaceConfirm } from './dialog'
import { ModelTable } from './model-table'
import { WorkspacePagination } from './pagination'

/**
 * 全渠道模型面板（`/admin/models`）：
 * 跨渠道筛选 / 分页 / 多选与批量条；编辑通过回调挂载点接入。
 * 批量调价 / 修改协议保留外部 `onBatchReprice` / `onBatchProtocol` 优先权；
 * 未注入时使用内置批量对话框（真实提交、清空选择并刷新列表）。
 */
export function AllChannelModelsPanel(props: {
  ctrl: ChannelWorkspaceController
  onEditModel: (item: AdminChannelModelRecord) => void
  onBatchReprice?: (ids: string[]) => void
  onBatchProtocol?: (ids: string[]) => void
  onOpenChannel?: (channelId: string) => void
}) {
  const t = useT()
  const ctrl = props.ctrl
  const [keyword, setKeyword] = useState('')
  const [capability, setCapability] = useState<CapabilityFilter>('all')
  const [status, setStatus] = useState<ModelStatusFilter>('all')
  const [channelId, setChannelId] = useState('all')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(ALL_MODELS_PAGE_SIZE)
  const [selected, setSelected] = useState<string[]>([])
  const [limitNotice, setLimitNotice] = useState(false)
  const [confirmDisable, setConfirmDisable] = useState<AdminChannelModelRecord | null>(null)
  const [confirmDelete, setConfirmDelete] = useState<AdminChannelModelRecord | null>(null)
  const [confirmBatchDelete, setConfirmBatchDelete] = useState(false)
  const [batchRepriceIds, setBatchRepriceIds] = useState<string[] | null>(null)
  const [batchProtocolIds, setBatchProtocolIds] = useState<string[] | null>(null)
  const [failure, setFailure] = useState<{ ok: false; kind: string; message: string } | null>(null)

  const visible = useMemo(
    () =>
      selectVisibleModels(ctrl.models, {
        keyword,
        capability,
        status,
        channelId,
        healthByKey: ctrl.modelHealth,
      }),
    [ctrl.models, keyword, capability, status, channelId, ctrl.modelHealth],
  )
  const paged = useMemo(
    () => visible.slice((page - 1) * pageSize, page * pageSize),
    [visible, page, pageSize],
  )
  const enabledCount = useMemo(
    () => visible.filter((item) => item.enabled && item.channelEnabled).length,
    [visible],
  )
  const hasFilters = Boolean(keyword || capability !== 'all' || status !== 'all' || channelId !== 'all')
  const batchRepriceModels = useMemo(
    () => (batchRepriceIds ? selectBatchModels(ctrl.models, batchRepriceIds) : []),
    [batchRepriceIds, ctrl.models],
  )
  const batchProtocolModels = useMemo(
    () => (batchProtocolIds ? selectBatchModels(ctrl.models, batchProtocolIds) : []),
    [batchProtocolIds, ctrl.models],
  )

  const openBatchReprice = (ids: string[]) => {
    if (props.onBatchReprice) {
      props.onBatchReprice(ids)
      return
    }
    setBatchRepriceIds([...ids])
  }

  const openBatchProtocol = (ids: string[]) => {
    if (props.onBatchProtocol) {
      props.onBatchProtocol(ids)
      return
    }
    setBatchProtocolIds([...ids])
  }

  const loadTiers = ctrl.loadTiers
  useEffect(() => {
    for (const item of paged) {
      if (ctrl.tiersByModel[item.id] === undefined) void loadTiers(item.id)
    }
  }, [paged, ctrl.tiersByModel, loadTiers])

  const toggleSelect = (id: string, checked: boolean) => {
    setLimitNotice(false)
    setSelected((current) => {
      if (checked) {
        if (current.includes(id)) return current
        if (current.length >= MAX_BATCH_SELECTION) {
          setLimitNotice(true)
          return current
        }
        return [...current, id]
      }
      return current.filter((item) => item !== id)
    })
  }

  const toggleSelectAll = (ids: string[], checked: boolean) => {
    setLimitNotice(false)
    if (!checked) {
      setSelected((current) => current.filter((id) => !ids.includes(id)))
      return
    }
    setSelected((current) => {
      const next = Array.from(new Set([...current, ...ids]))
      if (next.length > MAX_BATCH_SELECTION) {
        setLimitNotice(true)
        return next.slice(0, MAX_BATCH_SELECTION)
      }
      return next
    })
  }

  const handleResult = async (result: { ok: true } | { ok: false; kind: string; message: string }) => {
    if (!result.ok) {
      setFailure(result)
      return
    }
    setFailure(null)
    await ctrl.reload()
  }

  const confirmAction = async () => {
    if (confirmDelete) {
      const item = confirmDelete
      setConfirmDelete(null)
      await handleResult(await ctrl.deleteChannelModel(item.id))
      return
    }
    if (confirmBatchDelete) {
      setConfirmBatchDelete(false)
      const result = await ctrl.batchDeleteChannelModels(selected)
      await handleResult(result)
      setSelected([])
      return
    }
    if (confirmDisable) {
      const item = confirmDisable
      setConfirmDisable(null)
      await handleResult(await ctrl.toggleChannelModel(item.id, false))
    }
  }

  return (
    <div className="flex flex-col gap-3">
      {ctrl.loadError ? <ResultFailureNotice result={{ ok: false, kind: 'unavailable', message: ctrl.loadError }} /> : null}
      {failure ? <ResultFailureNotice result={failure} /> : null}
      {ctrl.healthError ? <Notice tone="warning">{t('admin.channelWorkspace.health.unavailable')}</Notice> : null}

      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-64 flex-1">
          <Search aria-hidden="true" className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted" />
          <Input
            type="search"
            className="pl-8"
            value={keyword}
            placeholder={t('admin.channelWorkspace.searchAllModels')}
            aria-label={t('admin.channelWorkspace.searchAllModels')}
            onChange={(event) => {
              setKeyword(event.target.value)
              setPage(1)
            }}
          />
        </div>
        <Select
          className="w-32"
          aria-label={t('admin.channelWorkspace.filterCapability')}
          value={capability}
          options={CAPABILITY_OPTIONS.map((value) => ({
            value,
            label: t(CAPABILITY_FILTER_KEYS[value]),
          }))}
          onValueChange={(value) => {
            setCapability(value as CapabilityFilter)
            setPage(1)
          }}
        />
        <Select
          className="w-48"
          aria-label={t('admin.channelWorkspace.filterModelStatus')}
          value={status}
          options={(['all', 'enabled', 'disabled', 'unhealthy'] as const).map((value) => ({
            value,
            label: t(MODEL_STATUS_FILTER_KEYS[value]),
          }))}
          onValueChange={(value) => {
            setStatus(value as ModelStatusFilter)
            setPage(1)
          }}
        />
        <Select
          className="w-44"
          aria-label={t('admin.channelWorkspace.filterChannel')}
          value={channelId}
          options={[
            { value: 'all', label: t('admin.channelWorkspace.allChannels') },
            ...ctrl.channels.map((channel) => ({ value: channel.id, label: channel.name })),
          ]}
          onValueChange={(value) => {
            setChannelId(value)
            setPage(1)
          }}
        />
        {hasFilters ? (
          <Button
            variant="ghost"
            size="sm"
            onClick={() => {
              setKeyword('')
              setCapability('all')
              setStatus('all')
              setChannelId('all')
              setPage(1)
            }}
          >
            <X className="size-3.5" />
            {t('admin.channelWorkspace.resetFilters')}
          </Button>
        ) : null}
      </div>

      <div className="flex items-center justify-between gap-2 text-caption text-muted">
        <span className="tabular-nums">
          {t('admin.channelWorkspace.enabledCount', {
            enabled: String(enabledCount),
            total: String(visible.length),
          })}
        </span>
      </div>

      {selected.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2 rounded-md border border-line bg-raised px-3 py-2 text-caption text-fg">
          <span className="tabular-nums">{t('admin.channelWorkspace.batchSelected', { count: String(selected.length) })}</span>
          <Button size="sm" disabled={ctrl.busy} onClick={() => openBatchReprice(selected)}>
            {t('admin.channelWorkspace.batchReprice')}
          </Button>
          <Button size="sm" disabled={ctrl.busy} onClick={() => openBatchProtocol(selected)}>
            {t('admin.channelWorkspace.batchProtocol')}
          </Button>
          <Button variant="danger" size="sm" disabled={ctrl.busy} onClick={() => setConfirmBatchDelete(true)}>
            <Trash2 className="size-3.5" />
            {t('admin.channelWorkspace.batchDelete')}
          </Button>
          <Button variant="ghost" size="sm" disabled={ctrl.busy} onClick={() => setSelected([])}>
            {t('admin.channelWorkspace.batchClear')}
          </Button>
        </div>
      ) : null}
      {limitNotice ? <Notice tone="warning">{t('admin.channelWorkspace.batchLimit')}</Notice> : null}

      <ModelTable
        mode="all"
        rows={paged}
        totalCount={ctrl.models.length}
        allPageIds={paged.map((item) => item.id)}
        selected={selected}
        healthByKey={ctrl.modelHealth}
        tiersByModel={ctrl.tiersByModel}
        healthError={ctrl.healthError}
        loading={ctrl.loading}
        busy={ctrl.busy}
        pendingId={ctrl.pendingId}
        actions={{
          onEdit: props.onEditModel,
          onToggle: (item, enabled) => {
            if (enabled) {
              void ctrl.toggleChannelModel(item.id, true).then(handleResult)
            } else {
              setConfirmDisable(item)
            }
          },
          onDelete: (item) => setConfirmDelete(item),
          onOpenChannel: props.onOpenChannel,
          onToggleSelect: toggleSelect,
          onToggleSelectAll: toggleSelectAll,
        }}
      />
      <WorkspacePagination
        page={page}
        pageSize={pageSize}
        total={visible.length}
        onPageChange={setPage}
        onPageSizeChange={(next) => {
          setPageSize(next)
          setPage(1)
        }}
      />

      <WorkspaceConfirm
        open={confirmDisable !== null}
        title={t('admin.channelWorkspace.confirmDisableModelTitle')}
        description={t('admin.channelWorkspace.confirmDisableModelBody')}
        confirmLabel={t('admin.channelWorkspace.confirmDisable')}
        busy={ctrl.busy}
        onCancel={() => setConfirmDisable(null)}
        onConfirm={() => void confirmAction()}
      />
      <WorkspaceConfirm
        open={confirmDelete !== null}
        title={t('admin.channelWorkspace.confirmDeleteModelTitle')}
        description={t('admin.channelWorkspace.confirmDeleteModelBody')}
        confirmLabel={t('admin.channelWorkspace.confirmDelete')}
        danger
        busy={ctrl.busy}
        onCancel={() => setConfirmDelete(null)}
        onConfirm={() => void confirmAction()}
      />
      <WorkspaceConfirm
        open={confirmBatchDelete}
        title={t('admin.channelWorkspace.confirmDeleteSelectedTitle')}
        description={t('admin.channelWorkspace.confirmDeleteSelectedBody', { count: String(selected.length) })}
        confirmLabel={t('admin.channelWorkspace.confirmDelete')}
        danger
        busy={ctrl.busy}
        onCancel={() => setConfirmBatchDelete(false)}
        onConfirm={() => void confirmAction()}
      />
      <BatchRepriceDialog
        open={batchRepriceIds !== null}
        models={batchRepriceModels}
        busy={ctrl.busy}
        onClose={() => setBatchRepriceIds(null)}
        onSubmit={(ids, patch) => ctrl.batchRepriceChannelModels(ids, patch)}
        onSaved={() => {
          setLimitNotice(false)
          setSelected([])
        }}
      />
      <BatchProtocolDialog
        open={batchProtocolIds !== null}
        models={batchProtocolModels}
        protocols={ctrl.protocols}
        protocolsError={ctrl.protocolFailure ?? ctrl.protocolError}
        onRetryProtocols={() => void ctrl.reload()}
        busy={ctrl.busy}
        onClose={() => setBatchProtocolIds(null)}
        onSubmit={(ids, protocol) => ctrl.batchUpdateChannelModelProtocol(ids, protocol)}
        onSaved={() => {
          setLimitNotice(false)
          setSelected([])
        }}
      />
    </div>
  )
}
