import { useEffect, useMemo, useState } from 'react'
import { useT } from '@/i18n/react'
import { ListOrdered, Plus, RefreshCw, Search, Trash2, X } from 'lucide-react'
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
import {
  CAPABILITY_FILTER_KEYS,
  MODEL_STATUS_FILTER_KEYS,
} from '../../model/channel-workspace-labels'
import type { AdminActionResult } from '../../model/ports'
import type {
  ModelStatusFilter,
  CapabilityFilter,
} from '../../model/channel-workspace'
import type {
  AdminChannelModelRecord,
  AdminChannelRecord,
} from '../../model/types'
import type { UpstreamCandidateRow } from '../../model/axes/provider-probe'
import { ChannelModelFormDialog } from './channel-model-form-dialog'
import { ChannelOrderDialog } from './channel-order-dialog'
import { ResultFailureNotice, WorkspaceConfirm } from './dialog'
import { ModelTable } from './model-table'
import { WorkspacePagination } from './pagination'
import { PriceTierDialog } from './price-tier-dialog'
import { UpstreamImportDialog } from './transfer-dialogs'

interface ConfirmState {
  kind: 'toggle' | 'delete' | 'batchDelete'
  item?: AdminChannelModelRecord
}

/**
 * 单个渠道下的模型管理：筛选、分页、多选、行操作、排序、上游拉取与规格价格档。
 * 所有 IO 经注入的 controller 端口完成；批次 2 的统一调价 / 修改协议对话框通过
 * onBatchReprice / onBatchProtocol 挂载，未注入时不渲染空按钮。
 */
