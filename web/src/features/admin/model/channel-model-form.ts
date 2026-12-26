/**
 * 渠道模型富编辑器纯逻辑：草稿 ↔ 写 payload、标签去重与校验、能力规格（wire `capability_config` 对象）
 * 校验 / 模板 / 切换能力兼容判定、五项积分价格解析、参考视频计费 wire 标记翻译。
 *
 * 无 IO、无 React、无译文；全部返回判别联合或 typed error，不用裸 null 含糊表达。
 * wire `capability_config` 是能力规格唯一真源（DB 存储列仍为 `capability_config_json`）：结构化控件只从可解析的对象派生，
 * 非法 JSON 文本原样保留并明确报错，绝不静默覆盖或丢弃未知字段。
 */

import type { MessageKey } from '@/i18n'
import {
  creditInputFromMicrocredits,
  isBillingMode,
  parseCreditInput,
  type PriceInputReason,
} from './channel-pricing'
import type { AdminChannelModelRecord, ChannelModelWriteInput } from './types'
import type { ProtocolMetadataDTO } from '@/capabilities/protocol'

// ---------------------------------------------------------------------------
// 限额与常量（展示侧语义，非后端限额镜像）
// ---------------------------------------------------------------------------

export const MAX_MODEL_TAGS = 5
export const MAX_MODEL_TAG_LENGTH = 12
export const MAX_CHANNEL_LABEL_LENGTH = 80
export const MAX_DESCRIPTION_LENGTH = 500
export const DEFAULT_PRICE_CURRENCY = 'credits'
export const DEFAULT_BILLING_MODE = 'fixed_request'

export const MODEL_CAPABILITIES = ['text', 'image', 'video', 'audio'] as const
export type ModelCapability = (typeof MODEL_CAPABILITIES)[number]

export const MODEL_TAG_COLORS = ['purple', 'blue', 'green', 'gold', 'orange', 'pink'] as const
export type ModelTagColor = (typeof MODEL_TAG_COLORS)[number]
export interface ModelTagDraft {
  text: string
  color: ModelTagColor
}

export function isModelCapability(value: string): value is ModelCapability {
  return (MODEL_CAPABILITIES as readonly string[]).includes(value)
}

export function isModelTagColor(value: string): value is ModelTagColor {
  return (MODEL_TAG_COLORS as readonly string[]).includes(value)
}

// ---------------------------------------------------------------------------
// 标签：结构化列表往返（wire `tags: ModelTag[]`）、去重、分类化校验
// ---------------------------------------------------------------------------

export type ModelTagErrorReason = 'too_many' | 'text_empty' | 'text_too_long' | 'duplicate' | 'color_invalid'

/** 读取既有标签数组：只收录合法条目，按文本去重并截断到上限；非法条目不进入草稿。 */
export function modelTagsFromList(tags: readonly { text?: unknown; color?: unknown }[] | undefined): ModelTagDraft[] {
  if (!Array.isArray(tags)) return []
  const seen = new Set<string>()
  const result: ModelTagDraft[] = []
  for (const item of tags) {
    if (result.length >= MAX_MODEL_TAGS) break
    if (typeof item !== 'object' || item === null) continue
    const text = typeof item.text === 'string' ? item.text.trim() : ''
    if (text === '' || text.length > MAX_MODEL_TAG_LENGTH || seen.has(text)) continue
    const color = typeof item.color === 'string' && isModelTagColor(item.color) ? item.color : 'blue'
    seen.add(text)
    result.push({ text, color })
  }
  return result
}

/** 草稿标签 → 结构化标签列表：裁剪首尾空白、丢弃空文本、按文本去重（保留首次出现）。 */
export function modelTagsToList(tags: readonly ModelTagDraft[]): Array<{ text: string; color: ModelTagColor }> {
  const seen = new Set<string>()
  const cleaned: Array<{ text: string; color: ModelTagColor }> = []
  for (const tag of tags) {
    const text = tag.text.trim()
    if (text === '' || seen.has(text)) continue
    seen.add(text)
    cleaned.push({ text, color: isModelTagColor(tag.color) ? tag.color : 'blue' })
  }
  return cleaned
}

