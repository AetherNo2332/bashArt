import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import { Plus, Trash2 } from 'lucide-react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { tierSpecLabel } from '../../model/channel-workspace'
import type { AdminActionResult } from '../../model/ports'
import type {
  AdminChannelModelRecord,
  AdminPriceTierRecord,
} from '../../model/types'
import { ResultFailureNotice, WorkspaceDialog } from './dialog'

interface TierDraft {
  id: string
  selector: string
  resolution: string
  videoSeconds: string
  unitPrice: string
  inputPrice: string
  outputPrice: string
  enabled: boolean
  priceConfigured: boolean
}

function draftFrom(tier: AdminPriceTierRecord | null, modelId: string): TierDraft {
  return {
    id: tier?.id ?? '',
    selector: tier?.selector ?? '',
    resolution: tier?.resolution ?? '',
    videoSeconds: String(tier?.videoSeconds ?? 0),
    unitPrice: String(tier?.unitPriceMicrocredits ?? 0),
    inputPrice: String(tier?.inputTokenPriceMicrocredits ?? 0),
    outputPrice: String(tier?.outputTokenPriceMicrocredits ?? 0),
    enabled: tier?.enabled ?? true,
    priceConfigured: tier?.priceConfigured ?? false,
  }
}

function toRecord(draft: TierDraft, model: AdminChannelModelRecord, base: AdminPriceTierRecord | null): AdminPriceTierRecord {
  return {
    ...(base ?? {
      id: '',
      channelModelId: model.id,
      providerModelKey: model.providerModelKey,
      billingMode: model.billingMode,
      cachedTokenPriceMicrocredits: 0,
      cacheWriteTokenPriceMicrocredits: 0,
      tokenPriceRulesEnabled: false,
      tokenPriceRules: '',
      priceVersion: 0,
    }),
    id: draft.id,
    channelModelId: model.id,
    selector: draft.selector.trim(),
    resolution: draft.resolution.trim(),
    videoSeconds: Number(draft.videoSeconds) || 0,
    unitPriceMicrocredits: Number(draft.unitPrice) || 0,
    inputTokenPriceMicrocredits: Number(draft.inputPrice) || 0,
    outputTokenPriceMicrocredits: Number(draft.outputPrice) || 0,
    enabled: draft.enabled,
    priceConfigured: draft.priceConfigured,
  }
}

