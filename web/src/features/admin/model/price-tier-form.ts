/**
 * 定价档表单纯逻辑：草稿 ↔ `AdminPriceTierRecord` 转换与分类化校验（无 IO、无 React）。
 *
 * - 价格输入以积分填写（最多 6 位小数），落库为 microcredits；
 * - `selector` 仅由结构化字段生成（wire 为 snake_case 对象，DB 存储列仍为 `selector_json`），字段集合严格对齐后端 `PriceTierSelector`，
 *   不塞额外字段（后端拒绝未知字段）；
 * - `selector_key` 由后端归一化生成，表单只透传已有值，不在前端复刻归一化规则；
 * - 失败一律返回判别联合 / typed error，不用裸 null 含糊表达。
 */

import type { MessageKey } from '@/i18n'
import type { AdminChannelModelRecord, AdminPriceTierRecord } from './types'
import {
  creditInputFromMicrocredits,
  parseCreditInput,
  type PriceInputReason,
  type TierPriceField,
} from './channel-pricing'

/** 后端 `PriceTierSelector` 接受的顶层字段（`mergePriceTierSelector` 白名单，snake_case）。 */
export const PRICE_TIER_SELECTOR_FIELDS = [
  'resolution',
  'video_seconds',
  'provider_model_key',
  'billing_mode',
  'reference_video',
  'reference_seconds',
  'attributes',
] as const

export const MAX_TIER_SECONDS = 86_400

/** 表单草稿：所有输入保持字符串原样，校验在提交时统一执行。 */
export interface PriceTierDraft {
  id: string
  channelModelId: string
  /** 后端归一化键；仅透传，不在前端重算。 */
  selectorKey: string
  resolution: string
  videoSeconds: string
  providerModelKey: string
  billingMode: string
  referenceSeconds: string
  attributesJson: string
  unitPrice: string
  inputTokenPrice: string
  outputTokenPrice: string
  cachedTokenPrice: string
  cacheWriteTokenPrice: string
  referenceVideoUnitPrice: string
  referenceVideoOutputTokenPrice: string
  tokenPriceRulesEnabled: boolean
  tokenPriceRulesJson: string
  priceConfigured: boolean
  enabled: boolean
  priceVersion: number
}

export type PriceTierDraftField = keyof PriceTierDraft | 'selector'

export type PriceTierErrorReason =
  | 'selector_invalid_shape'
  | 'selector_unknown_field'
  | 'selector_invalid_field'
  | 'billing_mode_required'
  | 'video_seconds_invalid'
  | 'reference_seconds_invalid'
  | 'price_empty'
  | 'price_nan'
  | 'price_negative'
  | 'price_too_precise'
  | 'price_out_of_range'
  | 'token_rules_invalid_json'
  | 'token_rules_invalid_shape'
  | 'attributes_invalid_json'
  | 'attributes_invalid_shape'

export interface PriceTierFormError {
  field: PriceTierDraftField
  reason: PriceTierErrorReason
  /** 选择器字段类错误携带具体字段名。 */
  detail?: string
}

export type PriceTierDraftResult =
  | { ok: true; draft: PriceTierDraft }
  | {
      ok: false
      reason:
        | 'selector_invalid_shape'
        | 'selector_unknown_field'
        | 'selector_invalid_field'
      field?: string
    }

export type PriceTierFormResult =
  | { ok: true; record: AdminPriceTierRecord }
  | { ok: false; errors: PriceTierFormError[] }