/** 标签列表校验：返回首个问题的下标与原因；无问题返回 null。 */
export function modelTagsError(
  tags: readonly ModelTagDraft[],
): { index: number; reason: ModelTagErrorReason } | null {
  if (tags.length > MAX_MODEL_TAGS) return { index: MAX_MODEL_TAGS, reason: 'too_many' }
  const seen = new Set<string>()
  for (let index = 0; index < tags.length; index += 1) {
    const tag = tags[index]
    if (!tag) continue
    const text = tag.text.trim()
    if (text === '') return { index, reason: 'text_empty' }
    if (text.length > MAX_MODEL_TAG_LENGTH) return { index, reason: 'text_too_long' }
    if (seen.has(text)) return { index, reason: 'duplicate' }
    if (!isModelTagColor(tag.color)) return { index, reason: 'color_invalid' }
    seen.add(text)
  }
  return null
}

export type ModelTagAddResult =
  | { ok: true; tags: ModelTagDraft[] }
  | { ok: false; reason: ModelTagErrorReason }

/** 追加一个标签：文本去重、长度与数量上限、颜色白名单全部前置校验。 */
export function modelTagsWithTag(
  tags: readonly ModelTagDraft[],
  text: string,
  color: ModelTagColor,
): ModelTagAddResult {
  const trimmed = text.trim()
  if (trimmed === '') return { ok: false, reason: 'text_empty' }
  if (trimmed.length > MAX_MODEL_TAG_LENGTH) return { ok: false, reason: 'text_too_long' }
  if (!isModelTagColor(color)) return { ok: false, reason: 'color_invalid' }
  if (tags.some((tag) => tag.text.trim() === trimmed)) return { ok: false, reason: 'duplicate' }
  if (tags.length >= MAX_MODEL_TAGS) return { ok: false, reason: 'too_many' }
  return { ok: true, tags: [...tags, { text: trimmed, color }] }
}

/** 移除指定下标的标签；越界原样返回新数组。 */
export function modelTagsWithoutIndex(tags: readonly ModelTagDraft[], index: number): ModelTagDraft[] {
  return tags.filter((_, position) => position !== index)
}

/** 改写指定下标标签的颜色；非法颜色或越界原样返回。 */
export function modelTagsWithColor(
  tags: readonly ModelTagDraft[],
  index: number,
  color: ModelTagColor,
): ModelTagDraft[] {
  if (!isModelTagColor(color)) return [...tags]
  return tags.map((tag, position) => (position === index ? { ...tag, color } : tag))
}

// ---------------------------------------------------------------------------
// 能力规格（wire `capability_config` 对象 = 生成能力声明 CapabilitySpec；DB 存储列仍为 `capability_config_json`）
// ---------------------------------------------------------------------------

export interface CapabilitySpecInputConstraint {
  min: number
  max: number
}

export interface CapabilitySpecOptionConstraint {
  values?: unknown[]
  min?: number
  max?: number
  step?: number
  [key: string]: unknown
}

export interface CapabilitySpecResolution {
  name: string
  width: number
  height: number
  [key: string]: unknown
}

export interface CapabilitySpecValue {
  version?: number
  capability?: string
  operations?: string[]
  inputs?: Record<string, CapabilitySpecInputConstraint>
  options?: Record<string, CapabilitySpecOptionConstraint>
  resolutions?: CapabilitySpecResolution[]
  [key: string]: unknown
}

export type CapabilitySpecErrorReason = 'invalid_json' | 'invalid_shape' | 'invalid_field'

