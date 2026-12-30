/**
 * 批量调价 / 批量修改协议对话框纯逻辑（无 IO、无 React、无译文）。
 *
 * - 批量调价：三列价格各自可勾选启用；未勾选的列不下发（`AdminChannelPricePatch` 省略键），
 *   启用列复用 `channel-pricing` 的积分输入解析与 microcredits 整数换算，按字段返回分类化错误；
 * - 影响面：基于选中模型当前价格列计算真实改动模型数与逐列改动数；全部无改动时由调用方禁用提交；
 * - 批量协议：目标协议从协议目录选择，能力一致时按能力过滤目录；校验空值 / 不存在 / 停用 /
 *   能力不匹配，并计算会真实改写的模型数。
 */

import type { MessageKey } from '@/i18n'
import type { ProtocolMetadataDTO } from '@/capabilities/protocol'
import { parseCreditInput, type PriceInputReason } from './channel-pricing'
import { protocolSelectionIssue } from './protocol-catalog'
import type { AdminChannelModelRecord, AdminChannelPricePatch } from './types'

// ---------------------------------------------------------------------------
// 批量调价：草稿、校验、补丁与影响面
// ---------------------------------------------------------------------------

export const BATCH_REPRICE_FIELDS = [
  'unitPriceMicrocredits',
  'inputTokenPriceMicrocredits',
  'outputTokenPriceMicrocredits',
] as const

export type BatchPriceField = (typeof BATCH_REPRICE_FIELDS)[number]

export interface BatchPriceColumnSpec {
  field: BatchPriceField
  labelKey: MessageKey
}

/** 三列价格的展示顺序与文案 key（唯一映射；UI 只消费这份描述符）。 */
export const BATCH_PRICE_COLUMNS: readonly BatchPriceColumnSpec[] = [
  { field: 'unitPriceMicrocredits', labelKey: 'admin.channelWorkspace.batchReprice.column.unitPrice' },
  { field: 'inputTokenPriceMicrocredits', labelKey: 'admin.channelWorkspace.batchReprice.column.inputTokenPrice' },
  { field: 'outputTokenPriceMicrocredits', labelKey: 'admin.channelWorkspace.batchReprice.column.outputTokenPrice' },
]

export interface BatchPriceDraftEntry {
  /** 是否勾选「启用修改」；未勾选的列不下发。 */
  enabled: boolean
  /** 积分输入框原文；提交时统一按 `parseCreditInput` 校验并折算为 microcredits。 */
  value: string
}

export type BatchRepriceDraft = Record<BatchPriceField, BatchPriceDraftEntry>

/** 新建批量调价草稿：三列均未启用、输入为空。 */
export function emptyBatchRepriceDraft(): BatchRepriceDraft {
  return {
    unitPriceMicrocredits: { enabled: false, value: '' },
    inputTokenPriceMicrocredits: { enabled: false, value: '' },
    outputTokenPriceMicrocredits: { enabled: false, value: '' },
  }
}

/** 切换某列的「启用修改」勾选（不可变更新）。 */
export function toggleBatchPriceColumn(
  draft: BatchRepriceDraft,
  field: BatchPriceField,
  enabled: boolean,
): BatchRepriceDraft {
  return { ...draft, [field]: { ...draft[field], enabled } }
}

/** 修改某列输入原文（不可变更新）。 */
export function setBatchPriceValue(
  draft: BatchRepriceDraft,
  field: BatchPriceField,
  value: string,
): BatchRepriceDraft {
  return { ...draft, [field]: { ...draft[field], value } }
}

export type BatchRepriceErrorReason =
  | 'no_columns'
  | 'price_empty'
  | 'price_nan'
  | 'price_negative'
  | 'price_too_precise'
  | 'price_out_of_range'

export interface BatchRepriceError {
  /** null 表示整表错误（未勾选任何价格列）；有值时定位到具体价格列。 */
  field: BatchPriceField | null
  reason: BatchRepriceErrorReason
}

export type BatchRepriceBuild =
  | { ok: true; patch: AdminChannelPricePatch; fields: BatchPriceField[] }
  | { ok: false; errors: BatchRepriceError[] }