const PRICE_TIER_ERROR_KEYS: Record<PriceTierErrorReason, MessageKey> = {
  selector_invalid_shape: 'admin.channelWorkspace.tier.error.selectorInvalidShape',
  selector_unknown_field: 'admin.channelWorkspace.tier.error.selectorUnknownField',
  selector_invalid_field: 'admin.channelWorkspace.tier.error.selectorInvalidField',
  billing_mode_required: 'admin.channelWorkspace.tier.error.billingModeRequired',
  video_seconds_invalid: 'admin.channelWorkspace.tier.error.videoSecondsInvalid',
  reference_seconds_invalid: 'admin.channelWorkspace.tier.error.referenceSecondsInvalid',
  price_empty: 'admin.channelWorkspace.tier.error.priceEmpty',
  price_nan: 'admin.channelWorkspace.tier.error.priceNan',
  price_negative: 'admin.channelWorkspace.tier.error.priceNegative',
  price_too_precise: 'admin.channelWorkspace.tier.error.priceTooPrecise',
  price_out_of_range: 'admin.channelWorkspace.tier.error.priceOutOfRange',
  token_rules_invalid_json: 'admin.channelWorkspace.tier.error.tokenRulesInvalidJson',
  token_rules_invalid_shape: 'admin.channelWorkspace.tier.error.tokenRulesInvalidShape',
  attributes_invalid_json: 'admin.channelWorkspace.tier.error.attributesInvalidJson',
  attributes_invalid_shape: 'admin.channelWorkspace.tier.error.attributesInvalidShape',
}

