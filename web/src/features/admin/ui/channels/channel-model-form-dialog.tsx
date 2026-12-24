import { useEffect, useMemo, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useLocale, useT } from '@/i18n/react'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Segmented } from '@/shared/ui/segmented'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Tag, type TagTone } from '@/shared/ui/tag'
import { Textarea } from '@/shared/ui/textarea'
import type { ProtocolMetadataDTO } from '@/capabilities/protocol'
import {
  BILLING_MODES,
  billingModeLabelKey,
  formatCreditAmount,
  tierPriceLines,
  tierSpecLabel,
} from '../../model/channel-pricing'
import {
  MAX_CHANNEL_LABEL_LENGTH,
  MAX_DESCRIPTION_LENGTH,
  MAX_MODEL_TAGS,
  MAX_MODEL_TAG_LENGTH,
  MODEL_CAPABILITIES,
  MODEL_TAG_COLORS,
  capabilityOperationCandidates,
  capabilitySpecCompatibility,
  capabilitySpecJson,
  capabilitySpecTemplate,
  channelModelCopyDraft,
  channelModelDraftFromRecord,
  channelModelFormErrorKey,
  channelModelPayloadFromDraft,
  channelModelSubmitId,
  isModelCapability,
  isModelTagColor,
  modelTagsError,
  modelTagsWithColor,
  modelTagsWithTag,
  modelTagsWithoutIndex,
  newChannelModelDraft,
  parseCapabilitySpecJson,
  type CapabilitySpecErrorReason,
  type CapabilitySpecOptionConstraint,
  type CapabilitySpecValue,
  type ChannelModelFormDraft,
  type ChannelModelFormError,
  type ChannelModelFormField,
  type ModelCapability,
  type ModelTagColor,
  type ModelTagDraft,
  type ModelTagErrorReason,
} from '../../model/channel-model-form'
import {
  newPriceTierDraft,
  priceTierDraftFromRecord,
  priceTierErrorKey,
  priceTierFromDraft,
  type PriceTierDraft,
  type PriceTierFormError,
} from '../../model/price-tier-form'
import type { AdminActionResult } from '../../model/ports'
import type {
  AdminChannelModelRecord,
  AdminChannelRecord,
  AdminPriceTierRecord,
  ChannelModelWriteInput,
} from '../../model/types'
import { ResultFailureNotice, WorkspaceConfirm, WorkspaceDialog } from './dialog'
import { ProtocolPicker } from './protocol-picker'
import { TierFormFields } from './tier-form-fields'

type EditorTab = 'basic' | 'capability' | 'pricing'

const CAPABILITY_LABEL_KEYS: Record<ModelCapability, MessageKey> = {
  text: 'admin.channelWorkspace.capability.text',
  image: 'admin.channelWorkspace.capability.image',
  video: 'admin.channelWorkspace.capability.video',
  audio: 'admin.channelWorkspace.capability.audio',
}

const TAG_COLOR_KEYS: Record<ModelTagColor, MessageKey> = {
  purple: 'admin.channelWorkspace.modelForm.tagColor.purple',
  blue: 'admin.channelWorkspace.modelForm.tagColor.blue',
  green: 'admin.channelWorkspace.modelForm.tagColor.green',
  gold: 'admin.channelWorkspace.modelForm.tagColor.gold',
  orange: 'admin.channelWorkspace.modelForm.tagColor.orange',
  pink: 'admin.channelWorkspace.modelForm.tagColor.pink',
}

const TAG_TONES: Record<ModelTagColor, TagTone> = {
  purple: 'info',
  blue: 'info',
  green: 'success',
  gold: 'warning',
  orange: 'warning',
  pink: 'default',
}

const TAG_ERROR_KEYS: Record<ModelTagErrorReason, MessageKey> = {
  too_many: 'admin.channelWorkspace.modelForm.error.tagTooMany',
  text_empty: 'admin.channelWorkspace.modelForm.error.tagTextEmpty',
  text_too_long: 'admin.channelWorkspace.modelForm.error.tagTextTooLong',
  duplicate: 'admin.channelWorkspace.modelForm.error.tagDuplicate',
  color_invalid: 'admin.channelWorkspace.modelForm.error.tagColorInvalid',
}

const SPEC_ERROR_KEYS: Record<CapabilitySpecErrorReason, MessageKey> = {
  invalid_json: 'admin.channelWorkspace.modelForm.error.capabilityConfigInvalidJson',
  invalid_shape: 'admin.channelWorkspace.modelForm.error.capabilityConfigInvalidShape',
  invalid_field: 'admin.channelWorkspace.modelForm.error.capabilityConfigInvalidField',
}

const TAB_OF_FIELD: Record<ChannelModelFormField, EditorTab> = {
  channelId: 'basic',
  modelKey: 'basic',
  displayName: 'basic',
  channelLabel: 'basic',
  description: 'basic',
  sortOrder: 'basic',
  tags: 'basic',
  capability: 'capability',
  protocol: 'capability',
  billingMode: 'capability',
  capabilityConfigJson: 'capability',
  unitPrice: 'pricing',
  inputPrice: 'pricing',
  outputPrice: 'pricing',
  cachedPrice: 'pricing',
  cacheWritePrice: 'pricing',
}

const PRICE_INPUT_SPECS: ReadonlyArray<{
  field: 'unitPrice' | 'inputPrice' | 'outputPrice' | 'cachedPrice' | 'cacheWritePrice'
  labelKey: MessageKey
}> = [
  { field: 'unitPrice', labelKey: 'admin.channelWorkspace.modelForm.priceInput.unit' },
  { field: 'inputPrice', labelKey: 'admin.channelWorkspace.modelForm.priceInput.input' },
  { field: 'outputPrice', labelKey: 'admin.channelWorkspace.modelForm.priceInput.output' },
  { field: 'cachedPrice', labelKey: 'admin.channelWorkspace.modelForm.priceInput.cached' },
  { field: 'cacheWritePrice', labelKey: 'admin.channelWorkspace.modelForm.priceInput.cacheWrite' },
]

function parseNonNegativeInteger(raw: string): number | null {
  const text = raw.trim()
  if (!/^\d+$/.test(text)) return null
  const value = Number(text)
  return Number.isSafeInteger(value) ? value : null
}

