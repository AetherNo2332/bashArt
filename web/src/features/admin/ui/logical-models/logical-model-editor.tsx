import { useMemo, useState } from 'react'
import type { MessageKey } from '@/i18n/generated/registry'
import { useT } from '@/i18n/react'
import { Plus, Trash2 } from 'lucide-react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Segmented } from '@/shared/ui/segmented'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Tag } from '@/shared/ui/tag'
import { Textarea } from '@/shared/ui/textarea'
import type { LogicalDefinitionResult } from '../../hooks/use-logical-models'
import { capabilitySpecFromChannelModel } from '../../model/capability-specs'
import {
  LOGICAL_CAPABILITIES,
  emptyCapabilitySpec,
  parseCapabilitySpec,
  parseJsonObject,
  type LogicalCapability,
  type LogicalModelFormDraft,
  type LogicalPriceSKUFormDraft,
} from '../../model/logical-model-form'
import { routeReasonLabelKey, splitReasonTokens } from '../../model/logical-model-labels'
import { modelIconOptions } from '../../model/icon-registry'
import type { AdminChannelModelRecord, LogicalModelDetailView } from '../../model/types'
import { ResultFailureNotice, WorkspaceConfirm, WorkspaceDialog } from '../channels/dialog'
import { DefaultOptionsEditor } from './default-options-editor'
import { CapabilityScopeEditor } from './capability-scope-editor'

type Tab = 'basic' | 'routes' | 'capability' | 'pricing'

const STEP_KEYS = {
  validate: 'admin.logicalModel.steps.validate',
  load: 'admin.logicalModel.steps.load',
  model: 'admin.logicalModel.steps.model',
  revision: 'admin.logicalModel.steps.revision',
  routes: 'admin.logicalModel.steps.routes',
  priceSkus: 'admin.logicalModel.steps.priceSkus',
  cleanup: 'admin.logicalModel.steps.cleanup',
  enable: 'admin.logicalModel.steps.enable',
  enabled: 'admin.logicalModel.steps.enabled',
} satisfies Record<string, MessageKey>

const CAPABILITY_LABEL_KEYS: Record<LogicalCapability, MessageKey> = {
  text: 'admin.channelWorkspace.capability.text',
  image: 'admin.channelWorkspace.capability.image',
  video: 'admin.channelWorkspace.capability.video',
  audio: 'admin.channelWorkspace.capability.audio',
}

const PRICE_INPUT_LABEL_KEYS: Record<string, MessageKey> = {
  unit: 'admin.channelWorkspace.modelForm.priceInput.unit',
  input: 'admin.channelWorkspace.modelForm.priceInput.input',
  output: 'admin.channelWorkspace.modelForm.priceInput.output',
  cached: 'admin.channelWorkspace.modelForm.priceInput.cached',
  cacheWrite: 'admin.channelWorkspace.modelForm.priceInput.cacheWrite',
} as const

const SKU_PRICE_INPUT_LABEL_KEYS: Record<string, MessageKey> = {
  unit: 'admin.channelWorkspace.modelForm.priceInput.unit',
  input: 'admin.channelWorkspace.modelForm.priceInput.input',
  output: 'admin.channelWorkspace.modelForm.priceInput.output',
  cached: 'admin.channelWorkspace.modelForm.priceInput.cached',
} as const

function numberValue(raw: string, fallback = 0): number {
  if (!/^\d+$/.test(raw)) return fallback
  const value = Number(raw)
  return Number.isSafeInteger(value) ? value : fallback
}