/** 校验错误 reason → i18n key（唯一映射；文案本体在 messages）。 */
export function priceTierErrorKey(reason: PriceTierErrorReason): MessageKey {
  return PRICE_TIER_ERROR_KEYS[reason]
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isSelectorField(name: string): boolean {
  return (PRICE_TIER_SELECTOR_FIELDS as readonly string[]).includes(name)
}

function isSelectorSeconds(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 && value <= MAX_TIER_SECONDS
}

/** 新建定价档草稿：计费模式默认跟随模型，其余价格列从 0 起步。 */
export function newPriceTierDraft(
  model: Pick<AdminChannelModelRecord, 'id' | 'billingMode' | 'providerModelKey'>,
): PriceTierDraft {
  return {
    id: '',
    channelModelId: model.id,
    selectorKey: '',
    resolution: '',
    videoSeconds: '',
    providerModelKey: '',
    billingMode: model.billingMode.trim() || 'fixed_request',
    referenceSeconds: '',
    attributesJson: '',
    unitPrice: '0',
    inputTokenPrice: '0',
    outputTokenPrice: '0',
    cachedTokenPrice: '0',
    cacheWriteTokenPrice: '0',
    referenceVideoUnitPrice: '0',
    referenceVideoOutputTokenPrice: '0',
    tokenPriceRulesEnabled: false,
    tokenPriceRulesJson: '',
    priceConfigured: true,
    enabled: true,
    priceVersion: 0,
  }
}

/** 已有定价档 → 草稿；选择器对象严格校验字段白名单（snake_case）与类型，失败给出分类原因。 */
export function priceTierDraftFromRecord(record: AdminPriceTierRecord): PriceTierDraftResult {
  const raw: unknown = record.selector ?? {}
  if (!isPlainObject(raw)) return { ok: false, reason: 'selector_invalid_shape' }
  for (const fieldName of Object.keys(raw)) {
    if (!isSelectorField(fieldName)) return { ok: false, reason: 'selector_unknown_field', field: fieldName }
  }
  for (const [fieldName, value] of Object.entries(raw)) {
    const valid =
      fieldName === 'resolution' || fieldName === 'provider_model_key' || fieldName === 'billing_mode'
        ? typeof value === 'string'
        : fieldName === 'reference_video'
          ? typeof value === 'boolean'
          : fieldName === 'video_seconds' || fieldName === 'reference_seconds'
            ? isSelectorSeconds(value)
            : isPlainObject(value)
    if (!valid) return { ok: false, reason: 'selector_invalid_field', field: fieldName }
  }
  const selector = raw
  const selectorText = (key: string): string => {
    const value = selector[key]
    return typeof value === 'string' ? value : ''
  }
  const selectorInteger = (key: string): number => {
    const value = selector[key]
    return isSelectorSeconds(value) ? value : 0
  }
  const attributes = selector.attributes
  return {
    ok: true,
    draft: {
      id: record.id,
      channelModelId: record.channelModelId,
      selectorKey: record.selectorKey,
      resolution: selectorText('resolution') || record.resolution,
      videoSeconds: (() => {
        const seconds = selectorInteger('video_seconds') || record.videoSeconds
        return seconds > 0 ? String(seconds) : ''
      })(),
      providerModelKey: selectorText('provider_model_key') || record.providerModelKey,
      billingMode: record.billingMode || selectorText('billing_mode'),
      referenceSeconds: (() => {
        const seconds = selectorInteger('reference_seconds')
        return seconds > 0 ? String(seconds) : ''
      })(),
      attributesJson: isPlainObject(attributes) ? JSON.stringify(attributes) : '',
      unitPrice: creditInputFromMicrocredits(record.unitPriceMicrocredits),
      inputTokenPrice: creditInputFromMicrocredits(record.inputTokenPriceMicrocredits),
      outputTokenPrice: creditInputFromMicrocredits(record.outputTokenPriceMicrocredits),
      cachedTokenPrice: creditInputFromMicrocredits(record.cachedTokenPriceMicrocredits),
      cacheWriteTokenPrice: creditInputFromMicrocredits(record.cacheWriteTokenPriceMicrocredits),
      referenceVideoUnitPrice: creditInputFromMicrocredits(record.referenceVideoUnitPriceMicrocredits),
      referenceVideoOutputTokenPrice: creditInputFromMicrocredits(
        record.referenceVideoOutputTokenPriceMicrocredits,
      ),
      tokenPriceRulesEnabled: record.tokenPriceRulesEnabled,
      tokenPriceRulesJson: record.tokenPriceRules ? JSON.stringify(record.tokenPriceRules) : '',
      priceConfigured: record.priceConfigured,
      enabled: record.enabled,
      priceVersion: record.priceVersion,
    },
  }
}

function parseOptionalSeconds(raw: string): { ok: true; seconds: number } | { ok: false } {
  const text = raw.trim()
  if (text === '') return { ok: true, seconds: 0 }
  if (!/^\d+$/.test(text)) return { ok: false }
  const seconds = Number(text)
  if (!Number.isSafeInteger(seconds) || seconds > MAX_TIER_SECONDS) return { ok: false }
  return { ok: true, seconds }
}

function parseAttributes(raw: string): { ok: true; attributes: Record<string, unknown> } | { ok: false; reason: PriceTierErrorReason } {
  const text = raw.trim()
  if (text === '') return { ok: true, attributes: {} }
  let parsed: unknown
  try {
    parsed = JSON.parse(text)
  } catch {
    return { ok: false, reason: 'attributes_invalid_json' }
  }
  if (!isPlainObject(parsed)) return { ok: false, reason: 'attributes_invalid_shape' }
  const attributes: Record<string, unknown> = {}
  for (const [key, value] of Object.entries(parsed)) {
    const name = key.trim()
    if (name === '') return { ok: false, reason: 'attributes_invalid_shape' }
    const primitive =
      typeof value === 'string' || typeof value === 'boolean' || (typeof value === 'number' && Number.isFinite(value))
    if (!primitive) return { ok: false, reason: 'attributes_invalid_shape' }
    attributes[name] = value
  }
  return { ok: true, attributes }
}

function parseTokenRules(raw: string): { ok: true; rules: Record<string, unknown> | null } | { ok: false; reason: PriceTierErrorReason } {
  const text = raw.trim()
  if (text === '') return { ok: true, rules: null }
  let parsed: unknown
  try {
    parsed = JSON.parse(text)
  } catch {
    return { ok: false, reason: 'token_rules_invalid_json' }
  }
  if (!isPlainObject(parsed)) return { ok: false, reason: 'token_rules_invalid_shape' }
  return { ok: true, rules: parsed }
}

function priceReasonFromInput(reason: PriceInputReason): PriceTierErrorReason {
  switch (reason) {
    case 'empty':
      return 'price_empty'
    case 'nan':
      return 'price_nan'
    case 'negative':
      return 'price_negative'
    case 'too_precise':
      return 'price_too_precise'
    default:
      return 'price_out_of_range'
  }
}

export type PriceDraftField =
  | 'unitPrice'
  | 'inputTokenPrice'
  | 'outputTokenPrice'
  | 'cachedTokenPrice'
  | 'cacheWriteTokenPrice'
  | 'referenceVideoUnitPrice'
  | 'referenceVideoOutputTokenPrice'

export interface DraftPriceFieldSpec {
  field: PriceDraftField
  labelKey: MessageKey
}

/**
 * 按计费模式与模型能力派生的售价输入项（与 `tierPriceLines` 同一口径）。
 * 非隐藏列仍保留在草稿中并按 0 校验，切换模式不丢已填值。
 */
export function priceTierDraftPriceFields(billingMode: string, capability: string): DraftPriceFieldSpec[] {
  const mode = billingMode.trim().toLowerCase()
  if (mode === 'token') {
    if (capability === 'video') {
      return [
        { field: 'outputTokenPrice', labelKey: 'admin.channelWorkspace.tier.priceInput.videoOutput' },
        { field: 'referenceVideoOutputTokenPrice', labelKey: 'admin.channelWorkspace.tier.priceInput.referenceOutput' },
      ]
    }
    return [
      { field: 'inputTokenPrice', labelKey: 'admin.channelWorkspace.tier.priceInput.input' },
      { field: 'outputTokenPrice', labelKey: 'admin.channelWorkspace.tier.priceInput.output' },
      { field: 'cachedTokenPrice', labelKey: 'admin.channelWorkspace.tier.priceInput.cached' },
      { field: 'cacheWriteTokenPrice', labelKey: 'admin.channelWorkspace.tier.priceInput.cacheWrite' },
      { field: 'referenceVideoOutputTokenPrice', labelKey: 'admin.channelWorkspace.tier.priceInput.referenceOutput' },
    ]
  }
  if (mode === 'per_second') {
    return [
      { field: 'unitPrice', labelKey: 'admin.channelWorkspace.tier.priceInput.perSecond' },
      { field: 'referenceVideoUnitPrice', labelKey: 'admin.channelWorkspace.tier.priceInput.referenceUnit' },
    ]
  }
  return [{ field: 'unitPrice', labelKey: 'admin.channelWorkspace.tier.priceInput.fixedRequest' }]
}

const PRICE_DRAFT_FIELDS: ReadonlyArray<{ draft: PriceDraftField; record: TierPriceField }> = [
  { draft: 'unitPrice', record: 'unitPriceMicrocredits' },
  { draft: 'inputTokenPrice', record: 'inputTokenPriceMicrocredits' },
  { draft: 'outputTokenPrice', record: 'outputTokenPriceMicrocredits' },
  { draft: 'cachedTokenPrice', record: 'cachedTokenPriceMicrocredits' },
  { draft: 'cacheWriteTokenPrice', record: 'cacheWriteTokenPriceMicrocredits' },
  { draft: 'referenceVideoUnitPrice', record: 'referenceVideoUnitPriceMicrocredits' },
  { draft: 'referenceVideoOutputTokenPrice', record: 'referenceVideoOutputTokenPriceMicrocredits' },
]

/** 草稿 → 持久化记录：先做全量分类化校验，全部通过才生成记录（wire `selector` 仅含白名单 snake_case 字段）。 */
export function priceTierFromDraft(draft: PriceTierDraft, modelId: string): PriceTierFormResult {
  const errors: PriceTierFormError[] = []
  const prices = new Map<TierPriceField, number>()
  for (const { draft: draftField, record: recordField } of PRICE_DRAFT_FIELDS) {
    const parsed = parseCreditInput(draft[draftField])
    if (!parsed.ok) {
      errors.push({ field: draftField, reason: priceReasonFromInput(parsed.reason) })
      continue
    }
    prices.set(recordField, parsed.microcredits)
  }

  const videoSeconds = parseOptionalSeconds(draft.videoSeconds)
  if (!videoSeconds.ok) errors.push({ field: 'videoSeconds', reason: 'video_seconds_invalid' })
  const referenceSeconds = parseOptionalSeconds(draft.referenceSeconds)
  if (!referenceSeconds.ok) errors.push({ field: 'referenceSeconds', reason: 'reference_seconds_invalid' })

  const billingMode = draft.billingMode.trim()
  if (billingMode === '') errors.push({ field: 'billingMode', reason: 'billing_mode_required' })

  const attributes = parseAttributes(draft.attributesJson)
  if (!attributes.ok) errors.push({ field: 'attributesJson', reason: attributes.reason })
  const tokenRules = parseTokenRules(draft.tokenPriceRulesJson)
  if (!tokenRules.ok) errors.push({ field: 'tokenPriceRulesJson', reason: tokenRules.reason })

  if (errors.length > 0) return { ok: false, errors }

  const resolution = draft.resolution.trim()
  const providerModelKey = draft.providerModelKey.trim()
  const video = videoSeconds.ok ? videoSeconds.seconds : 0
  const reference = referenceSeconds.ok ? referenceSeconds.seconds : 0
  const unitPrice = prices.get('unitPriceMicrocredits') ?? 0
  const referenceUnit = prices.get('referenceVideoUnitPriceMicrocredits') ?? 0
  const referenceOutput = prices.get('referenceVideoOutputTokenPriceMicrocredits') ?? 0

  const selector: AdminPriceTierRecord['selector'] = {}
  if (attributes.ok && Object.keys(attributes.attributes).length > 0) selector.attributes = attributes.attributes
  if (billingMode !== '') selector.billing_mode = billingMode
  if (providerModelKey !== '') selector.provider_model_key = providerModelKey
  if (reference > 0) selector.reference_seconds = reference
  if (referenceUnit > 0 || referenceOutput > 0 || reference > 0) selector.reference_video = true
  if (resolution !== '') selector.resolution = resolution
  if (video > 0) selector.video_seconds = video

  return {
    ok: true,
    record: {
      id: draft.id.trim(),
      channelModelId: modelId,
      selectorKey: draft.selectorKey,
      selector,
      resolution,
      videoSeconds: video,
      providerModelKey,
      billingMode,
      unitPriceMicrocredits: unitPrice,
      inputTokenPriceMicrocredits: prices.get('inputTokenPriceMicrocredits') ?? 0,
      outputTokenPriceMicrocredits: prices.get('outputTokenPriceMicrocredits') ?? 0,
      cachedTokenPriceMicrocredits: prices.get('cachedTokenPriceMicrocredits') ?? 0,
      cacheWriteTokenPriceMicrocredits: prices.get('cacheWriteTokenPriceMicrocredits') ?? 0,
      costUnitPriceMicrocredits: 0,
      costInputTokenPriceMicrocredits: 0,
      costOutputTokenPriceMicrocredits: 0,
      costCachedTokenPriceMicrocredits: 0,
      costCacheWriteTokenPriceMicrocredits: 0,
      costConfigured: false,
      tokenPriceRulesEnabled: draft.tokenPriceRulesEnabled,
      tokenPriceRules: tokenRules.ok ? tokenRules.rules : null,
      referenceVideoUnitPriceMicrocredits: referenceUnit,
      referenceVideoOutputTokenPriceMicrocredits: referenceOutput,
      priceConfigured: draft.priceConfigured,
      enabled: draft.enabled,
      priceVersion: draft.priceVersion,
    },
  }
}