function parseFiniteDecimal(raw: string): number | null {
  const text = raw.trim()
  if (!/^-?\d+(?:\.\d+)?$/.test(text)) return null
  const value = Number(text)
  return Number.isFinite(value) ? value : null
}

/**
 * 渠道模型富编辑器（新建 / 编辑 / 复制，纯展示 + 回调，无 IO）。
 *
 * 三段式分区：基础信息 / 能力与协议（含能力规格结构化编辑，JSON 为真源）/ 定价（五项积分价、
 * 参考视频计费、内嵌定价档列表，复用 pricing 纯逻辑与 TierFormFields）。
 * 提交走注入的 onSubmit；校验失败不关闭弹窗，后端失败保留分类化原因、不假成功。
 */
export function ChannelModelFormDialog(props: {
  open: boolean
  mode: 'create' | 'edit' | 'copy'
  initial: AdminChannelModelRecord | null
  channels: AdminChannelRecord[]
  protocols: ProtocolMetadataDTO[]
  protocolsError?: string
  onRetryProtocols?: () => void
  busy: boolean
  onClose: () => void
  onSubmit: (input: ChannelModelWriteInput, id?: string) => Promise<AdminActionResult>
  /** 内嵌定价档：undefined = 加载中，null = 读取失败不可用，数组 = 已加载。 */
  tiers?: AdminPriceTierRecord[] | null
  onLoadTiers?: (channelModelId: string) => Promise<void> | void
  onSaveTier?: (tier: AdminPriceTierRecord) => Promise<AdminActionResult>
  onDeleteTier?: (id: string) => Promise<AdminActionResult>
}) {
  const t = useT()
  const [draft, setDraft] = useState<ChannelModelFormDraft>(() => newChannelModelDraft(''))
  const [tab, setTab] = useState<EditorTab>('basic')
  const [formErrors, setFormErrors] = useState<ChannelModelFormError[]>([])
  const [failure, setFailure] = useState<{ ok: false; kind: string; message: string } | null>(null)

  useEffect(() => {
    if (!props.open) return
    const defaultChannel = props.initial?.channelId || props.channels[0]?.id || ''
    const next =
      props.mode === 'edit' && props.initial
        ? channelModelDraftFromRecord(props.initial)
        : props.mode === 'copy' && props.initial
          ? channelModelCopyDraft(props.initial)
          : newChannelModelDraft(defaultChannel)
    setDraft(next)
    setTab('basic')
    setFormErrors([])
    setFailure(null)
  }, [props.open, props.mode, props.initial, props.channels])

  const modelId = props.mode === 'edit' ? props.initial?.id ?? '' : ''
  useEffect(() => {
    if (!props.open || modelId === '' || !props.onLoadTiers) return
    void props.onLoadTiers(modelId)
  }, [props.open, modelId, props.onLoadTiers])

  const patch = <K extends keyof ChannelModelFormDraft>(key: K, value: ChannelModelFormDraft[K]) => {
    setDraft((current) => ({ ...current, [key]: value }))
  }

  const errorOf = (field: ChannelModelFormField): ChannelModelFormError | undefined =>
    formErrors.find((error) => error.field === field)

  const capabilityOptions = useMemo(() => {
    const options: Array<{ value: string; label: string }> = MODEL_CAPABILITIES.map((capability) => ({
      value: capability,
      label: t(CAPABILITY_LABEL_KEYS[capability]),
    }))
    if (draft.capability && !isModelCapability(draft.capability)) {
      options.push({ value: draft.capability, label: draft.capability })
    }
    return options
  }, [draft.capability, t])

  const billingOptions = useMemo(
    () => BILLING_MODES.map((mode) => ({ value: mode, label: t(billingModeLabelKey(mode)) })),
    [t],
  )

  const changeCapability = (nextCapability: string) => {
    setDraft((current) => {
      const currentProtocol = props.protocols.find((item) => item.id === current.protocol)
      const keepProtocol =
        currentProtocol !== undefined &&
        currentProtocol.enabled &&
        currentProtocol.categories.includes(nextCapability)
      const fallbackProtocol = props.protocols.find(
        (item) => item.enabled && item.categories.includes(nextCapability),
      )?.id
      return {
        ...current,
        capability: nextCapability,
        protocol: keepProtocol ? current.protocol : fallbackProtocol ?? current.protocol,
        referenceVideoBilling: nextCapability === 'video' ? current.referenceVideoBilling : false,
      }
    })
  }

  const save = async () => {
    setFailure(null)
    const result = channelModelPayloadFromDraft(draft, { protocols: props.protocols })
    if (!result.ok) {
      setFormErrors(result.errors)
      const first = result.errors[0]
      if (first) setTab(TAB_OF_FIELD[first.field])
      return
    }
    setFormErrors([])
    const action = await props.onSubmit(result.input, channelModelSubmitId(props.mode, props.initial))
    if (action.ok) {
      props.onClose()
      return
    }
    setFailure(action)
  }

  const titleKey =
    props.mode === 'edit'
      ? 'admin.channelWorkspace.modelForm.editTitle'
      : props.mode === 'copy'
        ? 'admin.channelWorkspace.modelForm.copyTitle'
        : 'admin.channelWorkspace.modelForm.createTitle'

  const tabs = [
    { value: 'basic' as const, label: t('admin.channelWorkspace.modelForm.tab.basic') },
    { value: 'capability' as const, label: t('admin.channelWorkspace.modelForm.tab.capability') },
    { value: 'pricing' as const, label: t('admin.channelWorkspace.modelForm.tab.pricing') },
  ]

  return (
    <WorkspaceDialog
      open={props.open}
      title={t(titleKey)}
      busy={props.busy}
      onClose={props.onClose}
      wide
      footer={
        <>
          <Button variant="ghost" size="sm" disabled={props.busy} onClick={props.onClose}>
            {t('admin.common.cancel')}
          </Button>
          <Button variant="default" size="sm" disabled={props.busy} onClick={() => void save()}>
            {t('admin.common.save')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <Segmented options={tabs} value={tab} onValueChange={setTab} aria-label={t('admin.channelWorkspace.modelForm.tabsLabel')} />
        {formErrors.length > 0 ? (
          <Notice tone="danger">
            <ul className="flex flex-col gap-1">
              {formErrors.map((error, index) => (
                <li key={`${error.field}:${error.reason}:${index}`}>
                  {t(channelModelFormErrorKey(error.reason))}
                  {error.reason === 'capability_config_invalid_field' && error.detail ? ` (${error.detail})` : ''}
                </li>
              ))}
            </ul>
          </Notice>
        ) : null}
        {failure ? <ResultFailureNotice result={failure} /> : null}

        {tab === 'basic' ? (
          <div className="flex flex-col gap-3">
            <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-3">
              <h4 className="text-ui font-medium text-fg">{t('admin.channelWorkspace.modelForm.section.identity')}</h4>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.channel')}</span>
                  <Select
                    disabled={props.mode === 'edit'}
                    value={draft.channelId || undefined}
                    options={props.channels.map((channel) => ({ value: channel.id, label: channel.name }))}
                    placeholder={t('admin.channelWorkspace.order.selectPlaceholder')}
                    onValueChange={(value) => patch('channelId', value)}
                  />
                  <FieldError error={errorOf('channelId')} />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capability')}</span>
                  <Select
                    value={draft.capability || undefined}
                    options={capabilityOptions}
                    placeholder={t('admin.channelWorkspace.order.selectPlaceholder')}
                    onValueChange={changeCapability}
                  />
                  <FieldError error={errorOf('capability')} />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.modelKey')}</span>
                  <Input
                    value={draft.modelKey}
                    disabled={props.mode === 'edit'}
                    onChange={(event) => patch('modelKey', event.target.value)}
                  />
                  <FieldError error={errorOf('modelKey')} />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.providerModelKey')}</span>
                  <Input
                    value={draft.providerModelKey}
                    onChange={(event) => patch('providerModelKey', event.target.value)}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.displayName')}</span>
                  <Input
                    value={draft.displayName}
                    onChange={(event) => patch('displayName', event.target.value)}
                  />
                  <FieldError error={errorOf('displayName')} />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.channelLabel')}</span>
                  <Input
                    maxLength={MAX_CHANNEL_LABEL_LENGTH}
                    value={draft.channelLabel}
                    onChange={(event) => patch('channelLabel', event.target.value)}
                  />
                  <span className="text-caption text-muted tabular-nums">
                    {t('admin.channelWorkspace.modelForm.charsCount', {
                      count: String(draft.channelLabel.trim().length),
                      max: String(MAX_CHANNEL_LABEL_LENGTH),
                    })}
                  </span>
                  <FieldError error={errorOf('channelLabel')} />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.icon')}</span>
                  <Input
                    list="admin-channel-model-icon-presets"
                    value={draft.icon}
                    onChange={(event) => patch('icon', event.target.value)}
                  />
                  <datalist id="admin-channel-model-icon-presets">
                    {['sparkles', 'image', 'video', 'audio-lines', 'message-square', 'bot'].map((icon) => (
                      <option key={icon} value={icon} />
                    ))}
                  </datalist>
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.sortOrder')}</span>
                  <Input
                    inputMode="numeric"
                    value={draft.sortOrder}
                    onChange={(event) => patch('sortOrder', event.target.value)}
                  />
                  <FieldError error={errorOf('sortOrder')} />
                </label>
              </div>
              <label className="flex flex-col gap-1">
                <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.description')}</span>
                <Textarea
                  rows={3}
                  maxLength={MAX_DESCRIPTION_LENGTH}
                  value={draft.description}
                  onChange={(event) => patch('description', event.target.value)}
                />
                <span className="text-caption text-muted tabular-nums">
                  {t('admin.channelWorkspace.modelForm.charsCount', {
                    count: String(draft.description.trim().length),
                    max: String(MAX_DESCRIPTION_LENGTH),
                  })}
                </span>
                <FieldError error={errorOf('description')} />
              </label>
            </section>

            <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-3">
              <h4 className="text-ui font-medium text-fg">{t('admin.channelWorkspace.modelForm.section.tags')}</h4>
              <TagsEditor
                tags={draft.tags}
                disabled={props.busy}
                onChange={(tags) => patch('tags', tags)}
              />
              <FieldError error={errorOf('tags')} />
            </section>

            <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-3">
              <h4 className="text-ui font-medium text-fg">{t('admin.channelWorkspace.modelForm.section.flags')}</h4>
              <div className="flex flex-wrap gap-4">
                <label className="flex items-center gap-2">
                  <Switch
                    size="sm"
                    checked={draft.enabled}
                    aria-label={t('admin.channelWorkspace.modelForm.enabled')}
                    onCheckedChange={(checked) => patch('enabled', checked)}
                  />
                  <span className="text-ui text-fg">{t('admin.channelWorkspace.modelForm.enabled')}</span>
                </label>
              </div>
            </section>
          </div>
        ) : null}

        {tab === 'capability' ? (
          <div className="flex flex-col gap-3">
            <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-3">
              <h4 className="text-ui font-medium text-fg">{t('admin.channelWorkspace.modelForm.section.protocol')}</h4>
              <ProtocolPicker
                protocols={props.protocols}
                capability={draft.capability}
                value={draft.protocol}
                error={props.protocolsError}
                disabled={props.busy}
                onRetry={props.onRetryProtocols}
                onChange={(protocolId) => patch('protocol', protocolId)}
              />
              <FieldError error={errorOf('protocol')} />
              <label className="flex flex-col gap-1">
                <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.billingMode')}</span>
                <Select
                  value={draft.billingMode}
                  options={billingOptions}
                  onValueChange={(value) => patch('billingMode', value)}
                />
                <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.billingModeHint')}</span>
                <FieldError error={errorOf('billingMode')} />
              </label>
            </section>

            <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-col gap-1">
                  <h4 className="text-ui font-medium text-fg">{t('admin.channelWorkspace.modelForm.section.capabilitySpec')}</h4>
                  <p className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capabilitySpec.hint')}</p>
                </div>
                <CapabilitySpecTemplateButton
                  raw={draft.capabilityConfigJson}
                  capability={draft.capability}
                  disabled={props.busy}
                  onApply={(next) => patch('capabilityConfigJson', next)}
                />
              </div>
              <CapabilitySpecEditor
                raw={draft.capabilityConfigJson}
                capability={draft.capability}
                disabled={props.busy}
                onChange={(next) => patch('capabilityConfigJson', next)}
              />
              <FieldError error={errorOf('capabilityConfigJson')} />
            </section>
          </div>
        ) : null}

        {tab === 'pricing' ? (
          <div className="flex flex-col gap-3">
            <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-3">
              <div className="flex flex-col gap-1">
                <h4 className="text-ui font-medium text-fg">{t('admin.channelWorkspace.modelForm.section.pricing')}</h4>
                <p className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.priceHint')}</p>
              </div>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                {PRICE_INPUT_SPECS.map((spec) => (
                  <label key={spec.field} className="flex flex-col gap-1">
                    <span className="text-caption text-muted">{t(spec.labelKey)}</span>
                    <Input
                      inputMode="decimal"
                      value={draft[spec.field]}
                      onChange={(event) => patch(spec.field, event.target.value)}
                    />
                    <FieldError error={errorOf(spec.field)} />
                  </label>
                ))}
              </div>
              <div className="flex flex-wrap gap-4">
                <label className="flex items-center gap-2">
                  <Switch
                    size="sm"
                    checked={draft.priceConfigured}
                    aria-label={t('admin.channelWorkspace.modelForm.priceConfigured')}
                    onCheckedChange={(checked) => patch('priceConfigured', checked)}
                  />
                  <span className="text-ui text-fg">{t('admin.channelWorkspace.modelForm.priceConfigured')}</span>
                </label>
                {draft.capability === 'video' ? (
                  <label className="flex items-center gap-2">
                    <Switch
                      size="sm"
                      checked={draft.referenceVideoBilling}
                      aria-label={t('admin.channelWorkspace.modelForm.referenceVideoBilling')}
                      onCheckedChange={(checked) => patch('referenceVideoBilling', checked)}
                    />
                    <span className="text-ui text-fg">{t('admin.channelWorkspace.modelForm.referenceVideoBilling')}</span>
                  </label>
                ) : null}
              </div>
              {draft.capability === 'video' ? (
                <p className="text-caption text-muted">
                  {draft.referenceVideoBilling
                    ? t('admin.channelWorkspace.modelForm.referenceVideoBillingOnHint')
                    : t('admin.channelWorkspace.modelForm.referenceVideoBillingOffHint')}
                </p>
              ) : null}
            </section>

            <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-3">
              <div className="flex flex-col gap-1">
                <h4 className="text-ui font-medium text-fg">{t('admin.channelWorkspace.modelForm.section.tiers')}</h4>
                <p className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.tiersHint')}</p>
              </div>
              {props.mode === 'edit' && modelId !== '' ? (
                <EmbeddedTiers
                  modelId={modelId}
                  capability={draft.capability}
                  billingMode={draft.billingMode}
                  providerModelKey={draft.providerModelKey}
                  tiers={props.tiers}
                  busy={props.busy}
                  onLoadTiers={props.onLoadTiers}
                  onSaveTier={props.onSaveTier}
                  onDeleteTier={props.onDeleteTier}
                />
              ) : (
                <Notice tone="info">{t('admin.channelWorkspace.modelForm.tiersSaveFirst')}</Notice>
              )}
            </section>
          </div>
        ) : null}
      </div>
    </WorkspaceDialog>
  )
}

function FieldError(props: { error?: ChannelModelFormError }) {
  const t = useT()
  if (!props.error) return null
  return (
    <p role="alert" className="text-caption text-danger">
      {t(channelModelFormErrorKey(props.error.reason))}
      {props.error.reason === 'capability_config_invalid_field' && props.error.detail ? ` (${props.error.detail})` : ''}
    </p>
  )
}

function TagsEditor(props: {
  tags: ModelTagDraft[]
  disabled?: boolean
  onChange: (tags: ModelTagDraft[]) => void
}) {
  const t = useT()
  const [text, setText] = useState('')
  const [color, setColor] = useState<ModelTagColor>('blue')
  const [addErrorKey, setAddErrorKey] = useState<MessageKey | null>(null)
  const colorOptions = MODEL_TAG_COLORS.map((item) => ({ value: item, label: t(TAG_COLOR_KEYS[item]) }))
  const listIssue = modelTagsError(props.tags)

  const add = () => {
    const result = modelTagsWithTag(props.tags, text, color)
    if (!result.ok) {
      setAddErrorKey(TAG_ERROR_KEYS[result.reason])
      return
    }
    setAddErrorKey(null)
    setText('')
    props.onChange(result.tags)
  }

  return (
    <div className="flex flex-col gap-2">
      {props.tags.length > 0 ? (
        <div className="flex flex-col gap-1.5">
          {props.tags.map((tag, index) => (
            <div
              key={`${tag.text}-${index}`}
              className="flex flex-wrap items-center gap-2 rounded-md border border-line bg-raised px-2 py-1.5"
            >
              <Tag tone={TAG_TONES[tag.color]}>{tag.text}</Tag>
              <Select
                className="w-28"
                disabled={props.disabled}
                aria-label={t('admin.channelWorkspace.modelForm.tagColor')}
                value={tag.color}
                options={colorOptions}
                onValueChange={(value) => {
                  if (isModelTagColor(value)) props.onChange(modelTagsWithColor(props.tags, index, value))
                }}
              />
              <Button
                variant="ghost"
                size="icon-sm"
                disabled={props.disabled}
                aria-label={t('admin.channelWorkspace.modelForm.tagRemove')}
                onClick={() => props.onChange(modelTagsWithoutIndex(props.tags, index))}
              >
                <Trash2 className="size-3.5" />
              </Button>
            </div>
          ))}
        </div>
      ) : (
        <p className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.tagsEmpty')}</p>
      )}

      <div className="flex flex-wrap items-end gap-2">
        <label className="flex min-w-40 flex-1 flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.tagText')}</span>
          <Input
            disabled={props.disabled || props.tags.length >= MAX_MODEL_TAGS}
            maxLength={MAX_MODEL_TAG_LENGTH}
            value={text}
            placeholder={t('admin.channelWorkspace.modelForm.tagPlaceholder')}
            onChange={(event) => setText(event.target.value)}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.tagColor')}</span>
          <Select
            className="w-28"
            disabled={props.disabled || props.tags.length >= MAX_MODEL_TAGS}
            aria-label={t('admin.channelWorkspace.modelForm.tagColor')}
            value={color}
            options={colorOptions}
            onValueChange={(value) => {
              if (isModelTagColor(value)) setColor(value)
            }}
          />
        </label>
        <Button
          size="sm"
          disabled={props.disabled || props.tags.length >= MAX_MODEL_TAGS}
          onClick={add}
        >
          <Plus className="size-3.5" />
          {t('admin.channelWorkspace.modelForm.tagAdd')}
        </Button>
      </div>
      {addErrorKey ? <p className="text-caption text-danger">{t(addErrorKey)}</p> : null}
      <p className="text-caption text-muted">
        {t('admin.channelWorkspace.modelForm.tagsLimit', {
          count: String(props.tags.length),
          max: String(MAX_MODEL_TAGS),
          length: String(MAX_MODEL_TAG_LENGTH),
        })}
      </p>
      {listIssue && !addErrorKey ? (
        <p className="text-caption text-danger">{t(TAG_ERROR_KEYS[listIssue.reason])}</p>
      ) : null}
    </div>
  )
}

function CapabilitySpecTemplateButton(props: {
  raw: string
  capability: string
  disabled: boolean
  onApply: (next: string) => void
}) {
  const t = useT()
  const compatibility = capabilitySpecCompatibility(props.raw, props.capability)
  const template = capabilitySpecTemplate(props.capability)
  const showApply = props.raw.trim() === '' || compatibility === 'mismatch'
  return (
    <div className="flex flex-wrap items-center gap-2">
      {compatibility === 'mismatch' ? (
        <span className="text-caption text-warning">{t('admin.channelWorkspace.modelForm.capabilitySpec.mismatch')}</span>
      ) : null}
      {showApply ? (
        <Button
          variant="outline"
          size="sm"
          disabled={props.disabled || props.raw.trim() === template.trim()}
          onClick={() => props.onApply(template)}
        >
          {t('admin.channelWorkspace.modelForm.capabilitySpec.applyTemplate')}
        </Button>
      ) : null}
    </div>
  )
}

function CapabilitySpecEditor(props: {
  raw: string
  capability: string
  disabled: boolean
  onChange: (next: string) => void
}) {
  const t = useT()
  const parsed = parseCapabilitySpecJson(props.raw)
  const [newInputKind, setNewInputKind] = useState('')
  const [newOptionName, setNewOptionName] = useState('')
  const [newResolutionName, setNewResolutionName] = useState('')

  const patchSpec = (next: CapabilitySpecValue) => props.onChange(capabilitySpecJson(next))

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-1">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capabilitySpec.json')}</span>
          <Button
            variant="ghost"
            size="sm"
            disabled={props.disabled || !parsed.ok}
            onClick={() => {
              if (parsed.ok) props.onChange(capabilitySpecJson(parsed.spec))
            }}
          >
            {t('admin.channelWorkspace.modelForm.capabilitySpec.format')}
          </Button>
        </div>
        <Textarea
          rows={6}
          disabled={props.disabled}
          value={props.raw}
          placeholder="{}"
          onChange={(event) => props.onChange(event.target.value)}
        />
      </div>

      {!parsed.ok ? (
        <Notice tone="danger">
          {t(SPEC_ERROR_KEYS[parsed.reason])}
          {parsed.reason === 'invalid_field' && parsed.field ? ` (${parsed.field})` : ''}
          {' · '}
          {t('admin.channelWorkspace.modelForm.capabilitySpec.fixJsonHint')}
        </Notice>
      ) : (
        <CapabilitySpecStructure
          spec={parsed.spec}
          capability={props.capability}
          disabled={props.disabled}
          newInputKind={newInputKind}
          newOptionName={newOptionName}
          newResolutionName={newResolutionName}
          onNewInputKindChange={setNewInputKind}
          onNewOptionNameChange={setNewOptionName}
          onNewResolutionNameChange={setNewResolutionName}
          onPatch={patchSpec}
        />
      )}
    </div>
  )
}

function CapabilitySpecStructure(props: {
  spec: CapabilitySpecValue
  capability: string
  disabled: boolean
  newInputKind: string
  newOptionName: string
  newResolutionName: string
  onNewInputKindChange: (value: string) => void
  onNewOptionNameChange: (value: string) => void
  onNewResolutionNameChange: (value: string) => void
  onPatch: (next: CapabilitySpecValue) => void
}) {
  const t = useT()
  const spec = props.spec
  const operations = spec.operations ?? []
  const candidates = capabilityOperationCandidates(props.capability)
  const allOperations = Array.from(new Set([...candidates, ...operations]))
  const inputs = Object.entries(spec.inputs ?? {})
  const options = Object.entries(spec.options ?? {})
  const resolutions = spec.resolutions ?? []

  const toggleOperation = (operation: string) => {
    const next = operations.includes(operation)
      ? operations.filter((item) => item !== operation)
      : [...operations, operation]
    props.onPatch({ ...spec, operations: next })
  }

  const addInput = () => {
    const name = props.newInputKind.trim()
    if (name === '' || (spec.inputs ?? {})[name] !== undefined) return
    props.onPatch({ ...spec, inputs: { ...(spec.inputs ?? {}), [name]: { min: 0, max: 1 } } })
    props.onNewInputKindChange('')
  }

  const removeInput = (name: string) => {
    const next: Record<string, { min: number; max: number }> = {}
    for (const [key, value] of Object.entries(spec.inputs ?? {})) {
      if (key !== name) next[key] = value
    }
    props.onPatch({ ...spec, inputs: next })
  }

  const changeInput = (name: string, boundary: 'min' | 'max', value: number) => {
    const current = (spec.inputs ?? {})[name] ?? { min: 0, max: 0 }
    props.onPatch({
      ...spec,
      inputs: { ...(spec.inputs ?? {}), [name]: { ...current, [boundary]: value } },
    })
  }

  const addOption = () => {
    const name = props.newOptionName.trim()
    if (name === '' || (spec.options ?? {})[name] !== undefined) return
    props.onPatch({ ...spec, options: { ...(spec.options ?? {}), [name]: { min: 0, max: 1 } } })
    props.onNewOptionNameChange('')
  }

  const removeOption = (name: string) => {
    const next: Record<string, { values?: unknown[]; min?: number; max?: number; step?: number }> = {}
    for (const [key, value] of Object.entries(spec.options ?? {})) {
      if (key !== name) next[key] = value
    }
    props.onPatch({ ...spec, options: next })
  }

  const changeOption = (name: string, key: string, value: unknown) => {
    const current = (spec.options ?? {})[name] ?? {}
    const nextConstraint: CapabilitySpecOptionConstraint = { ...current }
    if (value === undefined) delete nextConstraint[key]
    else nextConstraint[key] = value
    props.onPatch({ ...spec, options: { ...(spec.options ?? {}), [name]: nextConstraint } })
  }

  const addResolution = () => {
    const name = props.newResolutionName.trim()
    if (name === '' || resolutions.some((item) => item.name === name)) return
    props.onPatch({ ...spec, resolutions: [...resolutions, { name, width: 1280, height: 720 }] })
    props.onNewResolutionNameChange('')
  }

  const removeResolution = (index: number) => {
    props.onPatch({ ...spec, resolutions: resolutions.filter((_, position) => position !== index) })
  }

  const changeResolution = (
    index: number,
    key: 'name' | 'width' | 'height',
    value: string | number,
  ) => {
    props.onPatch({
      ...spec,
      resolutions: resolutions.map((item, position) =>
        position === index ? { ...item, [key]: value } : item,
      ),
    })
  }

  const parseValuesText = (raw: string): unknown[] | undefined => {
    const tokens = raw
      .split(',')
      .map((item) => item.trim())
      .filter((item) => item !== '')
    if (tokens.length === 0) return undefined
    return tokens.map((token) => {
      const numeric = parseFiniteDecimal(token)
      return numeric !== null ? numeric : token
    })
  }

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-2 rounded-md border border-line bg-raised p-3">
        <h5 className="text-ui font-medium text-fg">{t('admin.channelWorkspace.modelForm.capabilitySpec.operations')}</h5>
        {allOperations.length === 0 ? (
          <p className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capabilitySpec.noOperations')}</p>
        ) : (
          <div className="flex flex-wrap gap-3">
            {allOperations.map((operation) => (
              <label key={operation} className="flex items-center gap-2">
                <input
                  type="checkbox"
                  disabled={props.disabled}
                  checked={operations.includes(operation)}
                  onChange={() => toggleOperation(operation)}
                />
                <span className="text-ui text-fg">{operation}</span>
              </label>
            ))}
          </div>
        )}
      </div>

      <div className="flex flex-col gap-2 rounded-md border border-line bg-raised p-3">
        <h5 className="text-ui font-medium text-fg">{t('admin.channelWorkspace.modelForm.capabilitySpec.inputs')}</h5>
        <p className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capabilitySpec.inputsHint')}</p>
        {inputs.map(([name, constraint]) => (
          <div key={name} className="flex flex-wrap items-end gap-2">
            <span className="min-w-24 text-ui text-fg">{name}</span>
            <label className="flex flex-col gap-1">
              <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capabilitySpec.min')}</span>
              <Input
                className="w-24"
                inputMode="numeric"
                disabled={props.disabled}
                value={String(constraint.min)}
                onChange={(event) => {
                  const value = parseNonNegativeInteger(event.target.value)
                  if (value !== null) changeInput(name, 'min', value)
                }}
              />
            </label>
            <label className="flex flex-col gap-1">
              <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capabilitySpec.max')}</span>
              <Input
                className="w-24"
                inputMode="numeric"
                disabled={props.disabled}
                value={String(constraint.max)}
                onChange={(event) => {
                  const value = parseNonNegativeInteger(event.target.value)
                  if (value !== null) changeInput(name, 'max', value)
                }}
              />
            </label>
            <Button
              variant="ghost"
              size="icon-sm"
              disabled={props.disabled}
              aria-label={t('admin.channelWorkspace.modelForm.capabilitySpec.remove', { name })}
              onClick={() => removeInput(name)}
            >
              <Trash2 className="size-3.5" />
            </Button>
          </div>
        ))}
        <div className="flex flex-wrap items-center gap-2">
          <Input
            className="w-40"
            disabled={props.disabled}
            value={props.newInputKind}
            placeholder={t('admin.channelWorkspace.modelForm.capabilitySpec.inputNamePlaceholder')}
            onChange={(event) => props.onNewInputKindChange(event.target.value)}
          />
          <Button variant="outline" size="sm" disabled={props.disabled || props.newInputKind.trim() === ''} onClick={addInput}>
            <Plus className="size-3.5" />
            {t('admin.channelWorkspace.modelForm.capabilitySpec.addInput')}
          </Button>
        </div>
      </div>

      <div className="flex flex-col gap-2 rounded-md border border-line bg-raised p-3">
        <h5 className="text-ui font-medium text-fg">{t('admin.channelWorkspace.modelForm.capabilitySpec.options')}</h5>
        <p className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capabilitySpec.optionsHint')}</p>
        {options.map(([name, constraint]) => {
          const valuesText = Array.isArray(constraint.values)
            ? constraint.values.map((item) => String(item)).join(', ')
            : ''
          return (
            <div key={name} className="flex flex-col gap-2 rounded-md border border-line bg-surface p-2">
              <div className="flex items-center justify-between gap-2">
                <span className="text-ui text-fg">{name}</span>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  disabled={props.disabled}
                  aria-label={t('admin.channelWorkspace.modelForm.capabilitySpec.remove', { name })}
                  onClick={() => removeOption(name)}
                >
                  <Trash2 className="size-3.5" />
                </Button>
              </div>
              <div className="flex flex-wrap items-end gap-2">
                <label className="flex min-w-44 flex-1 flex-col gap-1">
                  <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capabilitySpec.values')}</span>
                  <Input
                    disabled={props.disabled}
                    value={valuesText}
                    placeholder={t('admin.channelWorkspace.modelForm.capabilitySpec.valuesPlaceholder')}
                    onChange={(event) => changeOption(name, 'values', parseValuesText(event.target.value))}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capabilitySpec.min')}</span>
                  <Input
                    className="w-24"
                    inputMode="decimal"
                    disabled={props.disabled}
                    value={constraint.min === undefined ? '' : String(constraint.min)}
                    onChange={(event) => {
                      const text = event.target.value.trim()
                      if (text === '') changeOption(name, 'min', undefined)
                      else {
                        const value = parseFiniteDecimal(text)
                        if (value !== null) changeOption(name, 'min', value)
                      }
                    }}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capabilitySpec.max')}</span>
                  <Input
                    className="w-24"
                    inputMode="decimal"
                    disabled={props.disabled}
                    value={constraint.max === undefined ? '' : String(constraint.max)}
                    onChange={(event) => {
                      const text = event.target.value.trim()
                      if (text === '') changeOption(name, 'max', undefined)
                      else {
                        const value = parseFiniteDecimal(text)
                        if (value !== null) changeOption(name, 'max', value)
                      }
                    }}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capabilitySpec.step')}</span>
                  <Input
                    className="w-24"
                    inputMode="decimal"
                    disabled={props.disabled}
                    value={constraint.step === undefined ? '' : String(constraint.step)}
                    onChange={(event) => {
                      const text = event.target.value.trim()
                      if (text === '') changeOption(name, 'step', undefined)
                      else {
                        const value = parseFiniteDecimal(text)
                        if (value !== null) changeOption(name, 'step', value)
                      }
                    }}
                  />
                </label>
              </div>
            </div>
          )
        })}
        <div className="flex flex-wrap items-center gap-2">
          <Input
            className="w-40"
            disabled={props.disabled}
            value={props.newOptionName}
            placeholder={t('admin.channelWorkspace.modelForm.capabilitySpec.optionNamePlaceholder')}
            onChange={(event) => props.onNewOptionNameChange(event.target.value)}
          />
          <Button variant="outline" size="sm" disabled={props.disabled || props.newOptionName.trim() === ''} onClick={addOption}>
            <Plus className="size-3.5" />
            {t('admin.channelWorkspace.modelForm.capabilitySpec.addOption')}
          </Button>
        </div>
      </div>

      <div className="flex flex-col gap-2 rounded-md border border-line bg-raised p-3">
        <h5 className="text-ui font-medium text-fg">{t('admin.channelWorkspace.modelForm.capabilitySpec.resolutions')}</h5>
        {resolutions.map((resolution, index) => (
          <div key={`${resolution.name}-${index}`} className="flex flex-wrap items-end gap-2">
            <label className="flex min-w-32 flex-1 flex-col gap-1">
              <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capabilitySpec.resolutionName')}</span>
              <Input
                disabled={props.disabled}
                value={resolution.name}
                onChange={(event) => changeResolution(index, 'name', event.target.value)}
              />
            </label>
            <label className="flex flex-col gap-1">
              <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capabilitySpec.width')}</span>
              <Input
                className="w-24"
                inputMode="numeric"
                disabled={props.disabled}
                value={String(resolution.width)}
                onChange={(event) => {
                  const value = parseNonNegativeInteger(event.target.value)
                  if (value !== null) changeResolution(index, 'width', value)
                }}
              />
            </label>
            <label className="flex flex-col gap-1">
              <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capabilitySpec.height')}</span>
              <Input
                className="w-24"
                inputMode="numeric"
                disabled={props.disabled}
                value={String(resolution.height)}
                onChange={(event) => {
                  const value = parseNonNegativeInteger(event.target.value)
                  if (value !== null) changeResolution(index, 'height', value)
                }}
              />
            </label>
            <Button
              variant="ghost"
              size="icon-sm"
              disabled={props.disabled}
              aria-label={t('admin.channelWorkspace.modelForm.capabilitySpec.remove', { name: resolution.name })}
              onClick={() => removeResolution(index)}
            >
              <Trash2 className="size-3.5" />
            </Button>
          </div>
        ))}
        <div className="flex flex-wrap items-center gap-2">
          <Input
            className="w-40"
            disabled={props.disabled}
            value={props.newResolutionName}
            placeholder={t('admin.channelWorkspace.modelForm.capabilitySpec.resolutionNamePlaceholder')}
            onChange={(event) => props.onNewResolutionNameChange(event.target.value)}
          />
          <Button
            variant="outline"
            size="sm"
            disabled={props.disabled || props.newResolutionName.trim() === ''}
            onClick={addResolution}
          >
            <Plus className="size-3.5" />
            {t('admin.channelWorkspace.modelForm.capabilitySpec.addResolution')}
          </Button>
        </div>
      </div>
    </div>
  )
}

