import { useT } from '@/i18n/react'
import { Copy, Pencil, Power, SlidersHorizontal, Trash2, Zap } from 'lucide-react'
import { Button } from '@/shared/ui/button'
import { Tag, type TagTone } from '@/shared/ui/tag'
import { channelModelHealthKey } from '../../model/channel-workspace'
import type {
  AdminChannelModelHealth,
  AdminChannelModelRecord,
  AdminPriceTierRecord,
} from '../../model/types'
import { CapabilityTag, CostSummaryCell, HealthCell, ModelIconBox } from './shared-cells'

export interface ModelTableActions {
  onEdit: (item: AdminChannelModelRecord) => void
  onToggle: (item: AdminChannelModelRecord, enabled: boolean) => void
  onDelete: (item: AdminChannelModelRecord) => void
  onCopy?: (item: AdminChannelModelRecord) => void
  onProbe?: (item: AdminChannelModelRecord) => void
  onTiers?: (item: AdminChannelModelRecord) => void
  onOpenChannel?: (channelId: string) => void
  onToggleSelect: (id: string, checked: boolean) => void
  onToggleSelectAll: (ids: string[], checked: boolean) => void
}

export function ModelTable(props: {
  mode: 'channel' | 'all'
  rows: AdminChannelModelRecord[]
  totalCount: number
  allPageIds: string[]
  selected: string[]
  healthByKey: Map<string, AdminChannelModelHealth>
  tiersByModel: Record<string, AdminPriceTierRecord[] | null>
  healthError: string
  loading: boolean
  busy: boolean
  pendingId: string | null
  actions: ModelTableActions
}) {
  const t = useT()
  const tx = t
  const selectedSet = new Set(props.selected)
  const allVisibleSelected = props.allPageIds.length > 0 && props.allPageIds.every((id) => selectedSet.has(id))
  const colModel = tx('admin.channelWorkspace.col.model')
  const colChannel = tx('admin.channelWorkspace.col.channel')
  const colCapability = tx('admin.channelWorkspace.col.capability')
  const colHealth = tx('admin.channelWorkspace.col.health')
  const colCost = tx('admin.channelWorkspace.col.cost')
  const colProtocol = tx('admin.channelWorkspace.col.protocol')
  const colStatus = tx('admin.channelWorkspace.col.status')
  const colActions = tx('admin.channelWorkspace.col.actions')
  const colSelectAll = tx('admin.channelWorkspace.selectAll')
  const header: string[] = [
    colSelectAll,
    colModel,
    ...(props.mode === 'all' ? [colChannel] : []),
    colCapability,
    colHealth,
    colCost,
    ...(props.mode === 'channel' ? [colProtocol] : []),
    colStatus,
    colActions,
  ]

  const statusTag = (item: AdminChannelModelRecord): { label: string; tone: TagTone } => {
    if (!item.enabled) return { label: t('admin.channelWorkspace.status.disabled'), tone: 'default' }
    if (!item.channelEnabled) return { label: t('admin.channelWorkspace.status.channelDisabled'), tone: 'warning' }
    return { label: t('admin.channelWorkspace.status.enabled'), tone: 'success' }
  }

  return (
    <div className="overflow-x-auto rounded-md border border-line bg-surface">
      <table className="w-full min-w-[1080px] border-collapse text-left text-ui text-fg">
        <thead className="border-b border-line bg-raised text-caption text-muted">
          <tr>
            {header.map((label, index) => (
              <th key={`${label}-${index}`} className="whitespace-nowrap px-3 py-2 font-medium">
                {index === 0 ? (
                  <input
                    type="checkbox"
                    checked={allVisibleSelected}
                    disabled={props.busy || props.allPageIds.length === 0}
                    aria-label={t('admin.channelWorkspace.selectAll')}
                    onChange={(event) => props.actions.onToggleSelectAll(props.allPageIds, event.target.checked)}
                  />
                ) : (
                  label
                )}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {props.rows.length === 0 ? (
            <tr>
              <td colSpan={header.length} className="px-3 py-8 text-center text-caption text-muted">
                {props.loading
                  ? t('admin.channelWorkspace.loading')
                  : props.totalCount === 0
                    ? t('admin.channelWorkspace.noModels')
                    : t('admin.channelWorkspace.noMatchingModels')}
              </td>
            </tr>
          ) : (
            props.rows.map((item) => {
              const status = statusTag(item)
              const health = props.healthByKey.get(channelModelHealthKey(item.channelId, item.modelKey))
              return (
                <tr key={item.id} className="border-b border-line-subtle last:border-b-0 hover:bg-raised">
                  <td className="px-3 py-2 align-top">
                    <input
                      type="checkbox"
                      checked={selectedSet.has(item.id)}
                      disabled={props.busy}
                      aria-label={item.displayName || item.modelKey}
                      onChange={(event) => props.actions.onToggleSelect(item.id, event.target.checked)}
                    />
                  </td>
                  <td className="min-w-56 px-3 py-2 align-top">
                    <div className="flex items-start gap-2">
                      <ModelIconBox token={item.icon} label={item.displayName || item.modelKey} />
                      <div className="min-w-0">
                        <div className="truncate font-medium" title={item.displayName || item.modelKey}>
                          {item.displayName || item.modelKey}
                        </div>
                        <div className="truncate font-mono text-caption text-muted">{item.modelKey}</div>
                        {item.channelLabel ? (
                          <div className="truncate text-caption text-muted">
                            {t('admin.channelWorkspace.model.channelLabel', { name: item.channelLabel })}
                          </div>
                        ) : null}
                        {item.providerModelKey && item.providerModelKey !== item.modelKey ? (
                          <div className="truncate font-mono text-caption text-muted">
                            {t('admin.channelWorkspace.model.upstream', { key: item.providerModelKey })}
                          </div>
                        ) : null}
                      </div>
                    </div>
                  </td>
                  {props.mode === 'all' ? (
                    <td className="min-w-36 px-3 py-2 align-top">
                      <div className="min-w-0">
                        {props.actions.onOpenChannel ? (
                          <Button
                            variant="ghost"
                            size="sm"
                            title={t('admin.channelWorkspace.model.openChannel')}
                            onClick={() => props.actions.onOpenChannel?.(item.channelId)}
                          >
                            {item.channelName || item.channelId}
                          </Button>
                        ) : (
                          <span className="truncate">{item.channelName || item.channelId}</span>
                        )}
                      </div>
                    </td>
                  ) : null}
                  <td className="px-3 py-2 align-top">
                    <CapabilityTag capability={item.capability} />
                  </td>
                  <td className="px-3 py-2 align-top">
                    <HealthCell
                      health={health}
                      loading={props.loading}
                      unavailable={Boolean(props.healthError)}
                    />
                  </td>
                  <td className="px-3 py-2 align-top">
                    <CostSummaryCell
                      item={item}
                      tiers={props.tiersByModel[item.id]}
                      loading={props.loading}
                    />
                  </td>
                  {props.mode === 'channel' ? (
                    <td className="px-3 py-2 align-top">
                      {item.protocol ? (
                        <span className="font-mono text-caption text-fg">{item.protocol}</span>
                      ) : (
                        <Tag tone="warning">{t('admin.channelWorkspace.unconfigured')}</Tag>
                      )}
                    </td>
                  ) : null}
                  <td className="px-3 py-2 align-top">
                    <Tag tone={status.tone}>{status.label}</Tag>
                  </td>
                  <td className="px-3 py-2 align-top">
                    <div className="flex flex-wrap items-center gap-1">
                      <Button variant="ghost" size="sm" disabled={props.busy} onClick={() => props.actions.onEdit(item)}>
                        <Pencil className="size-3.5" />
                        {t('admin.channelWorkspace.edit')}
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        disabled={props.busy || props.pendingId !== null}
                        onClick={() => props.actions.onToggle(item, !item.enabled)}
                      >
                        <Power className="size-3.5" />
                        {item.enabled ? t('admin.channelWorkspace.toggleDisable') : t('admin.channelWorkspace.toggleEnable')}
                      </Button>
                      {props.actions.onCopy ? (
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          disabled={props.busy}
                          title={t('admin.channelWorkspace.copyModel')}
                          aria-label={t('admin.channelWorkspace.copyModel')}
                          onClick={() => props.actions.onCopy?.(item)}
                        >
                          <Copy className="size-3.5" />
                        </Button>
                      ) : null}
                      {props.actions.onProbe ? (
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          disabled={props.busy || props.pendingId !== null}
                          title={t('admin.channelWorkspace.probe')}
                          aria-label={t('admin.channelWorkspace.probe')}
                          onClick={() => props.actions.onProbe?.(item)}
                        >
                          <Zap className="size-3.5" />
                        </Button>
                      ) : null}
                      {props.actions.onTiers ? (
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          disabled={props.busy}
                          title={t('admin.channelWorkspace.tier.title')}
                          aria-label={t('admin.channelWorkspace.tier.title')}
                          onClick={() => props.actions.onTiers?.(item)}
                        >
                          <SlidersHorizontal className="size-3.5" />
                        </Button>
                      ) : null}
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        disabled={props.busy}
                        title={t('admin.channelWorkspace.delete')}
                        aria-label={t('admin.channelWorkspace.delete')}
                        onClick={() => props.actions.onDelete(item)}
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    </div>
                  </td>
                </tr>
              )
            })
          )}
        </tbody>
      </table>
    </div>
  )
}
