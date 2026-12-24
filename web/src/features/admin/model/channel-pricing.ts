/**
 * 渠道定价档纯计算（无 IO、无 React、无译文本体）。
 *
 * 金额口径与 provider-catalog-pricing 一致：1 积分 = 1 元 = 1_000_000 microcredits；
 * 定价档的单价（按次 / 按秒）与 Token 价（每百万 Token）在后端均以 microcredits 存储，
 * 展示只做 microcredits → 积分换算。成本列不在后端 PriceTier 合同中，
 * 加价率 / 售价派生返回分类化结果（cost_unavailable 等），不伪造 UI 数据。
 * 标签只导出 i18n key，文案本体在 messages/{locale}.ts。
 */

import type { MessageKey } from '@/i18n'
import type { AdminPriceTierRecord } from './types'
import { applyMarkup, formatCredits, validMarkup } from './provider-catalog-pricing'

export const MICROCREDITS_PER_CREDIT = 1_000_000
export const MAX_PRICE_CREDITS = 1_000_000
export const MAX_PRICE_MICROCREDITS = MAX_PRICE_CREDITS * MICROCREDITS_PER_CREDIT
export const MAX_MARKUP_PERCENT = 1000
export const PRICE_INPUT_MAX_DECIMALS = 6

export const BILLING_MODES = ['fixed_request', 'per_second', 'token'] as const
export type BillingMode = (typeof BILLING_MODES)[number]

export function isBillingMode(value: string): value is BillingMode {
  return (BILLING_MODES as readonly string[]).includes(value)
}

export function billingModeLabelKey(mode: string): MessageKey {
  const normalized = mode.trim().toLowerCase()
  if (normalized === 'per_second') return 'admin.channelWorkspace.tier.billingMode.perSecond'
  if (normalized === 'token') return 'admin.channelWorkspace.tier.billingMode.token'
  return 'admin.channelWorkspace.tier.billingMode.fixedRequest'
}

// ---------------------------------------------------------------------------
// 金额展示与输入解析（microcredits ↔ 积分）
// ---------------------------------------------------------------------------

function validMicrocredits(value: number | null | undefined): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0
}

/** microcredits → 积分展示；非法值占位 `—`。 */
export function formatCreditAmount(microcredits: number | null | undefined, locale: string): string {
  if (!validMicrocredits(microcredits)) return '—'
  return formatCredits(microcredits, locale)
}

/** Token 价展示：后端 token 列本身即「每百万 Token」的 microcredits 价，只做积分换算。 */
export function formatTokenPricePerMillion(microcredits: number | null | undefined, locale: string): string {
  return formatCreditAmount(microcredits, locale)
}

/** 加价率展示；非法值占位 `—`。 */
export function formatMarkupPercent(percent: number | null | undefined, locale: string): string {
  if (typeof percent !== 'number' || !Number.isFinite(percent)) return '—'
  return `${new Intl.NumberFormat(locale, { maximumFractionDigits: 2 }).format(percent)}%`
}

/** 积分输入框原文 → microcredits，按原因分类失败。 */
export type PriceInputReason = 'empty' | 'nan' | 'negative' | 'too_precise' | 'out_of_range'
export type PriceInputResult =
  | { ok: true; microcredits: number }
  | { ok: false; reason: PriceInputReason }

/** 严格十进制输入（最多 6 位小数、非负、≤ 1,000,000 积分）；不接受科学计数法 / Infinity / NaN。 */
export function parseCreditInput(raw: string): PriceInputResult {
  const text = raw.trim()
  if (text === '') return { ok: false, reason: 'empty' }
  if (!/^[+-]?(?:\d+(?:\.\d*)?|\.\d+)$/.test(text)) return { ok: false, reason: 'nan' }
  if (text.startsWith('-') && /[1-9]/.test(text)) return { ok: false, reason: 'negative' }
  const unsigned = text.replace(/^[+-]/, '')
  const dot = unsigned.indexOf('.')
  const integerText = dot === -1 ? unsigned : unsigned.slice(0, dot) || '0'
  const fractionText = dot === -1 ? '' : unsigned.slice(dot + 1)
  if (fractionText.length > PRICE_INPUT_MAX_DECIMALS) return { ok: false, reason: 'too_precise' }
  if (integerText.length > 7) return { ok: false, reason: 'out_of_range' }
  const microcredits = BigInt(integerText) * BigInt(MICROCREDITS_PER_CREDIT) +
    BigInt(fractionText.padEnd(PRICE_INPUT_MAX_DECIMALS, '0'))
  if (microcredits > BigInt(MAX_PRICE_MICROCREDITS)) return { ok: false, reason: 'out_of_range' }
  return { ok: true, microcredits: Number(microcredits) }
}