function EmbeddedTiers(props: {
  modelId: string
  capability: string
  billingMode: string
  providerModelKey: string
  tiers?: AdminPriceTierRecord[] | null
  busy: boolean
  onLoadTiers?: (channelModelId: string) => Promise<void> | void
  onSaveTier?: (tier: AdminPriceTierRecord) => Promise<AdminActionResult>
  onDeleteTier?: (id: string) => Promise<AdminActionResult>
}) {
  const t = useT()
  const { locale } = useLocale()
  const [draft, setDraft] = useState<PriceTierDraft | null>(null)
  const [errors, setErrors] = useState<PriceTierFormError[]>([])
  const [failure, setFailure] = useState<{ ok: false; kind: string; message: string } | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<AdminPriceTierRecord | null>(null)
  const [saving, setSaving] = useState(false)
  const busy = props.busy || saving

  useEffect(() => {
    setDraft(null)
    setErrors([])
    setFailure(null)
    setDeleteTarget(null)
  }, [props.modelId])

  const startCreate = () => {
    setFailure(null)
    setErrors([])
    setDraft(
      newPriceTierDraft({
        id: props.modelId,
        billingMode: props.billingMode,
        providerModelKey: props.providerModelKey,
      }),
    )
  }

  const startEdit = (tier: AdminPriceTierRecord) => {
    const parsed = priceTierDraftFromRecord(tier)
    setFailure(null)
    if (!parsed.ok) {
      setDraft(null)
      setErrors([{ field: 'selector', reason: parsed.reason, detail: parsed.field }])
      return
    }
    setErrors([])
    setDraft(parsed.draft)
  }

  const save = async () => {
    if (!draft || !props.onSaveTier) return
    setFailure(null)
    const result = priceTierFromDraft(draft, props.modelId)
    if (!result.ok) {
      setErrors(result.errors)
      return
    }
    setErrors([])
    setSaving(true)
    const action = await props.onSaveTier(result.record)
    setSaving(false)
    if (!action.ok) {
      setFailure(action)
      return
    }
    setDraft(null)
    await props.onLoadTiers?.(props.modelId)
  }

  const remove = async () => {
    if (!deleteTarget || !props.onDeleteTier) return
    const target = deleteTarget
    setDeleteTarget(null)
    setFailure(null)
    setSaving(true)
    const action = await props.onDeleteTier(target.id)
    setSaving(false)
    if (!action.ok) {
      setFailure(action)
      return
    }
    await props.onLoadTiers?.(props.modelId)
  }

  const tiers = props.tiers
  const loading = tiers === undefined
  const unavailable = tiers === null

  return (
    <div className="flex flex-col gap-2">
      {failure ? <ResultFailureNotice result={failure} /> : null}
      {errors.length > 0 ? (
        <Notice tone="danger">
          <ul className="flex flex-col gap-1">
            {errors.map((error, index) => (
              <li key={`${error.field}:${error.reason}:${index}`}>
                {t(priceTierErrorKey(error.reason))}
                {error.detail ? ` (${error.detail})` : ''}
              </li>
            ))}
          </ul>
        </Notice>
      ) : null}
      {loading ? <p className="text-caption text-muted">{t('admin.channelWorkspace.loading')}</p> : null}
      {unavailable ? <p className="text-caption text-muted">{t('admin.channelWorkspace.tier.unavailable')}</p> : null}

      {tiers && tiers.length > 0 ? (
        <div className="flex flex-col gap-2">
          {tiers.map((tier) => {
            const lines = tierPriceLines(tier, props.capability)
            return (
              <div key={tier.id} className="flex flex-col gap-2 rounded-md border border-line bg-raised px-3 py-2">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2 text-caption text-fg">
                    <span className="font-medium">
                      {tierSpecLabel(tier) || t('admin.channelWorkspace.cost.defaultSpec')}
                    </span>
                    <Tag tone={tier.enabled ? 'success' : 'default'}>
                      {tier.enabled ? t('admin.channelWorkspace.form.enabled') : t('admin.channelWorkspace.tier.disabled')}
                    </Tag>
                    <span className="text-muted">
                      {t('admin.channelWorkspace.tier.version', { version: String(tier.priceVersion) })}
                    </span>
                    {tier.tokenPriceRulesEnabled ? (
                      <Tag tone="info">{t('admin.channelWorkspace.tier.tokenRulesBadge')}</Tag>
                    ) : null}
                  </div>
                  <div className="flex gap-2">
                    <Button
                      size="sm"
                      disabled={busy || !props.onSaveTier}
                      aria-label={t('admin.channelWorkspace.edit')}
                      onClick={() => startEdit(tier)}
                    >
                      <Pencil className="size-3.5" />
                      {t('admin.channelWorkspace.edit')}
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      disabled={busy || !props.onDeleteTier}
                      aria-label={t('admin.channelWorkspace.tier.delete')}
                      onClick={() => setDeleteTarget(tier)}
                    >
                      <Trash2 className="size-4" />
                    </Button>
                  </div>
                </div>
                <div className="flex flex-wrap gap-x-4 gap-y-1 text-caption text-muted">
                  {tier.priceConfigured ? (
                    lines.map((line) => (
                      <span key={line.field} className="tabular-nums">
                        {t(line.labelKey)} {formatCreditAmount(line.microcredits, locale)} {t(line.unitKey)}
                      </span>
                    ))
                  ) : (
                    <span>{t('admin.channelWorkspace.tier.priceUnset')}</span>
                  )}
                </div>
              </div>
            )
          })}
        </div>
      ) : null}
      {tiers && tiers.length === 0 ? (
        <p className="text-caption text-muted">{t('admin.channelWorkspace.tier.empty')}</p>
      ) : null}

      <div className="flex flex-wrap items-center justify-between gap-2">
        <Button size="sm" disabled={busy || unavailable || !props.onSaveTier} onClick={startCreate}>
          <Plus className="size-4" />
          {t('admin.channelWorkspace.tier.add')}
        </Button>
      </div>

      {draft ? (
        <div className="flex flex-col gap-3 rounded-md border border-line bg-surface p-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h5 className="text-ui font-semibold text-fg">
              {draft.id ? t('admin.channelWorkspace.tier.editTitle') : t('admin.channelWorkspace.tier.addTitle')}
            </h5>
            <Button
              variant="ghost"
              size="sm"
              disabled={busy}
              onClick={() => {
                setDraft(null)
                setErrors([])
                setFailure(null)
              }}
            >
              {t('admin.channelWorkspace.tier.cancelEdit')}
            </Button>
          </div>
          <TierFormFields
            draft={draft}
            capability={props.capability}
            errors={errors}
            disabled={busy}
            onChange={setDraft}
          />
          <div className="flex flex-wrap justify-end gap-2">
            <Button
              variant="default"
              size="sm"
              disabled={busy || !props.onSaveTier}
              onClick={() => void save()}
            >
              {t('admin.common.save')}
            </Button>
          </div>
        </div>
      ) : null}

      <WorkspaceConfirm
        open={deleteTarget !== null}
        title={t('admin.channelWorkspace.tier.confirmDeleteTitle')}
        description={t('admin.channelWorkspace.tier.confirmDeleteBody')}
        confirmLabel={t('admin.channelWorkspace.confirmDelete')}
        danger
        busy={busy}
        onCancel={() => setDeleteTarget(null)}
        onConfirm={() => void remove()}
      />
    </div>
  )
}