export type CapabilitySpecParseResult =
  | { ok: true; spec: CapabilitySpecValue }
  | { ok: false; reason: CapabilitySpecErrorReason; field?: string }

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isNonNegativeInteger(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0
}

function isFiniteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value)
}

function isPrimitiveScalar(value: unknown): boolean {
  return (
    typeof value === 'string' ||
    typeof value === 'boolean' ||
    (typeof value === 'number' && Number.isFinite(value))
  )
}

function validateCapabilitySpecEntries(spec: Record<string, unknown>): string | null {
  if ('version' in spec && !isNonNegativeInteger(spec.version)) return 'version'
  if ('capability' in spec && typeof spec.capability !== 'string') return 'capability'
  if ('operations' in spec) {
    if (!Array.isArray(spec.operations)) return 'operations'
    if (spec.operations.some((item) => typeof item !== 'string' || item.trim() === '')) return 'operations'
  }
  if ('inputs' in spec) {
    if (!isPlainObject(spec.inputs)) return 'inputs'
    for (const [name, constraint] of Object.entries(spec.inputs)) {
      if (name.trim() === '') return 'inputs'
      if (!isPlainObject(constraint)) return `inputs.${name}`
      if (!isNonNegativeInteger(constraint.min) || !isNonNegativeInteger(constraint.max)) {
        return `inputs.${name}`
      }
    }
  }
  if ('options' in spec) {
    if (!isPlainObject(spec.options)) return 'options'
    for (const [name, constraint] of Object.entries(spec.options)) {
      if (name.trim() === '') return 'options'
      if (!isPlainObject(constraint)) return `options.${name}`
      const values = constraint.values
      if (values !== undefined && (!Array.isArray(values) || values.some((item) => !isPrimitiveScalar(item)))) {
        return `options.${name}`
      }
      for (const bound of ['min', 'max', 'step']) {
        const value = constraint[bound]
        if (value !== undefined && !isFiniteNumber(value)) return `options.${name}`
      }
    }
  }
  if ('resolutions' in spec) {
    if (!Array.isArray(spec.resolutions)) return 'resolutions'
    for (let index = 0; index < spec.resolutions.length; index += 1) {
      const preset = spec.resolutions[index]
      if (!isPlainObject(preset)) return `resolutions[${index}]`
      if (typeof preset.name !== 'string' || preset.name.trim() === '') return `resolutions[${index}]`
      if (
        typeof preset.width !== 'number' ||
        !Number.isSafeInteger(preset.width) ||
        preset.width <= 0 ||
        typeof preset.height !== 'number' ||
        !Number.isSafeInteger(preset.height) ||
        preset.height <= 0
      ) {
        return `resolutions[${index}]`
      }
    }
  }
  return null
}

/**
 * 解析结构化能力配置对象（后端 `capability_config`）：结构与字段形状校验，
 * 非对象 / 字段不符分别分类报错，合法时保留全部未知字段。
 */
export function parseCapabilitySpecValue(value: unknown): CapabilitySpecParseResult {
  if (value === null || value === undefined) return { ok: true, spec: {} }
  if (!isPlainObject(value)) return { ok: false, reason: 'invalid_shape' }
  const invalidField = validateCapabilitySpecEntries(value)
  if (invalidField !== null) return { ok: false, reason: 'invalid_field', field: invalidField }
  return { ok: true, spec: value as CapabilitySpecValue }
}

/** 解析能力配置 JSON 文本：空串视为 `{}`（后端同口径）；其余复用对象校验。 */
export function parseCapabilitySpecJson(raw: string | undefined): CapabilitySpecParseResult {
  const text = (raw ?? '').trim()
  if (text === '') return { ok: true, spec: {} }
  let parsed: unknown
  try {
    parsed = JSON.parse(text)
  } catch {
    return { ok: false, reason: 'invalid_json' }
  }
  return parseCapabilitySpecValue(parsed)
}