/** microcredits → 积分输入框原文（最多 6 位小数，去尾随 0）；非法值返回空串。 */
export function creditInputFromMicrocredits(microcredits: number | null | undefined): string {
  if (!validMicrocredits(microcredits)) return ''
  const value = BigInt(microcredits)
  const whole = value / BigInt(MICROCREDITS_PER_CREDIT)
  const fraction = String(value % BigInt(MICROCREDITS_PER_CREDIT))
    .padStart(PRICE_INPUT_MAX_DECIMALS, '0')
    .replace(/0+$/, '')
  return fraction ? `${whole}.${fraction}` : `${whole}`
}

// ---------------------------------------------------------------------------
// 加价率 / 售价 / 成本派生（成本缺失时显式失败）
// ---------------------------------------------------------------------------

export type PricingCalcReason =
  | 'cost_unavailable'
  | 'invalid_price'
  | 'zero_cost'
  | 'invalid_markup'
  | 'out_of_range'

export type MarkupOutcome =
  | { ok: true; percent: number }
  | { ok: false; reason: PricingCalcReason }

export type SaleOutcome =
  | { ok: true; microcredits: number }
  | { ok: false; reason: PricingCalcReason }

/**
 * 加价率 = (售价 − 成本) ÷ 成本。任一价格缺失归 `cost_unavailable`（后端 PriceTier 不含成本列）。
 */
export function markupPercentFromPrices(
  costMicrocredits: number | null | undefined,
  saleMicrocredits: number | null | undefined,
): MarkupOutcome {
  if (costMicrocredits === null || costMicrocredits === undefined) return { ok: false, reason: 'cost_unavailable' }
  if (saleMicrocredits === null || saleMicrocredits === undefined) return { ok: false, reason: 'cost_unavailable' }
  if (!validMicrocredits(costMicrocredits) || !validMicrocredits(saleMicrocredits)) {
    return { ok: false, reason: 'invalid_price' }
  }
  if (costMicrocredits === 0) return { ok: false, reason: 'zero_cost' }
  return { ok: true, percent: ((saleMicrocredits - costMicrocredits) * 100) / costMicrocredits }
}

/** 售价 = 成本 × (1 + 加价率)，向上取整到 microcredits（与后端 ApplyMarkup 同口径）。 */
export function saleFromCostMarkup(
  costMicrocredits: number | null | undefined,
  markupPercent: number | null | undefined,
): SaleOutcome {
  if (costMicrocredits === null || costMicrocredits === undefined) return { ok: false, reason: 'cost_unavailable' }
  if (!validMicrocredits(costMicrocredits) || costMicrocredits > MAX_PRICE_MICROCREDITS) {
    return { ok: false, reason: 'invalid_price' }
  }
  if (!validMarkup(markupPercent)) return { ok: false, reason: 'invalid_markup' }
  const sale = applyMarkup(costMicrocredits, markupPercent)
  if (!Number.isSafeInteger(sale) || sale > MAX_PRICE_MICROCREDITS) {
    return { ok: false, reason: 'out_of_range' }
  }
  return { ok: true, microcredits: sale }
}

// ---------------------------------------------------------------------------
// 展示标签：价格行 / 规格摘要
// ---------------------------------------------------------------------------

export type TierPriceField =
  | 'unitPriceMicrocredits'
  | 'inputTokenPriceMicrocredits'
  | 'outputTokenPriceMicrocredits'
  | 'cachedTokenPriceMicrocredits'
  | 'cacheWriteTokenPriceMicrocredits'
  | 'referenceVideoUnitPriceMicrocredits'
  | 'referenceVideoOutputTokenPriceMicrocredits'

export type TierPriceUnit = 'per_request' | 'per_second' | 'per_million_tokens' | 'per_million_video_tokens'

export interface TierPriceLine {
  field: TierPriceField
  labelKey: MessageKey
  unit: TierPriceUnit
  unitKey: MessageKey
  microcredits: number
  /** 带参考视频的专用价格行。 */
  reference: boolean
}

export function priceUnitLabelKey(unit: TierPriceUnit): MessageKey {
  switch (unit) {
    case 'per_second':
      return 'admin.channelWorkspace.tier.unit.perSecond'
    case 'per_million_tokens':
      return 'admin.channelWorkspace.tier.unit.perMillionTokens'
    case 'per_million_video_tokens':
      return 'admin.channelWorkspace.tier.unit.perMillionVideoTokens'
    default:
      return 'admin.channelWorkspace.tier.unit.perRequest'
  }
}

type TierPriceSource = Pick<AdminPriceTierRecord, TierPriceField | 'billingMode'>

/**
 * 一个价格档需要展示的售价行：按计费模式与模型能力派生，参考视频价仅在存在时追加。
 * 非 token 档按次 / 按秒；token 档视频只看输出价，其余能力看四列。
 */