export function ChannelModelManager(props: {
  ctrl: ChannelWorkspaceController
  channel: AdminChannelRecord
  onChanged: () => void
  onBatchReprice?: (ids: string[]) => void
  onBatchProtocol?: (ids: string[]) => void
}) {
  const t = useT()
  const ctrl = props.ctrl
  const [keyword, setKeyword] = useState('')
  const [capability, setCapability] = useState<CapabilityFilter>('all')
  const [status, setStatus] = useState<ModelStatusFilter>('all')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(ALL_MODELS_PAGE_SIZE)
  const [selected, setSelected] = useState<string[]>([])
  const [limitNotice, setLimitNotice] = useState(false)
  const [modelDialog, setModelDialog] = useState<{ mode: 'create' | 'edit' | 'copy'; item: AdminChannelModelRecord | null } | null>(null)
  const [orderOpen, setOrderOpen] = useState(false)
  const [upstreamOpen, setUpstreamOpen] = useState(false)
  const [upstreamCandidates, setUpstreamCandidates] = useState<UpstreamCandidateRow[]>([])
  const [tierModel, setTierModel] = useState<AdminChannelModelRecord | null>(null)
  const [confirm, setConfirm] = useState<ConfirmState | null>(null)
  const [actionFailure, setActionFailure] = useState<{ ok: false; kind: string; message: string } | null>(null)
  const [probeResult, setProbeResult] = useState<{ ok: true; detail: string } | { ok: false; kind: string; message: string } | null>(null)

  const channelModels = useMemo(
    () => ctrl.models.filter((item) => item.channelId === props.channel.id),
    [ctrl.models, props.channel.id],
  )
  const visible = useMemo(
    () =>
      selectVisibleModels(channelModels, {
        keyword,
        capability,
        status,
        channelId: props.channel.id,
        healthByKey: ctrl.modelHealth,
      }),
    [channelModels, keyword, capability, status, props.channel.id, ctrl.modelHealth],
  )
  const paged = useMemo(
    () => visible.slice((page - 1) * pageSize, page * pageSize),
    [visible, page, pageSize],
  )
  const hasFilters = Boolean(keyword || capability !== 'all' || status !== 'all')

  useEffect(() => {
    setSelected([])
    setKeyword('')
    setCapability('all')
    setStatus('all')
    setPage(1)
    setActionFailure(null)
    setProbeResult(null)
  }, [props.channel.id])

  const loadTiers = ctrl.loadTiers
  useEffect(() => {
    if (tierModel) void loadTiers(tierModel.id)
  }, [tierModel, loadTiers])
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

  const afterWrite = async <T extends AdminActionResult>(result: T): Promise<T> => {
    if (!result.ok) {
      setActionFailure(result)
      return result
    }
    setActionFailure(null)
    await ctrl.loadChannelModels(props.channel.id)
    props.onChanged()
    return result
  }

  const fetchModels = async () => {
    setActionFailure(null)
    const candidates = await ctrl.fetchUpstreamModels(props.channel.id)
    if (candidates === null) {
      setActionFailure({ ok: false, kind: 'unavailable', message: '' })
      return
    }
    setUpstreamCandidates(candidates)
    setUpstreamOpen(true)
  }

  const probe = async (item: AdminChannelModelRecord) => {
    setProbeResult(null)
    setActionFailure(null)
    setProbeResult(await ctrl.probeChannelModel(item.id))
  }

  const runConfirm = async () => {
    if (!confirm) return
    const state = confirm
    setConfirm(null)
    if (state.kind === 'toggle' && state.item) {
      await afterWrite(await ctrl.toggleChannelModel(state.item.id, !state.item.enabled))
      return
    }
    if (state.kind === 'delete' && state.item) {
      await afterWrite(await ctrl.deleteChannelModel(state.item.id))
      return
    }
    if (state.kind === 'batchDelete') {
      const result: AdminActionResult = await ctrl.batchDeleteChannelModels(selected)
      await afterWrite(result)
      setSelected([])
    }
  }

  const confirmCopy = (item: AdminChannelModelRecord) => ({
    ...item,
    id: '',
    modelKey: '',
    displayName: '',
  })

  const confirmTitle =
    confirm?.kind === 'batchDelete'
      ? t('admin.channelWorkspace.confirmDeleteSelectedTitle')
      : confirm?.kind === 'delete'
        ? t('admin.channelWorkspace.confirmDeleteModelTitle')
        : confirm?.item?.enabled
          ? t('admin.channelWorkspace.confirmDisableModelTitle')
          : t('admin.channelWorkspace.confirmEnableModelTitle')
  const confirmBody =
    confirm?.kind === 'batchDelete'
      ? t('admin.channelWorkspace.confirmDeleteSelectedBody', { count: String(selected.length) })
      : confirm?.kind === 'delete'
        ? t('admin.channelWorkspace.confirmDeleteModelBody')
        : confirm?.item?.enabled
          ? t('admin.channelWorkspace.confirmDisableModelBody')
          : t('admin.channelWorkspace.confirmEnableModelBody')
  const confirmLabel =
    confirm?.kind === 'delete' || confirm?.kind === 'batchDelete'
      ? t('admin.channelWorkspace.confirmDelete')
      : confirm?.item?.enabled
        ? t('admin.channelWorkspace.confirmDisable')
        : t('admin.channelWorkspace.confirmEnable')

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h3 className="text-heading font-semibold text-fg">
            {t('admin.channelWorkspace.modelManageTitle')}{' '}
            <span className="text-caption text-muted tabular-nums">{channelModels.length}</span>
          </h3>
          <p className="text-caption text-muted">{t('admin.channelWorkspace.modelHint')}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            disabled={ctrl.busy}
            onClick={() => setOrderOpen(true)}
          >
            <ListOrdered className="size-3.5" />
            {t('admin.channelWorkspace.modelOrder')}
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={ctrl.busy}
            onClick={() => void fetchModels()}
          >
            <RefreshCw className="size-3.5" />
            {t('admin.channelWorkspace.fetchUpstream')}
          </Button>
          <Button
            variant="default"
            size="sm"
            disabled={ctrl.busy}
            onClick={() => setModelDialog({ mode: 'create', item: null })}
          >
            <Plus className="size-3.5" />
            {t('admin.channelWorkspace.addModel')}
          </Button>
        </div>
      </div>

      {actionFailure ? <ResultFailureNotice result={actionFailure} /> : null}
      {probeResult ? (
        probeResult.ok ? (
          <Notice tone="info">{t('admin.channelWorkspace.probeSuccess', { detail: probeResult.detail })}</Notice>
        ) : (
          <ResultFailureNotice result={probeResult} />
        )
      ) : null}

      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-56 flex-1">
          <Search aria-hidden="true" className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted" />
          <Input
            type="search"
            className="pl-8"
            value={keyword}
            placeholder={t('admin.channelWorkspace.modelSearchPlaceholder')}
            aria-label={t('admin.channelWorkspace.modelSearchPlaceholder')}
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
          className="w-44"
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
        {hasFilters ? (
          <Button
            variant="ghost"
            size="sm"
            onClick={() => {
              setKeyword('')
              setCapability('all')
              setStatus('all')
              setPage(1)
            }}
          >
            <X className="size-3.5" />
            {t('admin.channelWorkspace.resetFilters')}
          </Button>
        ) : null}
      </div>

      {selected.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2 rounded-md border border-line bg-raised px-3 py-2 text-caption text-fg">
          <span className="tabular-nums">{t('admin.channelWorkspace.batchSelected', { count: String(selected.length) })}</span>
          {props.onBatchReprice ? (
            <Button size="sm" disabled={ctrl.busy} onClick={() => props.onBatchReprice?.(selected)}>
              {t('admin.channelWorkspace.batchReprice')}
            </Button>
          ) : null}
          {props.onBatchProtocol ? (
            <Button size="sm" disabled={ctrl.busy} onClick={() => props.onBatchProtocol?.(selected)}>
              {t('admin.channelWorkspace.batchProtocol')}
            </Button>
          ) : null}
          <Button variant="danger" size="sm" disabled={ctrl.busy} onClick={() => setConfirm({ kind: 'batchDelete' })}>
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
        mode="channel"
        rows={paged}
        totalCount={channelModels.length}
        allPageIds={paged.map((item) => item.id)}
        selected={selected}
        healthByKey={ctrl.modelHealth}
        tiersByModel={ctrl.tiersByModel}
        healthError={ctrl.healthError}
        loading={ctrl.loading}
        busy={ctrl.busy}
        pendingId={ctrl.pendingId}
        actions={{
          onEdit: (item) => setModelDialog({ mode: 'edit', item }),
          onToggle: (item) => setConfirm({ kind: 'toggle', item }),
          onDelete: (item) => setConfirm({ kind: 'delete', item }),
          onCopy: (item) => setModelDialog({ mode: 'copy', item: confirmCopy(item) }),
          onProbe: (item) => void probe(item),
          onTiers: (item) => setTierModel(item),
          onToggleSelect: toggleSelect,
          onToggleSelectAll: toggleSelectAll,
        }}
      />
      <div className="flex flex-wrap items-center justify-between gap-2 text-caption text-muted">
        <span className="tabular-nums">
          {t('admin.channelWorkspace.rowsCount', { count: String(visible.length) })}
        </span>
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
      </div>

      <ChannelModelFormDialog
        open={modelDialog !== null}
        mode={modelDialog?.mode ?? 'create'}
        initial={modelDialog?.item ?? null}
        channels={ctrl.channels}
        protocols={ctrl.protocols}
        protocolsError={ctrl.protocolError}
        onRetryProtocols={() => void ctrl.reload()}
        busy={ctrl.busy}
        onClose={() => setModelDialog(null)}
        onSubmit={async (input, id) => afterWrite(await ctrl.saveChannelModel(input, id))}
        tiers={modelDialog?.item?.id ? ctrl.tiersByModel[modelDialog.item.id] : undefined}
        onLoadTiers={ctrl.loadTiers}
        onSaveTier={ctrl.savePriceTier}
        onDeleteTier={ctrl.deletePriceTier}
      />
      <ChannelOrderDialog
        open={orderOpen}
        busy={ctrl.busy}
        target="models"
        items={channelModels.map((item) => ({
          id: item.id,
          name: item.displayName || item.modelKey,
          enabled: item.enabled,
        }))}
        onClose={() => setOrderOpen(false)}
        onSave={async (ids) => afterWrite(await ctrl.reorderChannelModels(props.channel.id, ids))}
      />
      <UpstreamImportDialog
        open={upstreamOpen}
        busy={ctrl.busy}
        candidates={upstreamCandidates}
        existingKeys={channelModels.flatMap((item) => [item.modelKey, item.providerModelKey])}
        onCancel={() => setUpstreamOpen(false)}
        onImport={(candidates) => {
          void ctrl.importUpstreamModels(props.channel.id, candidates).then(async (result) => {
            await afterWrite(result)
            if (result.ok) setUpstreamOpen(false)
          })
        }}
      />
      <PriceTierDialog
        open={tierModel !== null}
        model={tierModel}
        tiers={tierModel && ctrl.tiersByModel[tierModel.id] ? ctrl.tiersByModel[tierModel.id] ?? [] : []}
        loading={tierModel !== null && ctrl.tiersByModel[tierModel.id] === undefined}
        unavailable={tierModel !== null && ctrl.tiersByModel[tierModel.id] === null}
        busy={ctrl.busy}
        onClose={() => setTierModel(null)}
        onSave={async (tier) => {
          const result = await ctrl.savePriceTier(tier)
          if (result.ok && tierModel) await loadTiers(tierModel.id)
          return result
        }}
        onDelete={async (id) => {
          const result = await ctrl.deletePriceTier(id)
          if (result.ok && tierModel) await loadTiers(tierModel.id)
          return result
        }}
      />
      <WorkspaceConfirm
        open={confirm !== null}
        title={confirmTitle}
        description={confirmBody}
        confirmLabel={confirmLabel}
        danger={confirm?.kind === 'delete' || confirm?.kind === 'batchDelete' || confirm?.item?.enabled === true}
        busy={ctrl.busy}
        onCancel={() => setConfirm(null)}
        onConfirm={() => void runConfirm()}
      />
    </div>
  )
}