/** 能力规格对象 → 规范 JSON 文本（2 空格缩进，保留未知字段）。 */
export function capabilitySpecJson(spec: CapabilitySpecValue): string {
  return JSON.stringify(spec, null, 2)
}

/** 按能力派生默认操作名集合（来自能力规格模板，单一真源）。 */
export function capabilityOperationCandidates(capability: string): string[] {
  const parsed = parseCapabilitySpecJson(capabilitySpecTemplate(capability))
  return parsed.ok ? (parsed.spec.operations ?? []) : []
}

/**
 * 能力规格模板：按能力给出最小可用的 operations / 参考素材计数约束 / 分辨率预设。
 * 仅作为切换能力时的显式套用候选，不自动覆盖用户已有 JSON。
 */
export function capabilitySpecTemplate(capability: string): string {
  const normalized = capability.trim().toLowerCase()
  if (normalized === 'text') {
    return capabilitySpecJson({
      version: 1,
      capability: 'text',
      operations: ['text'],
    })
  }
  if (normalized === 'image') {
    return capabilitySpecJson({
      version: 1,
      capability: 'image',
      operations: ['text_to_image', 'image_to_image'],
      inputs: { image: { min: 0, max: 4 } },
      resolutions: [{ name: '1024x1024', width: 1024, height: 1024 }],
    })
  }
  if (normalized === 'video') {
    return capabilitySpecJson({
      version: 1,
      capability: 'video',
      operations: ['text_to_video', 'image_to_video', 'reference_to_video'],
      inputs: { image: { min: 0, max: 4 }, video: { min: 0, max: 1 }, audio: { min: 0, max: 1 } },
      resolutions: [
        { name: '720p', width: 1280, height: 720 },
        { name: '1080p', width: 1920, height: 1080 },
      ],
    })
  }
  if (normalized === 'audio') {
    return capabilitySpecJson({
      version: 1,
      capability: 'audio',
      operations: ['text_to_audio'],
    })
  }
  return capabilitySpecJson({ version: 1 })
}

export type CapabilitySpecCompatibility = 'compatible' | 'mismatch' | 'invalid'

/**
 * 切换能力时的兼容判定：
 * - JSON 非法 → invalid（保留原文，不自动改）；
 * - 规格未声明 capability 或与目标能力一致 → compatible；
 * - 规格声明了其它能力 → mismatch（提示可显式套用模板）。
 */
export function capabilitySpecCompatibility(
  raw: string | undefined,
  nextCapability: string,
): CapabilitySpecCompatibility {
  const parsed = parseCapabilitySpecJson(raw)
  if (!parsed.ok) return 'invalid'
  const declared = (parsed.spec.capability ?? '').trim().toLowerCase()
  if (declared === '') return 'compatible'
  return declared === nextCapability.trim().toLowerCase() ? 'compatible' : 'mismatch'
}

// ---------------------------------------------------------------------------
// 参考视频计费标记：草稿布尔 ↔ 后端 wire 字符串
// ---------------------------------------------------------------------------

/** 后端 `reference_video_billing` 字符串标记 → 草稿布尔；未识别取值按关闭处理。 */
export function referenceVideoBillingFromWire(raw: string | undefined): boolean {
  const normalized = (raw ?? '').trim().toLowerCase()
  return normalized === 'true' || normalized === '1' || normalized === 'on' || normalized === 'yes'
}

/** 草稿布尔 → 后端 wire 字符串：开启 `'true'`，关闭空串（随 omitempty 省略，后端零值即关闭）。 */
export function referenceVideoBillingToWire(enabled: boolean): string {
  return enabled ? 'true' : ''
}

// ---------------------------------------------------------------------------
// 表单草稿
// ---------------------------------------------------------------------------