export function tierPriceLines(tier: TierPriceSource, capability: string): TierPriceLine[] {
  const mode = tier.billingMode.trim().toLowerCase()
  const lines: TierPriceLine[] = []
  if (mode === 'token') {
    if (capability === 'video') {
      lines.push({
        field: 'outputTokenPriceMicrocredits',
        labelKey: 'admin.channelWorkspace.tier.price.videoToken',
        unit: 'per_million_video_tokens',
        unitKey: priceUnitLabelKey('per_million_video_tokens'),
        microcredits: tier.outputTokenPriceMicrocredits,
        reference: false,
      })
    } else {
      lines.push(
        {
          field: 'inputTokenPriceMicrocredits',
          labelKey: 'admin.channelWorkspace.tier.price.inputToken',
          unit: 'per_million_tokens',
          unitKey: priceUnitLabelKey('per_million_tokens'),
          microcredits: tier.inputTokenPriceMicrocredits,
          reference: false,
        },
        {
          field: 'outputTokenPriceMicrocredits',
          labelKey: 'admin.channelWorkspace.tier.price.outputToken',
          unit: 'per_million_tokens',
          unitKey: priceUnitLabelKey('per_million_tokens'),
          microcredits: tier.outputTokenPriceMicrocredits,
          reference: false,
        },
        {
          field: 'cachedTokenPriceMicrocredits',
          labelKey: 'admin.channelWorkspace.tier.price.cachedToken',
          unit: 'per_million_tokens',
          unitKey: priceUnitLabelKey('per_million_tokens'),
          microcredits: tier.cachedTokenPriceMicrocredits,
          reference: false,
        },
        {
          field: 'cacheWriteTokenPriceMicrocredits',
          labelKey: 'admin.channelWorkspace.tier.price.cacheWriteToken',
          unit: 'per_million_tokens',
          unitKey: priceUnitLabelKey('per_million_tokens'),
          microcredits: tier.cacheWriteTokenPriceMicrocredits,
          reference: false,
        },
      )
    }
    if (tier.referenceVideoOutputTokenPriceMicrocredits > 0) {
      const unit: TierPriceUnit = capability === 'video' ? 'per_million_video_tokens' : 'per_million_tokens'
      lines.push({
        field: 'referenceVideoOutputTokenPriceMicrocredits',
        labelKey: 'admin.channelWorkspace.tier.price.referenceToken',
        unit,
        unitKey: priceUnitLabelKey(unit),
        microcredits: tier.referenceVideoOutputTokenPriceMicrocredits,
        reference: true,
      })
    }
    return lines
  }
  const perSecond = mode === 'per_second'
  const unit: TierPriceUnit = perSecond ? 'per_second' : 'per_request'
  lines.push({
    field: 'unitPriceMicrocredits',
    labelKey: perSecond
      ? 'admin.channelWorkspace.tier.price.perSecond'
      : 'admin.channelWorkspace.tier.price.perRequest',
    unit,
    unitKey: priceUnitLabelKey(unit),
    microcredits: tier.unitPriceMicrocredits,
    reference: false,
  })
  if (perSecond && tier.referenceVideoUnitPriceMicrocredits > 0) {
    lines.push({
      field: 'referenceVideoUnitPriceMicrocredits',
      labelKey: 'admin.channelWorkspace.tier.price.referencePerSecond',
      unit,
      unitKey: priceUnitLabelKey(unit),
      microcredits: tier.referenceVideoUnitPriceMicrocredits,
      reference: true,
    })
  }
  return lines
}

function specificSpecValue(value: unknown): string {
  const text = typeof value === 'string' || typeof value === 'number' ? String(value).trim() : ''
  return text && text !== '*' ? text : ''
}

/**
 * 定价档规格摘要片段（选择器 JSON 与扁平列的只读投影）。
 * 选择器 JSON 无法解析时退回扁平列；未知字段值原样展示，不猜测语义。
 */
export function tierSpecParts(tier: AdminPriceTierRecord): string[] {
  let selector: Record<string, unknown> = {}
  if (tier.selector) {
    try {
      const parsed: unknown = JSON.parse(tier.selector)
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        selector = parsed as Record<string, unknown>
      }
    } catch {
      selector = {}
    }
  }
  const parts = [
    specificSpecValue(selector.resolution) || specificSpecValue(tier.resolution),
    specificSpecValue(selector.videoSeconds) || (tier.videoSeconds > 0 ? String(tier.videoSeconds) : ''),
    specificSpecValue(selector.providerModelKey) || specificSpecValue(tier.providerModelKey),
    specificSpecValue(selector.billingMode) || specificSpecValue(tier.billingMode),
    specificSpecValue(selector.referenceSeconds),
  ].filter(Boolean)
  const attributes = selector.attributes
  if (attributes && typeof attributes === 'object' && !Array.isArray(attributes)) {
    for (const [name, value] of Object.entries(attributes as Record<string, unknown>).sort(([a], [b]) =>
      a < b ? -1 : a > b ? 1 : 0,
    )) {
      const text = specificSpecValue(value)
      if (text) parts.push(`${name}=${text}`)
    }
  }
  return parts
}

/** 价格档规格标签：`tierSpecParts` 以 ` / ` 连接；空规格返回空串由调用方补默认文案。 */
export function tierSpecLabel(tier: AdminPriceTierRecord): string {
  return tierSpecParts(tier).join(' / ')
}
