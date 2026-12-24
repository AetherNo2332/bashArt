/**
 * 服务商目录向导纯函数：过滤 / 加价换算 / 价格档投影。
 *
 * 换算口径与后端 `providercatalog.ApplyMarkup` 一致：
 * 成本以 microcredits（1 积分 = 1_000_000 microcredits，1 元 = 1 积分）表达，
 * 售价 = 成本 × (1 + 加价率)，向上取整到 microcredits。
 * 本文件无 IO、无 React、无中文文案；价格项标签由 model/labels 唯一持有。
 */

import type {
  AdminProviderCatalogPriceTier,
  AdminProviderCatalogProvider,
  AdminProviderCatalogTag,
} from './types'

export interface TierPriceLine {
  labelKey: string
  cost: number
  sale: number
}

/** 输入框原文 → 数值；空串归 null，非有限数归 NaN（由 validMarkup 判错）。 */
export function parseMarkupInput(raw: string): number | null {
  const trimmed = raw.trim()
  if (trimmed === '') return null
  const value = Number(trimmed)
  return Number.isFinite(value) ? value : Number.NaN
}

/** 加价率合法范围 0–1000%，最多两位小数。 */
export function validMarkup(value: number | null | undefined): value is number {
  return (
    typeof value === 'number' &&
    Number.isFinite(value) &&
    value >= 0 &&
    value <= 1000 &&
    Math.abs(value * 100 - Math.round(value * 100)) < 1e-6
  )
}

/** 成本（microcredits）乘加价率并向上取整；非法成本归 0。 */
export function applyMarkup(cost: number, markupPercent: number): number {
  if (!Number.isSafeInteger(cost) || cost <= 0) return 0
  const basisPoints = BigInt(Math.round(markupPercent * 100))
  const numerator = BigInt(cost) * (BigInt(10_000) + basisPoints)
  const quotient = numerator / BigInt(10_000)
  return Number(numerator % BigInt(10_000) === BigInt(0) ? quotient : quotient + BigInt(1))
}

/** microcredits → 展示积分；locale 由视图层传入，不在纯函数里固定语言。 */
export function formatCredits(microcredits: number, locale: string): string {
  return new Intl.NumberFormat(locale, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 6,
  }).format(microcredits / 1_000_000)
}

/** 一个规格档需要展示的价格项；视频 token 档只有输出价。 */
export function tierPriceLines(
  capability: string,
  tier: AdminProviderCatalogPriceTier,
  markupPercent: number,
): TierPriceLine[] {
  if (tier.billingMode !== 'token') {
    const labelKey =
      tier.billingMode === 'per_second'
        ? 'admin.providerCatalog.price.perSecond'
        : 'admin.providerCatalog.price.perRequest'
    return [
      {
        labelKey,
        cost: tier.costUnitMicrocredits,
        sale: applyMarkup(tier.costUnitMicrocredits, markupPercent),
      },
    ]
  }
  if (capability === 'video') {
    return [
      {
        labelKey: 'admin.providerCatalog.price.videoToken',
        cost: tier.costOutputMicrocredits,
        sale: applyMarkup(tier.costOutputMicrocredits, markupPercent),
      },
    ]
  }
  const lines: Array<{ labelKey: string; cost: number }> = [
    { labelKey: 'admin.providerCatalog.price.inputToken', cost: tier.costInputMicrocredits },
    { labelKey: 'admin.providerCatalog.price.outputToken', cost: tier.costOutputMicrocredits },
  ]
  if (tier.costCachedMicrocredits > 0) {
    lines.push({
      labelKey: 'admin.providerCatalog.price.cachedToken',
      cost: tier.costCachedMicrocredits,
    })
  }
  return lines.map((line) => ({
    ...line,
    sale: applyMarkup(line.cost, markupPercent),
  }))
}

/** 规格档标签完全由后端 selector 声明派生，不手写第二份 key→文案清单。 */
export function tierSpecLabel(selector: Record<string, unknown> | null): string {
  const parts = Object.entries(selector ?? {})
    .filter(([, value]) => value !== null && value !== undefined && value !== '' && value !== '*')
    .map(([key, value]) => `${key}=${String(value)}`)
  return parts.length ? parts.join(' · ') : ''
}

export function hostOf(url: string): string {
  try {
    return new URL(url).host
  } catch {
    return url
  }
}

/** 关键字匹配服务商名称 / 简介 / 网址 / 推荐模型名与 model_key。 */
export function matchesProvider(provider: AdminProviderCatalogProvider, keyword: string): boolean {
  const query = keyword.trim().toLowerCase()
  if (!query) return true
  const haystack = [
    provider.name,
    provider.summary,
    provider.baseUrl,
    provider.website,
    ...provider.models.flatMap((model) => [
      model.displayName,
      model.modelKey,
      model.providerModelKey,
    ]),
  ]
    .filter(Boolean)
    .join(' ')
    .toLowerCase()
  return haystack.includes(query)
}

/** 标签过滤项从目录 tags 派生，只保留至少被一个服务商引用的标签。 */
export function usedCatalogTags(
  tags: AdminProviderCatalogTag[],
  providers: AdminProviderCatalogProvider[],
): AdminProviderCatalogTag[] {
  return tags.filter((tag) => providers.some((provider) => provider.tags.includes(tag.id)))
}

/** 按服务商 keyPattern 做本地格式提示；pattern 非法时返回 null（不据以拦截）。 */
export function keyPatternMatches(pattern: string, apiKey: string): boolean | null {
  if (!pattern || !apiKey.trim()) return null
  try {
    return new RegExp(pattern).test(apiKey.trim())
  } catch {
    return null
  }
}

/** 日期仅格式化，不含中文文案；标签与窗口说明由 model/labels + i18n 承担。 */
export function formatCatalogDate(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return new Intl.DateTimeFormat('sv-SE', {
    timeZone: 'Asia/Shanghai',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).format(date)
}

/** 到期剩余天数（向上取整）；<=0 表示已到期或永久。 */
export function promotionExpiryDays(endsAt: string, now = Date.now()): number {
  const end = new Date(endsAt).getTime()
  if (!Number.isFinite(end)) return 0
  return Math.ceil((end - now) / 86_400_000)
}