export interface ChannelModelFormDraft {
  channelId: string
  modelKey: string
  providerModelKey: string
  displayName: string
  channelLabel: string
  description: string
  icon: string
  tags: ModelTagDraft[]
  capability: string
  protocol: string
  billingMode: string
  unitPrice: string
  inputPrice: string
  outputPrice: string
  cachedPrice: string
  cacheWritePrice: string
  referenceVideoBilling: boolean
  priceConfigured: boolean
  priceCurrency: string
  capabilityVersion: number
  catalogModelKey: string
  capabilityConfigJson: string
  enabled: boolean
  sortOrder: string
}

/** 新建草稿：价格列从 0 积分起步，能力默认文本（仍须显式选择协议），币种默认 credits。 */
export function newChannelModelDraft(channelId = ''): ChannelModelFormDraft {
  return {
    channelId,
    modelKey: '',
    providerModelKey: '',
    displayName: '',
    channelLabel: '',
    description: '',
    icon: '',
    tags: [],
    capability: 'text',
    protocol: '',
    billingMode: DEFAULT_BILLING_MODE,
    unitPrice: '0',
    inputPrice: '0',
    outputPrice: '0',
    cachedPrice: '0',
    cacheWritePrice: '0',
    referenceVideoBilling: false,
    priceConfigured: false,
    priceCurrency: DEFAULT_PRICE_CURRENCY,
    capabilityVersion: 0,
    catalogModelKey: '',
    capabilityConfigJson: '',
    enabled: true,
    sortOrder: '0',
  }
}

/** 既有记录 → 编辑草稿：保留 channelId / modelKey；五项价格按积分回填。 */
export function channelModelDraftFromRecord(record: AdminChannelModelRecord): ChannelModelFormDraft {
  const billingMode = record.billingMode.trim()
  return {
    channelId: record.channelId,
    modelKey: record.modelKey,
    providerModelKey: record.providerModelKey,
    displayName: record.displayName,
    channelLabel: record.channelLabel,
    description: record.description,
    icon: record.icon,
    tags: modelTagsFromList(record.tags),
    capability: record.capability,
    protocol: record.protocol,
    billingMode: isBillingMode(billingMode) ? billingMode : DEFAULT_BILLING_MODE,
    unitPrice: creditInputFromMicrocredits(record.unitPriceMicrocredits),
    inputPrice: creditInputFromMicrocredits(record.inputTokenPriceMicrocredits),
    outputPrice: creditInputFromMicrocredits(record.outputTokenPriceMicrocredits),
    cachedPrice: creditInputFromMicrocredits(record.cachedTokenPriceMicrocredits),
    cacheWritePrice: creditInputFromMicrocredits(record.cacheWriteTokenPriceMicrocredits),
    referenceVideoBilling: record.capability === 'video' && referenceVideoBillingFromWire(record.referenceVideoBilling),
    priceConfigured: record.priceConfigured,
    priceCurrency: record.priceCurrency?.trim() || DEFAULT_PRICE_CURRENCY,
    capabilityVersion: record.capabilityVersion ?? 0,
    catalogModelKey: record.catalogModelKey ?? '',
    capabilityConfigJson:
      record.capabilityConfig && Object.keys(record.capabilityConfig).length > 0
        ? JSON.stringify(record.capabilityConfig, null, 2)
        : '',
    enabled: record.enabled,
    sortOrder: String(record.sortOrder),
  }
}

/**
 * 复制草稿：清空 modelKey 与 providerModelKey（新建链路不携带源标识），
 * 其它展示字段 / 能力 / 协议 / 价格 / 标签原样保留便于微调；id 永不出现在草稿里。
 */
export function channelModelCopyDraft(record: AdminChannelModelRecord): ChannelModelFormDraft {
  return {
    ...channelModelDraftFromRecord(record),
    modelKey: '',
    providerModelKey: '',
  }
}

/** 提交时携带的模型 id：仅编辑模式且存在既有记录时传，新建 / 复制一律不传。 */
export function channelModelSubmitId(
  mode: 'create' | 'edit' | 'copy',
  initial: AdminChannelModelRecord | null,
): string | undefined {
  return mode === 'edit' && initial ? initial.id : undefined
}

