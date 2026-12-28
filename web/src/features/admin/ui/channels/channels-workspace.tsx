import { useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import {
  Copy,
  Download,
  ListOrdered,
  Pencil,
  Plus,
  Power,
  Search,
  Settings2,
  SlidersHorizontal,
  Trash2,
  Upload,
} from 'lucide-react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Segmented } from '@/shared/ui/segmented'
import { Select } from '@/shared/ui/select'
import { Tag, type TagTone } from '@/shared/ui/tag'
import { useChannelWorkspace } from '../../hooks/use-channel-workspace'
import {
  channelSuccessRate,
  formatRate,
  healthTone,
  selectVisibleChannels,
  type ChannelStatusFilter,
} from '../../model/channel-workspace'
import {
  CHANNEL_STATUS_FILTER_KEYS,
  CHANNEL_WORKSPACE_VIEW_KEYS,
} from '../../model/channel-workspace-labels'
import { WORKSPACES, type WorkspaceMember } from '../../model/configs/workspaces'
import type { AdminActionResult, AdminPorts } from '../../model/ports'
import { configById } from '../../model/route'
import type {
  AdminChannelModelRecord,
  AdminChannelRecord,
  ChannelConfigImportResult,
  ChannelWriteInput,
} from '../../model/types'
import { ProviderCatalogWizard } from '../provider-catalog-wizard'
import { LogicalModelsPane } from '../logical-models/logical-models-pane'
import { ModelDefaultsPane } from '../model-defaults-pane'
import { selectBatchModels } from '../../model/batch-ops'
import { AllChannelModelsPanel } from './all-channel-models-panel'
import { BatchProtocolDialog } from './batch-protocol-dialog'
import { BatchRepriceDialog } from './batch-reprice-dialog'
import { ChannelFormDialog } from './channel-form-dialog'
import { ChannelModelFormDialog } from './channel-model-form-dialog'
import { ChannelModelManager } from './channel-model-manager'
import { ChannelOrderDialog } from './channel-order-dialog'
import { ResultFailureNotice, WorkspaceConfirm, WorkspaceDialog } from './dialog'
import { ModelSourceDialog } from './model-source-dialog'
import { ImportConfirmDialog, ImportResultDialog } from './transfer-dialogs'

/** channels 工作区声明（唯一真源 model/configs/workspaces.ts）；缺声明直接失败，不退化成空视图列表。 */
const WS = (() => {
  const found = WORKSPACES.find((workspace) => workspace.id === 'channels')
  if (found === undefined) throw new Error('admin: missing channels workspace declaration')
  return found
})()

/** 声明成员 → 视图键：配置成员取 configId，面板成员取 paneKey。 */
function memberKey(member: WorkspaceMember): string {
  return 'configId' in member ? member.configId : member.paneKey
}

/**
 * 视图选项：顺序即声明顺序；显示名先查渠道域标签覆写表（channel-workspace-labels 是 key → 文案唯一 owner），
 * 未命中再退回承载配置的 titleKey；两条来源都缺即失败，不静默退化成裸 key。
 */
const VIEW_OPTIONS: readonly { key: string; labelKey: MessageKey }[] = WS.members.map((member) => {
  const key = memberKey(member)
  const override = CHANNEL_WORKSPACE_VIEW_KEYS[key]
  const configTitleKey = configById(key)?.titleKey as MessageKey | undefined
  const labelKey = override ?? configTitleKey
  if (labelKey === undefined) throw new Error(`admin: channels workspace view ${key} has no label declaration`)
  return { key, labelKey }
})

/** 默认视图＝声明第一条成员（即渠道列表）。 */
const DEFAULT_VIEW = (() => {
  const first = WS.members[0]
  if (first === undefined) throw new Error('admin: channels workspace declaration is empty')
  return memberKey(first)
})()

/**
 * 渠道、渠道模型与逻辑模型的单入口工作区，并内嵌服务商目录、默认模型与模型来源弹窗。
 *
 * 顶部视图切换保存在组件本地 state，切换时保留选中渠道与筛选状态，不引入路由耦合；
 * 逻辑模型与渠道模型各自保留独立 hooks 状态源，仅在界面壳层集成。
 * 所有取数与写操作经 useChannelWorkspace 注入端口；UI 只呈现与接线，不直接 IO。
 * 批量调价 / 修改协议：全渠道模型面板使用自身内置对话框；单渠道模型管理由本装配视图
 * 内置对话框承接（成功后重挂模型管理以清空选择）。外部 onBatchReprice / onBatchProtocol
 * 仍保留优先权，未注入时使用内置对话框，无需 admin-shell 注入回调。
 */
export function ChannelsWorkspace(props: {
  ports: AdminPorts
  initialView?: string
  onChanged?: () => void
  onNavigate?: (to: string) => void
  onBatchReprice?: (ids: string[]) => void
  onBatchProtocol?: (ids: string[]) => void
}) {
  const t = useT()
  const ctrl = useChannelWorkspace(props.ports, props.onChanged)
  const [view, setView] = useState<string>(props.initialView ?? DEFAULT_VIEW)
  const [selectedChannelId, setSelectedChannelId] = useState('')
  const [keyword, setKeyword] = useState('')
  const [status, setStatus] = useState<ChannelStatusFilter>('all')
  const [channelForm, setChannelForm] = useState<{ open: boolean; editing: AdminChannelRecord | null }>({
    open: false,
    editing: null,
  })
  const [wizardOpen, setWizardOpen] = useState(false)
  const [modelDefaultsOpen, setModelDefaultsOpen] = useState(false)
  const [modelSourceOpen, setModelSourceOpen] = useState(false)
  const [orderOpen, setOrderOpen] = useState(false)
  const [importFile, setImportFile] = useState<File | null>(null)
  const [importPreview, setImportPreview] = useState<
    { ok: true; names: string[]; count: number } | { ok: false; kind: string; message: string } | null
  >(null)
  const [importResult, setImportResult] = useState<ChannelConfigImportResult | null>(null)
  const [confirmChannel, setConfirmChannel] = useState<{ kind: 'toggle' | 'delete'; channel: AdminChannelRecord } | null>(null)
  const [modelEditor, setModelEditor] = useState<AdminChannelModelRecord | null>(null)
  const [batchRepriceIds, setBatchRepriceIds] = useState<string[] | null>(null)
  const [batchProtocolIds, setBatchProtocolIds] = useState<string[] | null>(null)
  const [modelManagerKey, setModelManagerKey] = useState(0)
  const [failure, setFailure] = useState<{ ok: false; kind: string; message: string } | null>(null)
  const importInputRef = useRef<HTMLInputElement>(null)

  const visibleChannels = useMemo(
    () => selectVisibleChannels(ctrl.channels, keyword, status),
    [ctrl.channels, keyword, status],
  )
  const selectedChannel = useMemo(
    () => ctrl.channels.find((channel) => channel.id === selectedChannelId) ?? null,
    [ctrl.channels, selectedChannelId],
  )
  const modelCountByChannel = useMemo(() => {
    const counts = new Map<string, number>()
    for (const item of ctrl.models) {
      counts.set(item.channelId, (counts.get(item.channelId) ?? 0) + 1)
    }
    return counts
  }, [ctrl.models])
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

  useEffect(() => {
    if (ctrl.channels.length === 0) return
    if (ctrl.channels.some((channel) => channel.id === selectedChannelId)) return
    setSelectedChannelId(ctrl.channels[0]?.id ?? '')
  }, [ctrl.channels, selectedChannelId])

  const exportFile = async (ids?: string[]) => {
    setFailure(null)
    const result = await ctrl.exportChannels(ids)
    if (!result.ok) {
      setFailure(result)
      return
    }
    const stamp = new Date().toISOString().slice(0, 10)
    ctrl.downloadExport(result.blob, `channels-${stamp}.json`)
  }

  const pickImportFile = async (file: File) => {
    setFailure(null)
    setImportFile(file)
    setImportPreview(await ctrl.inspectImportFile(file))
  }

  const confirmImport = async () => {
    if (!importFile) return
    const result = await ctrl.importChannels(importFile)
    setImportFile(null)
    setImportPreview(null)
    setImportResult(result)
  }

  const afterChannelWrite = async (result: AdminActionResult) => {
    if (!result.ok) return result
    setFailure(null)
    await ctrl.reload()
    props.onChanged?.()
    return result
  }

  const runChannelConfirm = async () => {
    if (!confirmChannel) return
    const state = confirmChannel
    setConfirmChannel(null)
    if (state.kind === 'toggle') {
      await afterChannelWrite(await ctrl.toggleChannel(state.channel, !state.channel.enabled))
    } else {
      await afterChannelWrite(await ctrl.deleteChannel(state.channel.id))
      if (selectedChannelId === state.channel.id) setSelectedChannelId('')
    }
  }

  const submitChannel = async (input: ChannelWriteInput): Promise<AdminActionResult> => {
    const editing = channelForm.editing
    return afterChannelWrite(
      editing ? await ctrl.updateChannel(editing.id, input) : await ctrl.createChannel(input),
    )
  }

  const channelHealthBadge = (channelId: string) => {
    const health = ctrl.channelHealth.get(channelId)
    const rate = channelSuccessRate(health)
    const tone = healthTone(rate, health?.calls24h ?? 0)
    if (ctrl.healthError) {
      return <span className="text-caption text-muted">{t('admin.channelWorkspace.health.unavailable')}</span>
    }
    return (
      <Tag tone={tone === 'neutral' ? 'default' : tone}>
        {health && health.calls24h > 0 ? formatRate(rate) : t('admin.channelWorkspace.health.noCalls24h')}
      </Tag>
    )
  }

  const healthDetail = selectedChannel ? ctrl.channelHealth.get(selectedChannel.id) : undefined
  const detailStatusTone: TagTone = selectedChannel?.enabled ? 'success' : 'default'

  /**
   * 渲染分派表（不是视图清单）：只回答「视图键画哪个面板」；
   * 视图 id、顺序与默认视图的唯一真源是 WORKSPACES 的 channels 声明。
   */
  const paneRenderers: Record<string, () => ReactNode> = {
    channels: () => (
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-[minmax(260px,320px)_minmax(0,1fr)]">
        <aside
          aria-label={t('admin.channelWorkspace.channelsSidebarLabel')}
          className="flex min-h-80 flex-col gap-3 rounded-lg border border-line bg-surface p-3"
        >
          <div className="flex flex-col gap-2">
            <div className="flex items-center justify-between gap-2">
              <h2 className="text-heading font-semibold text-fg">{t('admin.channelWorkspace.viewChannels')}</h2>
              <span className="text-caption text-muted tabular-nums">
                {t('admin.channelWorkspace.countFiltered', {
                  visible: String(visibleChannels.length),
                  total: String(ctrl.channels.length),
                })}
              </span>
            </div>
            <Button
              variant="default"
              size="sm"
              disabled={ctrl.busy}
              onClick={() => setWizardOpen(true)}
            >
              <Plus className="size-3.5" />
              {t('admin.channelWorkspace.addChannel')}
            </Button>
            <div className="grid grid-cols-2 gap-2">
              <Button
                variant="outline"
                size="sm"
                disabled={ctrl.busy}
                onClick={() => importInputRef.current?.click()}
              >
                <Upload className="size-3.5" />
                {t('admin.channelWorkspace.importButton')}
              </Button>
              <Button
                variant="outline"
                size="sm"
                disabled={ctrl.busy || ctrl.channels.length === 0}
                title={t('admin.channelWorkspace.exportAllHint')}
                onClick={() => void exportFile()}
              >
                <Download className="size-3.5" />
                {t('admin.channelWorkspace.exportAll')}
              </Button>
            </div>
            <input
              ref={importInputRef}
              type="file"
              accept="application/json,.json"
              className="hidden"
              aria-label={t('admin.channelWorkspace.importFileLabel')}
              onChange={(event) => {
                const file = event.target.files?.[0]
                event.target.value = ''
                if (file) void pickImportFile(file)
              }}
            />
            <div className="relative">
              <Search aria-hidden="true" className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted" />
              <Input
                type="search"
                className="pl-8"
                value={keyword}
                placeholder={t('admin.channelWorkspace.searchChannelPlaceholder')}
                aria-label={t('admin.channelWorkspace.searchChannelPlaceholder')}
                onChange={(event) => setKeyword(event.target.value)}
              />
            </div>
            <Select
              aria-label={t('admin.channelWorkspace.filterChannelStatus')}
              value={status}
              options={(['all', 'enabled', 'disabled'] as const).map((value) => ({
                value,
                label: t(CHANNEL_STATUS_FILTER_KEYS[value]),
              }))}
              onValueChange={(value) => setStatus(value as ChannelStatusFilter)}
            />
          </div>

          <div className="flex max-h-[60vh] min-h-0 flex-1 flex-col gap-1 overflow-y-auto" aria-busy={ctrl.loading}>
            {ctrl.loadError ? (
              <div className="flex flex-col gap-2">
                <ResultFailureNotice result={{ ok: false, kind: 'unavailable', message: ctrl.loadError }} />
                <Button size="sm" onClick={() => void ctrl.reload()}>
                  {t('admin.channelWorkspace.reloadChannels')}
                </Button>
              </div>
            ) : null}
            {ctrl.loading ? (
              <p className="py-4 text-center text-caption text-muted">{t('admin.channelWorkspace.loading')}</p>
            ) : null}
            {!ctrl.loading && !ctrl.loadError && visibleChannels.length === 0 ? (
              <div className="flex flex-col items-center gap-2 py-6 text-center text-caption text-muted">
                <span>{t(ctrl.channels.length > 0 ? 'admin.channelWorkspace.noMatchingChannels' : 'admin.channelWorkspace.noChannels')}</span>
                {ctrl.channels.length > 0 ? (
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => {
                      setKeyword('')
                      setStatus('all')
                    }}
                  >
                    {t('admin.channelWorkspace.clearFilters')}
                  </Button>
                ) : null}
              </div>
            ) : null}
            {visibleChannels.map((channel) => (
              <button
                type="button"
                key={channel.id}
                aria-pressed={selectedChannel?.id === channel.id}
                onClick={() => setSelectedChannelId(channel.id)}
                className="flex flex-col gap-1.5 rounded-md border border-line bg-raised px-3 py-2 text-left hover:bg-surface"
              >
                <span className="flex items-center justify-between gap-2">
                  <span className="min-w-0 truncate text-ui font-medium text-fg" title={channel.name}>
                    {channel.name}
                  </span>
                </span>
                <span className="flex flex-wrap items-center gap-1.5 text-caption text-muted">
                  <span className="tabular-nums">
                    {t('admin.channelWorkspace.modelCount', { count: String(modelCountByChannel.get(channel.id) ?? 0) })}
                  </span>
                  {channelHealthBadge(channel.id)}
                  <Tag tone={channel.enabled ? 'success' : 'default'}>
                    {t(channel.enabled ? 'admin.channelWorkspace.status.enabled' : 'admin.channelWorkspace.status.disabled')}
                  </Tag>
                </span>
              </button>
            ))}
          </div>
          <div className="border-t border-line pt-2">
            <Button
              variant="ghost"
              size="sm"
              className="w-full"
              disabled={ctrl.busy || ctrl.channels.length === 0}
              onClick={() => setOrderOpen(true)}
            >
              <ListOrdered className="size-3.5" />
              {t('admin.channelWorkspace.channelOrder')}
            </Button>
          </div>
        </aside>

        <section aria-label={t('admin.channelWorkspace.channelDetailLabel')} className="min-w-0">
          {selectedChannel ? (
            <div className="flex flex-col gap-4">
              <header className="flex flex-wrap items-start justify-between gap-3 rounded-lg border border-line bg-surface p-4">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <h2 className="text-heading font-semibold text-fg">{selectedChannel.name}</h2>
                    <Tag tone={detailStatusTone}>
                      {t(selectedChannel.enabled ? 'admin.channelWorkspace.status.enabled' : 'admin.channelWorkspace.status.disabled')}
                    </Tag>
                  </div>
                  <p className="mt-1 break-all font-mono text-caption text-muted" title={selectedChannel.baseUrl}>
                    {selectedChannel.baseUrl}
                  </p>
                  <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-caption text-muted">
                    <span>{t('admin.channelWorkspace.channelCredentialNotEchoed')}</span>
                    <span>
                      {t('admin.channelWorkspace.channelMaxConcurrency', {
                        limit: selectedChannel.concurrencyLimit > 0 ? String(selectedChannel.concurrencyLimit) : t('admin.channelWorkspace.channelSystemDefault'),
                      })}
                    </span>
                    {selectedChannel.catalogProviderId ? (
                      <span>{t('admin.channelWorkspace.channelCatalogSource', { id: selectedChannel.catalogProviderId })}</span>
                    ) : null}
                    {healthDetail && healthDetail.calls24h > 0 ? (
                      <span>
                        {t('admin.channelWorkspace.health.detail24h', {
                          requests: String(healthDetail.calls24h),
                          succeeded: String(healthDetail.success24h),
                          failed: String(healthDetail.failure24h),
                        })}
                      </span>
                    ) : null}
                  </div>
                </div>
                <div className="flex flex-wrap items-center gap-1">
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={ctrl.busy}
                    onClick={() => setChannelForm({ open: true, editing: selectedChannel })}
                  >
                    <Pencil className="size-3.5" />
                    {t('admin.channelWorkspace.edit')}
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    disabled={ctrl.busy}
                    title={t('admin.channelWorkspace.duplicate')}
                    aria-label={t('admin.channelWorkspace.duplicate')}
                    onClick={() => void ctrl.duplicateChannel(selectedChannel.id).then(afterChannelWrite)}
                  >
                    <Copy className="size-3.5" />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    disabled={ctrl.busy}
                    title={t('admin.channelWorkspace.exportChannel')}
                    aria-label={t('admin.channelWorkspace.exportChannel')}
                    onClick={() => void exportFile([selectedChannel.id])}
                  >
                    <Download className="size-3.5" />
                  </Button>
                  <Button
                    variant="ghost"
                    size="sm"
                    disabled={ctrl.busy}
                    onClick={() => setConfirmChannel({ kind: 'toggle', channel: selectedChannel })}
                  >
                    <Power className="size-3.5" />
                    {t(selectedChannel.enabled ? 'admin.channelWorkspace.toggleDisable' : 'admin.channelWorkspace.toggleEnable')}
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    disabled={ctrl.busy}
                    title={t('admin.channelWorkspace.delete')}
                    aria-label={t('admin.channelWorkspace.delete')}
                    onClick={() => setConfirmChannel({ kind: 'delete', channel: selectedChannel })}
                  >
                    <Trash2 className="size-3.5" />
                  </Button>
                </div>
              </header>

              <ChannelModelManager
                key={modelManagerKey}
                ctrl={ctrl}
                channel={selectedChannel}
                onChanged={() => props.onChanged?.()}
                onBatchReprice={openBatchReprice}
                onBatchProtocol={openBatchProtocol}
              />
            </div>
          ) : (
            <div className="flex min-h-80 flex-col items-center justify-center gap-2 rounded-lg border border-line bg-surface p-6 text-center text-caption text-muted">
              <p className="text-ui text-fg">
                {t(
                  ctrl.loading
                    ? 'admin.channelWorkspace.noSelectionLoadingTitle'
                    : ctrl.loadError
                      ? 'admin.channelWorkspace.noSelectionErrorTitle'
                      : ctrl.channels.length > 0
                        ? 'admin.channelWorkspace.noSelectionFilteredTitle'
                        : 'admin.channelWorkspace.noSelectionEmptyTitle',
                )}
              </p>
              <p>
                {t(
                  ctrl.loading
                    ? 'admin.channelWorkspace.noSelectionLoadingBody'
                    : ctrl.loadError
                      ? 'admin.channelWorkspace.noSelectionErrorBody'
                      : ctrl.channels.length > 0
                        ? 'admin.channelWorkspace.noSelectionFilteredBody'
                        : 'admin.channelWorkspace.noSelectionEmptyBody',
                )}
              </p>
            </div>
          )}
        </section>
      </div>
    ),
    models: () => (
      <AllChannelModelsPanel
        ctrl={ctrl}
        onEditModel={setModelEditor}
        onBatchReprice={props.onBatchReprice}
        onBatchProtocol={props.onBatchProtocol}
        onOpenChannel={(channelId) => {
          setSelectedChannelId(channelId)
          setKeyword('')
          setStatus('all')
          setView(DEFAULT_VIEW)
        }}
      />
    ),
    'logical-models': () => <LogicalModelsPane ports={props.ports} />,
  }
  const renderPane = paneRenderers[view]
  if (renderPane === undefined) throw new Error(`admin: channels workspace view ${view} has no render dispatch`)

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Segmented<string>
          className="self-start"
          aria-label={t('admin.channelWorkspace.viewSwitchLabel')}
          value={view}
          options={VIEW_OPTIONS.map((option) => ({ value: option.key, label: t(option.labelKey) }))}
          onValueChange={setView}
        />
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            onClick={() => setModelDefaultsOpen(true)}
          >
            <SlidersHorizontal className="size-3.5" />
            {t('admin.channelWorkspace.modelDefaultsButton')}
          </Button>
          <Button
            variant="outline"
            size="sm"
            onClick={() => setModelSourceOpen(true)}
          >
            <Settings2 className="size-3.5" />
            {t('admin.channelWorkspace.modelSourceButton')}
          </Button>
        </div>
      </div>

      {failure ? <ResultFailureNotice result={failure} /> : null}
      {ctrl.healthError && view === 'models' ? (
        <Notice tone="warning">{t('admin.channelWorkspace.health.unavailable')}</Notice>
      ) : null}

      {renderPane()}

      <ChannelFormDialog
        open={channelForm.open}
        editing={channelForm.editing}
        busy={ctrl.busy}
        onClose={() => setChannelForm({ open: false, editing: null })}
        onSubmit={submitChannel}
      />
      <WorkspaceDialog
        open={wizardOpen}
        title={t('admin.channelWorkspace.wizardTitle')}
        description={t('admin.channelWorkspace.wizardDescription')}
        wide
        busy={ctrl.busy}
        onClose={() => setWizardOpen(false)}
      >
        <ProviderCatalogWizard
          ports={props.ports}
          onInstalled={() => ctrl.reload()}
          onNavigate={(to) => {
            if (to === '/admin/channels') {
              setWizardOpen(false)
              setChannelForm({ open: true, editing: null })
              return
            }
            props.onNavigate?.(to)
          }}
        />
      </WorkspaceDialog>
      {modelDefaultsOpen ? (
        <WorkspaceDialog
          open
          wide
          title={t('admin.config.model-defaults.title')}
          description={t('admin.config.model-defaults.description')}
          onClose={() => setModelDefaultsOpen(false)}
        >
          <ModelDefaultsPane ports={props.ports} />
        </WorkspaceDialog>
      ) : null}
      {modelSourceOpen ? (
        <ModelSourceDialog ports={props.ports} onClose={() => setModelSourceOpen(false)} />
      ) : null}
      <ChannelOrderDialog
        open={orderOpen}
        busy={ctrl.busy}
        target="channels"
        items={ctrl.channels.map((channel) => ({
          id: channel.id,
          name: channel.name,
          enabled: channel.enabled,
        }))}
        onClose={() => setOrderOpen(false)}
        onSave={async (ids) => afterChannelWrite(await ctrl.reorderChannels(ids))}
      />
      <ImportConfirmDialog
        file={importFile}
        preview={importPreview}
        busy={ctrl.busy}
        onCancel={() => {
          setImportFile(null)
          setImportPreview(null)
        }}
        onConfirm={() => void confirmImport()}
      />
      <ImportResultDialog result={importResult} onClose={() => setImportResult(null)} />
      <WorkspaceConfirm
        open={confirmChannel !== null}
        title={t(
          confirmChannel?.kind === 'delete'
            ? 'admin.channelWorkspace.confirmDeleteChannelTitle'
            : confirmChannel?.channel.enabled
              ? 'admin.channelWorkspace.confirmDisableChannelTitle'
              : 'admin.channelWorkspace.confirmEnableChannelTitle',
        )}
        description={t(
          confirmChannel?.kind === 'delete'
            ? 'admin.channelWorkspace.confirmDeleteChannelBody'
            : confirmChannel?.channel.enabled
              ? 'admin.channelWorkspace.confirmDisableChannelBody'
              : 'admin.channelWorkspace.confirmEnableChannelBody',
        )}
        confirmLabel={t(
          confirmChannel?.kind === 'delete'
            ? 'admin.channelWorkspace.confirmDelete'
            : confirmChannel?.channel.enabled
              ? 'admin.channelWorkspace.confirmDisable'
              : 'admin.channelWorkspace.confirmEnable',
        )}
        danger={confirmChannel?.kind === 'delete' || confirmChannel?.channel.enabled === true}
        busy={ctrl.busy}
        onCancel={() => setConfirmChannel(null)}
        onConfirm={() => void runChannelConfirm()}
      />
      <ChannelModelFormDialog
        open={modelEditor !== null}
        mode="edit"
        initial={modelEditor}
        channels={ctrl.channels}
        protocols={ctrl.protocols}
        protocolsError={ctrl.protocolError}
        onRetryProtocols={() => void ctrl.reload()}
        busy={ctrl.busy}
        onClose={() => setModelEditor(null)}
        onSubmit={async (input, id) => afterChannelWrite(await ctrl.saveChannelModel(input, id))}
        tiers={modelEditor ? ctrl.tiersByModel[modelEditor.id] : undefined}
        onLoadTiers={ctrl.loadTiers}
        onSaveTier={ctrl.savePriceTier}
        onDeleteTier={ctrl.deletePriceTier}
      />
      <BatchRepriceDialog
        open={batchRepriceIds !== null}
        models={batchRepriceModels}
        busy={ctrl.busy}
        onClose={() => setBatchRepriceIds(null)}
        onSubmit={(ids, patch) => ctrl.batchRepriceChannelModels(ids, patch)}
        onSaved={() => setModelManagerKey((current) => current + 1)}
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
        onSaved={() => setModelManagerKey((current) => current + 1)}
      />
    </div>
  )
}