/** 规格价格档管理：按模型读取、保存与删除；失败返回分类化原因。 */
export function PriceTierDialog(props: {
  open: boolean
  model: AdminChannelModelRecord | null
  tiers: AdminPriceTierRecord[]
  loading: boolean
  unavailable?: boolean
  busy: boolean
  onClose: () => void
  onSave: (tier: AdminPriceTierRecord) => Promise<AdminActionResult>
  onDelete: (id: string) => Promise<AdminActionResult>
}) {
  const t = useT()
  const [draft, setDraft] = useState<TierDraft | null>(null)
  const [errorKey, setErrorKey] = useState<string | null>(null)
  const [failure, setFailure] = useState<{ ok: false; kind: string; message: string } | null>(null)

  useEffect(() => {
    if (!props.open) return
    setDraft(null)
    setErrorKey(null)
    setFailure(null)
  }, [props.open, props.model])

  const patch = <K extends keyof TierDraft>(key: K, value: TierDraft[K]) =>
    setDraft((current) => (current ? { ...current, [key]: value } : current))

  const save = async () => {
    if (!props.model || !draft) return
    setErrorKey(null)
    setFailure(null)
    if (draft.selector.trim()) {
      try {
        const parsed: unknown = JSON.parse(draft.selector)
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
          setErrorKey('admin.channelWorkspace.tier.selectorInvalid')
          return
        }
      } catch {
        setErrorKey('admin.channelWorkspace.tier.selectorInvalid')
        return
      }
    }
    const base = props.tiers.find((tier) => tier.id === draft.id) ?? null
    const result = await props.onSave(toRecord(draft, props.model, base))
    if (result.ok) {
      setDraft(null)
      return
    }
    setFailure(result)
  }

  const remove = async (id: string) => {
    setFailure(null)
    const result = await props.onDelete(id)
    if (!result.ok) setFailure(result)
  }

  return (
    <WorkspaceDialog
      open={props.open}
      title={t('admin.channelWorkspace.tier.title')}
      description={props.model ? t('admin.channelWorkspace.tier.description', { name: props.model.displayName || props.model.modelKey }) : undefined}
      wide
      busy={props.busy}
      onClose={props.onClose}
      footer={
        <>
          <Button variant="ghost" size="sm" disabled={props.busy} onClick={props.onClose}>
            {t('admin.common.close')}
          </Button>
          <Button
            variant="default"
            size="sm"
            disabled={props.busy || !draft}
            onClick={() => void save()}
          >
            {t('admin.common.save')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        {errorKey ? <Notice tone="danger">{t(errorKey as 'admin.channelWorkspace.tier.selectorInvalid')}</Notice> : null}
        {failure ? <ResultFailureNotice result={failure} /> : null}
        {props.loading ? (
          <p className="text-caption text-muted">{t('admin.channelWorkspace.loading')}</p>
        ) : null}
        {props.unavailable ? (
          <p className="text-caption text-muted">{t('admin.channelWorkspace.tier.unavailable')}</p>
        ) : null}
        <div className="flex flex-col gap-2">
          {props.tiers.map((tier) => (
            <div
              key={tier.id}
              className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-line bg-surface px-3 py-2"
            >
              <div className="min-w-0 flex-1 text-caption text-fg">
                <span className="font-medium">{tierSpecLabel(tier) || t('admin.channelWorkspace.cost.defaultSpec')}</span>
                <span className="ml-2 text-muted">
                  {t('admin.channelWorkspace.tier.version', { version: String(tier.priceVersion) })}
                </span>
              </div>
              <div className="flex gap-2">
                <Button
                  size="sm"
                  disabled={props.busy}
                  onClick={() => {
                    setDraft(draftFrom(tier, props.model?.id ?? ''))
                    setFailure(null)
                  }}
                >
                  {t('admin.channelWorkspace.edit')}
                </Button>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  disabled={props.busy}
                  aria-label={t('admin.channelWorkspace.tier.delete')}
                  onClick={() => void remove(tier.id)}
                >
                  <Trash2 className="size-4" />
                </Button>
              </div>
            </div>
          ))}
          {!props.loading && props.tiers.length === 0 ? (
            <p className="text-caption text-muted">{t('admin.channelWorkspace.tier.empty')}</p>
          ) : null}
        </div>
        {props.model ? (
          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line pt-3">
            <Button
              size="sm"
              disabled={props.busy}
              onClick={() => {
                setDraft(draftFrom(null, props.model?.id ?? ''))
                setFailure(null)
              }}
            >
              <Plus className="size-4" />
              {t('admin.channelWorkspace.tier.add')}
            </Button>
          </div>
        ) : null}
        {draft ? (
          <div className="flex flex-col gap-3 rounded-md border border-line bg-surface p-3">
            <label className="flex flex-col gap-1">
              <span className="text-caption text-muted">{t('admin.channelWorkspace.tier.selector')}</span>
              <Input
                value={draft.selector}
                placeholder={t('admin.channelWorkspace.tier.selectorPlaceholder')}
                onChange={(event) => patch('selector', event.target.value)}
              />
            </label>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <label className="flex flex-col gap-1">
                <span className="text-caption text-muted">{t('admin.channelWorkspace.tier.resolution')}</span>
                <Input value={draft.resolution} onChange={(event) => patch('resolution', event.target.value)} />
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-caption text-muted">{t('admin.channelWorkspace.tier.videoSeconds')}</span>
                <Input
                  type="number"
                  min={0}
                  value={draft.videoSeconds}
                  onChange={(event) => patch('videoSeconds', event.target.value)}
                />
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.unitPrice')}</span>
                <Input
                  type="number"
                  min={0}
                  value={draft.unitPrice}
                  onChange={(event) => patch('unitPrice', event.target.value)}
                />
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.inputPrice')}</span>
                <Input
                  type="number"
                  min={0}
                  value={draft.inputPrice}
                  onChange={(event) => patch('inputPrice', event.target.value)}
                />
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.outputPrice')}</span>
                <Input
                  type="number"
                  min={0}
                  value={draft.outputPrice}
                  onChange={(event) => patch('outputPrice', event.target.value)}
                />
              </label>
            </div>
            <div className="flex flex-wrap gap-4">
              <label className="flex items-center gap-2">
                <input
                  type="checkbox"
                  checked={draft.enabled}
                  onChange={(event) => patch('enabled', event.target.checked)}
                />
                <span className="text-ui text-fg">{t('admin.channelWorkspace.form.enabled')}</span>
              </label>
              <label className="flex items-center gap-2">
                <input
                  type="checkbox"
                  checked={draft.priceConfigured}
                  onChange={(event) => patch('priceConfigured', event.target.checked)}
                />
                <span className="text-ui text-fg">{t('admin.channelWorkspace.tier.priceConfigured')}</span>
              </label>
            </div>
          </div>
        ) : null}
      </div>
    </WorkspaceDialog>
  )
}