// ---------------------------------------------------------------------------
// 草稿 → 写 payload（分类化校验）
// ---------------------------------------------------------------------------

export type ChannelModelFormField =
  | 'channelId'
  | 'modelKey'
  | 'displayName'
  | 'channelLabel'
  | 'description'
  | 'capability'
  | 'protocol'
  | 'billingMode'
  | 'sortOrder'
  | 'tags'
  | 'unitPrice'
  | 'inputPrice'
  | 'outputPrice'
  | 'cachedPrice'
  | 'cacheWritePrice'
  | 'capabilityConfigJson'

export type ChannelModelFormErrorReason =
  | 'channel_required'
  | 'model_key_required'
  | 'display_name_required'
  | 'capability_required'
  | 'capability_invalid'
  | 'protocol_required'
  | 'protocol_unsupported'
  | 'billing_mode_invalid'
  | 'sort_order_invalid'
  | 'channel_label_too_long'
  | 'description_too_long'
  | 'tag_too_many'
  | 'tag_text_empty'
  | 'tag_text_too_long'
  | 'tag_duplicate'
  | 'tag_color_invalid'
  | 'price_empty'
  | 'price_nan'
  | 'price_negative'
  | 'price_too_precise'
  | 'price_out_of_range'
  | 'capability_config_invalid_json'
  | 'capability_config_invalid_shape'
  | 'capability_config_invalid_field'

export interface ChannelModelFormError {
  field: ChannelModelFormField
  reason: ChannelModelFormErrorReason
  /** 能力规格字段路径 / 标签下标等定位信息。 */
  detail?: string
}

export type ChannelModelFormResult =
  | { ok: true; input: ChannelModelWriteInput }
  | { ok: false; errors: ChannelModelFormError[] }

const TAG_ERROR_REASONS: Record<ModelTagErrorReason, ChannelModelFormErrorReason> = {
  too_many: 'tag_too_many',
  text_empty: 'tag_text_empty',
  text_too_long: 'tag_text_too_long',
  duplicate: 'tag_duplicate',
  color_invalid: 'tag_color_invalid',
}