const BATCH_REPRICE_ERROR_KEYS: Record<BatchRepriceErrorReason, MessageKey> = {
  no_columns: 'admin.channelWorkspace.batchReprice.error.noColumns',
  price_empty: 'admin.channelWorkspace.batchReprice.error.priceEmpty',
  price_nan: 'admin.channelWorkspace.batchReprice.error.priceNan',
  price_negative: 'admin.channelWorkspace.batchReprice.error.priceNegative',
  price_too_precise: 'admin.channelWorkspace.batchReprice.error.priceTooPrecise',
  price_out_of_range: 'admin.channelWorkspace.batchReprice.error.priceOutOfRange',
}

/** 批量调价错误 reason → i18n key（唯一映射；文案本体在 messages）。 */
export function batchRepriceErrorKey(reason: BatchRepriceErrorReason): MessageKey {
  return BATCH_REPRICE_ERROR_KEYS[reason]
}

function repriceReasonFromInput(reason: PriceInputReason): BatchRepriceErrorReason {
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

/**
 * 草稿 → 批量调价补丁：
 * - 至少勾选一列，否则返回整表错误 `no_columns`；
 * - 仅校验并下发已勾选列，未勾选列即使有残留原文也忽略；
 * - 任一启用列解析失败即返回全部字段级错误，不产出半份补丁。
 */
export function buildBatchRepricePatch(draft: BatchRepriceDraft): BatchRepriceBuild {
  const fields = BATCH_REPRICE_FIELDS.filter((field) => draft[field].enabled)
  if (fields.length === 0) return { ok: false, errors: [{ field: null, reason: 'no_columns' }] }
  const errors: BatchRepriceError[] = []
  const patch: AdminChannelPricePatch = {}
  for (const field of fields) {
    const parsed = parseCreditInput(draft[field].value)
    if (!parsed.ok) {
      errors.push({ field, reason: repriceReasonFromInput(parsed.reason) })
      continue
    }
    patch[field] = parsed.microcredits
  }
  if (errors.length > 0) return { ok: false, errors }
  return { ok: true, patch, fields }
}

export interface BatchRepriceImpact {
  total: number
  /** 至少一列会被改写的模型数；为 0 表示全部无改动。 */
  changed: number
  /** 各价格列会被改写的模型数。 */
  perField: Record<BatchPriceField, number>
}

/** 按选中模型当前价格列计算补丁的真实影响面；省略的补丁列不参与比较。 */
export function batchRepriceImpact(
  models: readonly AdminChannelModelRecord[],
  patch: AdminChannelPricePatch,
): BatchRepriceImpact {
  const perField: Record<BatchPriceField, number> = {
    unitPriceMicrocredits: 0,
    inputTokenPriceMicrocredits: 0,
    outputTokenPriceMicrocredits: 0,
  }
  let changed = 0
  for (const model of models) {
    let modelChanged = false
    for (const field of BATCH_REPRICE_FIELDS) {
      const next = patch[field]
      if (next === undefined) continue
      if (model[field] !== next) {
        perField[field] += 1
        modelChanged = true
      }
    }
    if (modelChanged) changed += 1
  }
  return { total: models.length, changed, perField }
}

// ---------------------------------------------------------------------------
// 选中模型摘要（调价与协议对话框共用）
// ---------------------------------------------------------------------------

export interface BatchModelSummary {
  id: string
  name: string
  modelKey: string
  channelId: string
  channelName: string
  capability: string
  protocol: string
  priceConfigured: boolean
  unitPriceMicrocredits: number
  inputTokenPriceMicrocredits: number
  outputTokenPriceMicrocredits: number
}

/** 按勾选顺序解析选中模型；已不存在（被删除 / 刷新丢失）的 id 被忽略，不伪造占位。 */
export function selectBatchModels(
  models: readonly AdminChannelModelRecord[],
  ids: readonly string[],
): AdminChannelModelRecord[] {
  const byId = new Map(models.map((model) => [model.id, model]))
  const selected: AdminChannelModelRecord[] = []
  for (const id of ids) {
    const model = byId.get(id)
    if (model) selected.push(model)
  }
  return selected
}

/** 受影响模型摘要投影：展示名 / 渠道名兜底 / 当前协议与三列价格，全部来自模型真实字段。 */
export function summarizeBatchModels(models: readonly AdminChannelModelRecord[]): BatchModelSummary[] {
  return models.map((model) => ({
    id: model.id,
    name: model.displayName || model.modelKey || model.id,
    modelKey: model.modelKey,
    channelId: model.channelId,
    channelName: model.channelName || model.channelId,
    capability: model.capability,
    protocol: model.protocol,
    priceConfigured: model.priceConfigured,
    unitPriceMicrocredits: model.unitPriceMicrocredits,
    inputTokenPriceMicrocredits: model.inputTokenPriceMicrocredits,
    outputTokenPriceMicrocredits: model.outputTokenPriceMicrocredits,
  }))
}

// ---------------------------------------------------------------------------
// 批量修改协议：能力作用域、目标校验与影响面
// ---------------------------------------------------------------------------

export interface BatchProtocolCapability {
  /** 全部选中模型共享同一非空能力时返回该能力；能力不一致、缺失或无模型时为空串。 */
  capability: string
  /** 选中模型的能力集合不一致（含缺失能力）。 */
  mixed: boolean
}

/** 批量修改协议的能力作用域：能力一致时协议目录按能力过滤，不一致时展示全部已启用协议。 */
export function batchProtocolCapability(
  models: readonly AdminChannelModelRecord[],
): BatchProtocolCapability {
  if (models.length === 0) return { capability: '', mixed: false }
  const values = new Set(models.map((model) => model.capability.trim().toLowerCase()))
  if (values.has('')) {
    return { capability: '', mixed: values.size > 1 }
  }
  if (values.size === 1) {
    const [only] = [...values]
    return { capability: only ?? '', mixed: false }
  }
  return { capability: '', mixed: true }
}

export type BatchProtocolErrorReason =
  | 'no_models'
  | 'protocol_empty'
  | 'protocol_not_found'
  | 'protocol_disabled'
  | 'capability_mismatch'

export type BatchProtocolValidation =
  | { ok: true; protocol: string }
  | { ok: false; reason: BatchProtocolErrorReason }

const BATCH_PROTOCOL_ERROR_KEYS: Record<BatchProtocolErrorReason, MessageKey> = {
  no_models: 'admin.channelWorkspace.batchProtocol.error.noModels',
  protocol_empty: 'admin.channelWorkspace.batchProtocol.error.empty',
  protocol_not_found: 'admin.channelWorkspace.batchProtocol.error.notFound',
  protocol_disabled: 'admin.channelWorkspace.batchProtocol.error.disabled',
  capability_mismatch: 'admin.channelWorkspace.batchProtocol.error.capabilityMismatch',
}

/** 批量协议错误 reason → i18n key（唯一映射；文案本体在 messages）。 */
export function batchProtocolErrorKey(reason: BatchProtocolErrorReason): MessageKey {
  return BATCH_PROTOCOL_ERROR_KEYS[reason]
}

/**
 * 目标协议校验：
 * - 无选中模型 → `no_models`；协议 id 为空 / 全空白 → `protocol_empty`；
 * - 能力一致时按 `protocolSelectionIssue` 判不存在 / 已停用 / 不支持当前能力；
 * - 目录为空（加载失败 / 尚未到达）时只校验非空，不伪造"协议不存在"结论。
 */
export function validateBatchProtocol(
  models: readonly AdminChannelModelRecord[],
  protocols: readonly ProtocolMetadataDTO[],
  protocolId: string,
): BatchProtocolValidation {
  if (models.length === 0) return { ok: false, reason: 'no_models' }
  const id = protocolId.trim()
  const issue = protocolSelectionIssue(protocols, batchProtocolCapability(models).capability, id)
  if (issue === 'empty') return { ok: false, reason: 'protocol_empty' }
  if (issue === 'not_found') return { ok: false, reason: 'protocol_not_found' }
  if (issue === 'disabled') return { ok: false, reason: 'protocol_disabled' }
  if (issue === 'capability_mismatch') return { ok: false, reason: 'capability_mismatch' }
  return { ok: true, protocol: id }
}

export interface BatchProtocolImpact {
  total: number
  /** 当前协议与目标协议不同的模型数；目标为空时恒为 0。 */
  changed: number
}

/** 按选中模型当前协议计算批量改协议的真实影响面。 */
export function batchProtocolImpact(
  models: readonly AdminChannelModelRecord[],
  protocolId: string,
): BatchProtocolImpact {
  const target = protocolId.trim()
  if (target === '') return { total: models.length, changed: 0 }
  return {
    total: models.length,
    changed: models.filter((model) => model.protocol.trim() !== target).length,
  }
}