export function LogicalModelEditor(props: {
  id: string | null
  initial: LogicalModelFormDraft
  channelModels: AdminChannelModelRecord[]
  /** 既有线路的后端事实（冲突 / 原因）；新建线路无事实，不得伪造。 */
  routeFacts: LogicalModelDetailView['routes']
  busy: boolean
  onClose: () => void
  onSubmit: (draft: LogicalModelFormDraft) => Promise<LogicalDefinitionResult>
}) {
  const t = useT()
  const [draft, setDraft] = useState(props.initial)
  const [tab, setTab] = useState<Tab>('basic')
  const [dirty, setDirty] = useState(false)
  const [discard, setDiscard] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [result, setResult] = useState<LogicalDefinitionResult | null>(null)

  const spec = useMemo(() => parseCapabilitySpec(draft.capabilitySpecJson), [draft.capabilitySpecJson])
  const parsedDefaults = useMemo(() => parseJsonObject(draft.defaultOptionsJson), [draft.defaultOptionsJson])

  /** 渠道模型来源规格：按当前类型过滤；解析失败的来源不进入合并（不在此处伪造范围）。 */
  const sourceSpecs = useMemo(() => {
    const candidates = props.channelModels.filter((model) => model.capability === draft.capability)
    return candidates.flatMap((model) => {
      const source = capabilitySpecFromChannelModel(model)
      return source.spec ? [source.spec] : []
    })
  }, [props.channelModels, draft.capability])

  const candidates = props.channelModels.filter((model) => model.capability === draft.capability)
  const selectedChannelModelIds = useMemo(
    () => new Set(draft.routes.map((route) => route.channelModelId)),
    [draft.routes],
  )
  const update = (patch: Partial<LogicalModelFormDraft>) => { setDraft((current) => ({ ...current, ...patch })); setDirty(true); setResult(null) }
  const requestClose = () => { if (props.busy || submitting) return; if (dirty) setDiscard(true); else props.onClose() }
  const setCapability = (capability: string) => {
    if (capability === draft.capability) return
    update({ capability, routes: [], priceSkus: [], capabilitySpecJson: JSON.stringify(emptyCapabilitySpec(capability), null, 2), defaultOptionsJson: '{}' })
    setTab('capability')
  }
  const applySpec = (next: NonNullable<typeof spec>) => {
    update({ capabilitySpecJson: JSON.stringify(next, null, 2) })
  }
  const applyDefaults = (next: Record<string, unknown>) => {
    update({ defaultOptionsJson: JSON.stringify(next) })
  }
  const addRoute = (channelModelId: string) => {
    if (!channelModelId || selectedChannelModelIds.has(channelModelId)) return
    update({ routes: [...draft.routes, { logicalModelRevisionId: '', channelModelId, enabled: true, priority: draft.routes.length, weight: 1 }] })
  }
  const addSku = () => update({ priceSkus: [...draft.priceSkus, {
    logicalModelRevisionId: '', code: `sku-${draft.priceSkus.length + 1}`, name: '', selectorKey: '', selectorJson: '{}',
    billingMode: draft.billingMode, unitPriceMicrocredits: 0, inputTokenPriceMicrocredits: 0,
    outputTokenPriceMicrocredits: 0, cachedTokenPriceMicrocredits: 0, priority: draft.priceSkus.length, enabled: true,
  }] })
  const patchSku = (index: number, patch: Partial<LogicalPriceSKUFormDraft>) => update({ priceSkus: draft.priceSkus.map((sku, i) => i === index ? { ...sku, ...patch } : sku) })
  const submit = async () => {
    setSubmitting(true); setResult(await props.onSubmit(draft)); setSubmitting(false)
  }
  const stepLabel = (step: string): string => {
    const direct = STEP_KEYS[step as keyof typeof STEP_KEYS]
    if (direct) return t(direct)
    if (step.startsWith('route.') || step.startsWith('deleteRoute.')) return t(STEP_KEYS.routes)
    if (step.startsWith('sku.') || step.startsWith('deleteSku.')) return t(STEP_KEYS.priceSkus)
    return step
  }
  const routeOptions = candidates.map((model) => {
    const unavailable = !(model.enabled && model.channelEnabled)
    return {
      value: model.id,
      label: `${model.channelName} / ${model.displayName || model.modelKey}${unavailable || selectedChannelModelIds.has(model.id) ? ` (${t('admin.channelWorkspace.status.disabled')})` : ''}`,
      disabled: unavailable || selectedChannelModelIds.has(model.id),
    }
  })

  return <WorkspaceDialog open title={t(props.id ? 'admin.logicalModel.edit' : 'admin.logicalModel.create')} wide busy={props.busy || submitting} onClose={requestClose}
    footer={<><Button variant="outline" onClick={requestClose}>{t('admin.common.cancel')}</Button><Button onClick={() => void submit()} disabled={props.busy || submitting}>{t('admin.common.save')}</Button></>}>
    <div className="flex flex-col gap-3">
      <Segmented<Tab> value={tab} onValueChange={setTab} options={[
        { value: 'basic', label: t('admin.logicalModel.tabs.basic') }, { value: 'routes', label: t('admin.logicalModel.tabs.routes') },
        { value: 'capability', label: t('admin.logicalModel.tabs.capability') }, { value: 'pricing', label: t('admin.logicalModel.tabs.pricing') },
      ]} />
      {result && !result.ok ? <div className="flex flex-col gap-1"><ResultFailureNotice result={result} /><Notice tone="warning">{t('admin.logicalModel.partial', { step: stepLabel(result.failedStep), completed: result.completed.map(stepLabel).join(', ') })}</Notice></div> : null}
      {tab === 'basic' ? <div className="grid gap-3 md:grid-cols-2">
        <Field label={t('admin.logicalModel.fields.name')}><Input value={draft.name} onChange={(e) => update({ name: e.target.value })} /></Field>
        <Field label={t('admin.logicalModel.fields.code')}><Input value={draft.code} disabled={props.id !== null} onChange={(e) => update({ code: e.target.value })} /></Field>
        <Field label={t('admin.logicalModel.fields.icon')}><Select value={draft.icon} options={[{ value: '', label: t('admin.logicalModel.iconDefault') }, ...modelIconOptions()]} onValueChange={(icon) => update({ icon })} /></Field>
        <Field label={t('admin.logicalModel.fields.capability')}><Select value={draft.capability} options={LOGICAL_CAPABILITIES.map((value) => ({ value, label: t(CAPABILITY_LABEL_KEYS[value]) }))} onValueChange={setCapability} /></Field>
        <Field label={t('admin.logicalModel.fields.description')} wide><Textarea value={draft.description} onChange={(e) => update({ description: e.target.value })} /></Field>
        <Field label={t('admin.logicalModel.fields.sortOrder')}><Input type="number" min={0} value={String(draft.sortOrder)} onChange={(e) => update({ sortOrder: numberValue(e.target.value) })} /></Field>
        <Field label={t('admin.logicalModel.fields.enabled')}><Switch checked={draft.enabled} onCheckedChange={(enabled) => update({ enabled })} aria-label={t('admin.logicalModel.fields.enabled')} /></Field>
        <Notice>{t('admin.logicalModel.capabilityResetHint')}</Notice>
      </div> : null}
      {tab === 'routes' ? <div className="flex flex-col gap-3">
        <div className="flex items-center gap-2"><Select value="" options={routeOptions} onValueChange={addRoute} aria-label={t('admin.logicalModel.addRoute')} /><span className="text-caption text-muted">{t('admin.logicalModel.addRoute')}</span></div>
        {draft.routes.map((route, index) => {
          const model = candidates.find((item) => item.id === route.channelModelId)
          const fact = route.id ? props.routeFacts.find((item) => item.id === route.id) : undefined
          const reasons = fact ? splitReasonTokens(fact.reason) : []
          return <div key={`${route.channelModelId}-${index}`} className="grid gap-2 rounded-md border border-line p-3 md:grid-cols-[minmax(0,1fr)_80px_80px_auto_auto]">
            <div className="min-w-0">
              <div className="flex items-center gap-2">
                <div className="truncate font-medium">{model?.displayName || model?.modelKey || route.channelModelId}</div>
                {fact?.capabilityConflict === true ? <Tag tone="warning">{t('admin.logicalModel.routeConflict')}</Tag> : null}
              </div>
              <div className="truncate text-caption text-muted">{model?.channelName} / {model?.modelKey}</div>
              {model && (!model.enabled || !model.channelEnabled) ? <div className="text-caption text-warning">{t('admin.logicalModel.routeUnavailable')}</div> : null}
              {reasons.map((token) => {
                const reasonKey = routeReasonLabelKey(token)
                return <div key={token} className="text-caption text-warning">{reasonKey ? t(reasonKey) : token}</div>
              })}
            </div>
            <Input aria-label={t('admin.logicalModel.priority')} type="number" min={0} value={String(route.priority)} onChange={(e) => update({ routes: draft.routes.map((item, i) => i === index ? { ...item, priority: numberValue(e.target.value) } : item) })} />
            <Input aria-label={t('admin.logicalModel.weight')} type="number" min={1} value={String(route.weight)} onChange={(e) => update({ routes: draft.routes.map((item, i) => i === index ? { ...item, weight: numberValue(e.target.value, 1) } : item) })} />
            <Switch checked={route.enabled} onCheckedChange={(enabled) => update({ routes: draft.routes.map((item, i) => i === index ? { ...item, enabled } : item) })} aria-label={t('admin.logicalModel.routeEnabled')} />
            <Button variant="ghost" size="icon-sm" aria-label={t('admin.common.delete')} onClick={() => update({ routes: draft.routes.filter((_, i) => i !== index) })}><Trash2 className="size-4" /></Button>
          </div>
        })}
      </div> : null}
      {tab === 'capability' ? <div className="flex flex-col gap-3">
        {spec === null ? (
          <>
            <Notice tone="warning">{t('admin.logicalModel.scope.invalidJson')}</Notice>
            <Field label={t('admin.logicalModel.scope.title')}><Textarea className="min-h-28 font-mono" value={draft.capabilitySpecJson} onChange={(e) => update({ capabilitySpecJson: e.target.value })} /></Field>
          </>
        ) : (
          <CapabilityScopeEditor capability={draft.capability} sourceSpecs={sourceSpecs} value={spec} onChange={applySpec} />
        )}
        {spec === null ? (
          <Field label={t('admin.logicalModel.defaultOptions.title')}><Textarea className="min-h-28 font-mono" value={draft.defaultOptionsJson} onChange={(e) => update({ defaultOptionsJson: e.target.value })} /></Field>
        ) : (
          <DefaultOptionsEditor spec={spec} defaults={parsedDefaults ?? {}} onChange={applyDefaults} />
        )}
      </div> : null}
      {tab === 'pricing' ? <div className="flex flex-col gap-4">
        <div className="grid gap-3 md:grid-cols-2">
          <Field label={t('admin.logicalModel.pricePolicy')}><Input value={draft.pricePolicy} onChange={(e) => update({ pricePolicy: e.target.value })} /></Field>
          <Field label={t('admin.logicalModel.billingMode')}><Input value={draft.billingMode} onChange={(e) => update({ billingMode: e.target.value })} /></Field>
          {(Object.keys(PRICE_INPUT_LABEL_KEYS) as Array<keyof typeof PRICE_INPUT_LABEL_KEYS>).map((label) => {
            const field = { unit: 'unitPriceMicrocredits', input: 'inputTokenPriceMicrocredits', output: 'outputTokenPriceMicrocredits', cached: 'cachedTokenPriceMicrocredits', cacheWrite: 'cacheWriteTokenPriceMicrocredits' }[label] as keyof LogicalModelFormDraft
            return <Field key={label} label={t(PRICE_INPUT_LABEL_KEYS[label]!)}><Input type="number" min={0} value={String(draft[field] ?? 0)} onChange={(e) => update({ [field]: numberValue(e.target.value) })} /></Field>
          })}
        </div>
        <div className="flex items-center justify-between"><h3 className="font-medium">{t('admin.logicalModel.skus')}</h3><Button size="sm" variant="outline" onClick={addSku}><Plus className="size-3.5" />{t('admin.logicalModel.addSku')}</Button></div>
        {draft.priceSkus.map((sku, index) => <div key={`${sku.id ?? 'new'}-${index}`} className="grid gap-2 rounded-md border border-line p-3 md:grid-cols-2">
          {([['code', 'admin.logicalModel.skuCode'], ['name', 'admin.logicalModel.skuName'], ['selectorKey', 'admin.logicalModel.selectorKey']] as const).map(([field, label]) => <Field key={field} label={t(label)}><Input value={sku[field]} onChange={(e) => patchSku(index, { [field]: e.target.value })} /></Field>)}
          <Field label={t('admin.logicalModel.selector')}><Textarea value={sku.selectorJson} onChange={(e) => patchSku(index, { selectorJson: e.target.value })} /></Field>
          <Field label={t('admin.logicalModel.billingMode')}><Input value={sku.billingMode} onChange={(e) => patchSku(index, { billingMode: e.target.value })} /></Field>
          {(Object.keys(SKU_PRICE_INPUT_LABEL_KEYS) as Array<keyof typeof SKU_PRICE_INPUT_LABEL_KEYS>).map((label) => {
            const field = { unit: 'unitPriceMicrocredits', input: 'inputTokenPriceMicrocredits', output: 'outputTokenPriceMicrocredits', cached: 'cachedTokenPriceMicrocredits' }[label] as keyof LogicalPriceSKUFormDraft
            return <Field key={label} label={t(SKU_PRICE_INPUT_LABEL_KEYS[label]!)}><Input type="number" min={0} value={String(sku[field])} onChange={(e) => patchSku(index, { [field]: numberValue(e.target.value) })} /></Field>
          })}
          <Field label={t('admin.logicalModel.priority')}><Input type="number" min={0} value={String(sku.priority)} onChange={(e) => patchSku(index, { priority: numberValue(e.target.value) })} /></Field>
          <div className="flex items-center gap-2"><Switch checked={sku.enabled} onCheckedChange={(enabled) => patchSku(index, { enabled })} aria-label={t('admin.logicalModel.skuEnabled')} /><Button variant="ghost" size="icon-sm" aria-label={t('admin.common.delete')} onClick={() => update({ priceSkus: draft.priceSkus.filter((_, i) => i !== index) })}><Trash2 className="size-4" /></Button></div>
        </div>)}
      </div> : null}
    </div>
    <WorkspaceConfirm open={discard} title={t('admin.logicalModel.discardTitle')} description={t('admin.logicalModel.discardBody')} confirmLabel={t('admin.logicalModel.discard')} danger onCancel={() => setDiscard(false)} onConfirm={props.onClose} />
  </WorkspaceDialog>
}

function Field(props: { label: string; wide?: boolean; children: React.ReactNode }) {
  return <label className={`flex flex-col gap-1 text-caption text-muted ${props.wide ? 'md:col-span-2' : ''}`}><span>{props.label}</span>{props.children}</label>
}