function priceErrorReason(reason: PriceInputReason): ChannelModelFormErrorReason {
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

const PRICE_INPUT_FIELDS: ReadonlyArray<{
  field: 'unitPrice' | 'inputPrice' | 'outputPrice' | 'cachedPrice' | 'cacheWritePrice'
  payload: keyof Pick<
    ChannelModelWriteInput,
    | 'unitPriceMicrocredits'
    | 'inputTokenPriceMicrocredits'
    | 'outputTokenPriceMicrocredits'
    | 'cachedTokenPriceMicrocredits'
    | 'cacheWriteTokenPriceMicrocredits'
  >
}> = [
  { field: 'unitPrice', payload: 'unitPriceMicrocredits' },
  { field: 'inputPrice', payload: 'inputTokenPriceMicrocredits' },
  { field: 'outputPrice', payload: 'outputTokenPriceMicrocredits' },
  { field: 'cachedPrice', payload: 'cachedTokenPriceMicrocredits' },
  { field: 'cacheWritePrice', payload: 'cacheWriteTokenPriceMicrocredits' },
]

const CAPABILITY_CONFIG_ERROR_REASONS: Record<CapabilitySpecErrorReason, ChannelModelFormErrorReason> = {
  invalid_json: 'capability_config_invalid_json',
  invalid_shape: 'capability_config_invalid_shape',
  invalid_field: 'capability_config_invalid_field',
}

/**
 * 草稿 → `ChannelModelWriteInput`。全部校验通过才产出 payload；
 * 失败返回全部错误（不仅首个），调用方按 field 定位、按 reason 取分类文案。
 *
 * `options.protocols` 非空时额外校验协议属于当前能力且已启用；
 * 目录为空（加载失败 / 尚未到达）时只做「协议必填」校验，不伪造不可用结论。
 */
export function channelModelPayloadFromDraft(
  draft: ChannelModelFormDraft,
  options?: { protocols?: readonly ProtocolMetadataDTO[] },
): ChannelModelFormResult {
  const errors: ChannelModelFormError[] = []

  const channelId = draft.channelId.trim()
  if (channelId === '') errors.push({ field: 'channelId', reason: 'channel_required' })

  const modelKey = draft.modelKey.trim()
  if (modelKey === '') errors.push({ field: 'modelKey', reason: 'model_key_required' })

  const displayName = draft.displayName.trim()
  if (displayName === '') errors.push({ field: 'displayName', reason: 'display_name_required' })

  const capability = draft.capability.trim()
  if (capability === '') {
    errors.push({ field: 'capability', reason: 'capability_required' })
  } else if (!isModelCapability(capability)) {
    errors.push({ field: 'capability', reason: 'capability_invalid' })
  }

  const protocol = draft.protocol.trim()
  if (protocol === '') {
    errors.push({ field: 'protocol', reason: 'protocol_required' })
  } else {
    const catalog = options?.protocols ?? []
    if (catalog.length > 0) {
      const matched = catalog.find((item) => item.id === protocol)
      const supported =
        matched !== undefined &&
        matched.enabled &&
        (capability === '' || matched.categories.includes(capability))
      if (!supported) errors.push({ field: 'protocol', reason: 'protocol_unsupported' })
    }
  }

  const billingMode = draft.billingMode.trim() || DEFAULT_BILLING_MODE
  if (!isBillingMode(billingMode)) errors.push({ field: 'billingMode', reason: 'billing_mode_invalid' })

  const channelLabel = draft.channelLabel.trim()
  if (channelLabel.length > MAX_CHANNEL_LABEL_LENGTH) {
    errors.push({ field: 'channelLabel', reason: 'channel_label_too_long' })
  }

  const description = draft.description.trim()
  if (description.length > MAX_DESCRIPTION_LENGTH) {
    errors.push({ field: 'description', reason: 'description_too_long' })
  }

  const tagIssue = modelTagsError(draft.tags)
  if (tagIssue !== null) {
    errors.push({ field: 'tags', reason: TAG_ERROR_REASONS[tagIssue.reason], detail: String(tagIssue.index) })
  }

  const sortText = draft.sortOrder.trim()
  let sortOrder = 0
  if (sortText !== '') {
    if (!/^-?\d+$/.test(sortText) || !Number.isSafeInteger(Number(sortText))) {
      errors.push({ field: 'sortOrder', reason: 'sort_order_invalid' })
    } else {
      sortOrder = Number(sortText)
    }
  }

  const prices = new Map<string, number>()
  for (const item of PRICE_INPUT_FIELDS) {
    const parsed = parseCreditInput(draft[item.field])
    if (!parsed.ok) {
      errors.push({ field: item.field, reason: priceErrorReason(parsed.reason) })
      continue
    }
    prices.set(item.payload, parsed.microcredits)
  }

  const configParsed = parseCapabilitySpecJson(draft.capabilityConfigJson)
  if (!configParsed.ok) {
    errors.push({
      field: 'capabilityConfigJson',
      reason: CAPABILITY_CONFIG_ERROR_REASONS[configParsed.reason],
      ...(configParsed.field !== undefined ? { detail: configParsed.field } : {}),
    })
  }

  if (errors.length > 0) return { ok: false, errors }

  const capabilityConfig = configParsed.ok ? (configParsed.spec as Record<string, unknown>) : {}
  const referenceVideoBilling =
    capability === 'video' && draft.referenceVideoBilling ? referenceVideoBillingToWire(true) : ''

  return {
    ok: true,
    input: {
      channelId,
      modelKey,
      providerModelKey: draft.providerModelKey.trim(),
      displayName,
      channelLabel,
      tags: modelTagsToList(draft.tags),
      description,
      sortOrder,
      icon: draft.icon.trim(),
      capability,
      protocol,
      billingMode,
      unitPriceMicrocredits: prices.get('unitPriceMicrocredits') ?? 0,
      inputTokenPriceMicrocredits: prices.get('inputTokenPriceMicrocredits') ?? 0,
      outputTokenPriceMicrocredits: prices.get('outputTokenPriceMicrocredits') ?? 0,
      cachedTokenPriceMicrocredits: prices.get('cachedTokenPriceMicrocredits') ?? 0,
      cacheWriteTokenPriceMicrocredits: prices.get('cacheWriteTokenPriceMicrocredits') ?? 0,
      priceConfigured: draft.priceConfigured,
      capabilityConfig,
      enabled: draft.enabled,
      priceCurrency: draft.priceCurrency.trim() || DEFAULT_PRICE_CURRENCY,
      capabilityVersion: Number.isSafeInteger(draft.capabilityVersion) && draft.capabilityVersion >= 0
        ? draft.capabilityVersion
        : 0,
      catalogModelKey: draft.catalogModelKey.trim(),
      referenceVideoBilling,
    },
  }
}

const FORM_ERROR_KEYS: Record<ChannelModelFormErrorReason, MessageKey> = {
  channel_required: 'admin.channelWorkspace.modelForm.channelRequired',
  model_key_required: 'admin.channelWorkspace.modelForm.modelKeyRequired',
  display_name_required: 'admin.channelWorkspace.modelForm.displayNameRequired',
  capability_required: 'admin.channelWorkspace.modelForm.capabilityRequired',
  capability_invalid: 'admin.channelWorkspace.modelForm.error.capabilityInvalid',
  protocol_required: 'admin.channelWorkspace.modelForm.error.protocolRequired',
  protocol_unsupported: 'admin.channelWorkspace.modelForm.error.protocolUnsupported',
  billing_mode_invalid: 'admin.channelWorkspace.modelForm.error.billingModeInvalid',
  sort_order_invalid: 'admin.channelWorkspace.modelForm.error.sortOrderInvalid',
  channel_label_too_long: 'admin.channelWorkspace.modelForm.error.channelLabelTooLong',
  description_too_long: 'admin.channelWorkspace.modelForm.error.descriptionTooLong',
  tag_too_many: 'admin.channelWorkspace.modelForm.error.tagTooMany',
  tag_text_empty: 'admin.channelWorkspace.modelForm.error.tagTextEmpty',
  tag_text_too_long: 'admin.channelWorkspace.modelForm.error.tagTextTooLong',
  tag_duplicate: 'admin.channelWorkspace.modelForm.error.tagDuplicate',
  tag_color_invalid: 'admin.channelWorkspace.modelForm.error.tagColorInvalid',
  price_empty: 'admin.channelWorkspace.modelForm.error.priceEmpty',
  price_nan: 'admin.channelWorkspace.modelForm.error.priceNan',
  price_negative: 'admin.channelWorkspace.modelForm.error.priceNegative',
  price_too_precise: 'admin.channelWorkspace.modelForm.error.priceTooPrecise',
  price_out_of_range: 'admin.channelWorkspace.modelForm.error.priceOutOfRange',
  capability_config_invalid_json: 'admin.channelWorkspace.modelForm.error.capabilityConfigInvalidJson',
  capability_config_invalid_shape: 'admin.channelWorkspace.modelForm.error.capabilityConfigInvalidShape',
  capability_config_invalid_field: 'admin.channelWorkspace.modelForm.error.capabilityConfigInvalidField',
}

/** 分类化错误 reason → i18n key（唯一映射；译文在 messages）。 */
export function channelModelFormErrorKey(reason: ChannelModelFormErrorReason): MessageKey {
  return FORM_ERROR_KEYS[reason]
}
