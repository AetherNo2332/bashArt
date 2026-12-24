/**
 * 渠道工作区与全渠道模型面板的纯求值（无 IO、无 React、无译文）。
 *
 * 只回答「如何筛选 / 排序 / 归一展示值」；健康数字全部来自服务端读时聚合，
 * 本文件不重算健康、不推算成本价、不凭空补默认值。
 */

import type {
  AdminChannelHealth,
  AdminChannelModelHealth,
  AdminChannelModelRecord,
  AdminChannelRecord,
  AdminPriceTierRecord,
  AdminRow,
} from './types'

export type ChannelWorkspaceView = 'channels' | 'models'
export type ChannelStatusFilter = 'all' | 'enabled' | 'disabled'
export type ModelStatusFilter = 'all' | 'enabled' | 'disabled' | 'unhealthy'
export type CapabilityFilter = 'all' | 'text' | 'image' | 'video' | 'audio'
export type HealthTone = 'success' | 'warning' | 'danger' | 'neutral'

export const MAX_BATCH_SELECTION = 100
export const ALL_MODELS_PAGE_SIZE = 50
export const UNHEALTHY_RATE_THRESHOLD = 0.8
export const CAPABILITY_OPTIONS: readonly CapabilityFilter[] = [
  'all',
  'text',
  'image',
  'video',
  'audio',
]

/** AdminRow → 渠道工作区强类型投影；空值按域类型归一，不伪造服务端事实。 */
export function channelFromRow(row: AdminRow): AdminChannelRecord {
  return {
    id: String(row.id ?? ''),
    name: String(row.name ?? ''),
    baseUrl: String(row.baseUrl ?? ''),
    apiFormat: String(row.apiFormat ?? ''),
    concurrencyLimit: Number(row.concurrencyLimit ?? 0),
    proxyUrl: String(row.proxyUrl ?? ''),
    catalogProviderId: String(row.catalogProviderId ?? ''),
    enabled: row.enabled === true,
    sortOrder: Number(row.sortOrder ?? 0),
    revision: Number(row.revision ?? 0),
    updatedAt: String(row.time ?? ''),
  }
}

/** AdminRow → 渠道模型工作区强类型投影。 */
export function channelModelFromRow(row: AdminRow): AdminChannelModelRecord {
  return {
    id: String(row.id ?? ''),
    channelId: String(row.channelId ?? ''),
    channelName: String(row.channelName ?? ''),
    channelEnabled: row.channelEnabled === true,
    modelKey: String(row.modelKey ?? ''),
    providerModelKey: String(row.providerModelKey ?? ''),
    displayName: String(row.name ?? ''),
    channelLabel: String(row.channelLabel ?? ''),
    tagsJson: String(row.tagsJson ?? ''),
    description: String(row.description ?? ''),
    icon: String(row.icon ?? ''),
    capability: String(row.scope ?? ''),
    protocol: String(row.protocol ?? ''),
    billingMode: String(row.billingMode ?? ''),
    unitPriceMicrocredits: Number(row.unitPriceMicrocredits ?? 0),
    inputTokenPriceMicrocredits: Number(row.inputTokenPriceMicrocredits ?? 0),
    outputTokenPriceMicrocredits: Number(row.outputTokenPriceMicrocredits ?? 0),
    cachedTokenPriceMicrocredits: Number(row.cachedTokenPriceMicrocredits ?? 0),
    cacheWriteTokenPriceMicrocredits: Number(row.cacheWriteTokenPriceMicrocredits ?? 0),
    priceConfigured: row.priceConfigured === true,
    capabilityConfigJson: String(row.capabilityConfigJson ?? ''),
    enabled: row.status === true,
    sortOrder: Number(row.sortOrder ?? 0),
    revision: Number(row.revision ?? 0),
    updatedAt: String(row.time ?? ''),
  }
}

/** 健康索引键：同一模型不同渠道各自独立。 */
export function channelModelHealthKey(channelId: string, modelKey: string): string {
  return `${channelId}\u0000${modelKey}`
}

/** 渠道级 24h 成功率；无请求返回 null。 */
export function channelSuccessRate(health: AdminChannelHealth | undefined): number | null {
  if (!health || health.calls24h <= 0) return null
  return health.success24h / health.calls24h
}

/** 成功率语义色阶：<0.95 警戒、<0.8 危险；无样本中性。 */
export function healthTone(rate: number | null | undefined, samples: number): HealthTone {
  if (rate === null || rate === undefined || samples <= 0) return 'neutral'
  if (rate >= 0.95) return 'success'
  if (rate >= UNHEALTHY_RATE_THRESHOLD) return 'warning'
  return 'danger'
}

/** 成功率格式化：无样本显示 `--`；纯数值，不含译文。 */
export function formatRate(rate: number | null | undefined): string {
  if (rate === null || rate === undefined) return '--'
  return `${(rate * 100).toFixed(rate >= 0.995 || rate === 0 ? 0 : 1)}%`
}

/** 微积分格式化（服务端价格单位）；纯数字展示，不伪造货币换算。 */
export function formatMicrocredits(value: number): string {
  if (!Number.isFinite(value)) return '--'
  return new Intl.NumberFormat('en-US', { maximumFractionDigits: 2 }).format(value)
}

/** 按名称 / Base URL 与启停状态筛选渠道。 */
export function selectVisibleChannels(
  channels: AdminChannelRecord[],
  keyword: string,
  status: ChannelStatusFilter,
): AdminChannelRecord[] {
  const query = keyword.trim().toLowerCase()
  return channels.filter((channel) => {
    if (status !== 'all' && channel.enabled !== (status === 'enabled')) return false
    if (!query) return true
    return `${channel.name} ${channel.baseUrl}`.toLowerCase().includes(query)
  })
}

/** 全渠道模型筛选：关键词 / 能力 / 状态 / 渠道 / 24h 低成功率。 */
export function selectVisibleModels(
  models: AdminChannelModelRecord[],
  query: {
    keyword: string
    capability: CapabilityFilter
    status: ModelStatusFilter
    channelId: string
    healthByKey: Map<string, AdminChannelModelHealth>
  },
): AdminChannelModelRecord[] {
  const keyword = query.keyword.trim().toLowerCase()
  return models.filter((item) => {
    if (keyword) {
      const haystack = [
        item.modelKey,
        item.providerModelKey,
        item.displayName,
        item.channelLabel,
        item.channelName,
      ]
        .join(' ')
        .toLowerCase()
      if (!haystack.includes(keyword)) return false
    }
    if (query.capability !== 'all' && item.capability !== query.capability) return false
    if (query.channelId !== 'all' && item.channelId !== query.channelId) return false
    const available = item.enabled && item.channelEnabled
    if (query.status === 'enabled' && !available) return false
    if (query.status === 'disabled' && available) return false
    if (query.status === 'unhealthy') {
      const health = query.healthByKey.get(channelModelHealthKey(item.channelId, item.modelKey))
      if (!health || health.requests24h <= 0) return false
      if (health.successRate24h === null || health.successRate24h === undefined) return false
      if (health.successRate24h >= UNHEALTHY_RATE_THRESHOLD) return false
    }
    return true
  })
}

/** 描述价格档规格（selector JSON 与扁平字段的只读投影）。空 spec 由调用方补默认规格文案。 */
export function tierSpecLabel(tier: AdminPriceTierRecord): string {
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
  const specific = (value: unknown): string => {
    const text = typeof value === 'string' || typeof value === 'number' ? String(value).trim() : ''
    return text && text !== '*' ? text : ''
  }
  const parts = [
    specific(selector.operation),
    specific(selector.quality),
    specific(selector.resolution) || tier.resolution,
    specific(selector.size),
    specific(selector.videoSeconds) || (tier.videoSeconds ? String(tier.videoSeconds) : ''),
  ].filter(Boolean)
  return parts.join(' / ')
}

/** 自定义请求头 JSON 文本 → 键值表；非法结构返回错误消息 token，不静默吞掉。 */
export function parseHeadersJson(
  raw: string,
): { ok: true; headers: Record<string, string> } | { ok: false; reason: 'invalid_json' | 'invalid_shape' | 'invalid_name' } {
  const text = raw.trim()
  if (!text) return { ok: true, headers: {} }
  let parsed: unknown
  try {
    parsed = JSON.parse(text)
  } catch {
    return { ok: false, reason: 'invalid_json' }
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    return { ok: false, reason: 'invalid_shape' }
  }
  const headers: Record<string, string> = {}
  for (const [key, value] of Object.entries(parsed as Record<string, unknown>)) {
    if (!/^[A-Za-z0-9!#$%&'*+.^_`|~-]+$/.test(key)) {
      return { ok: false, reason: 'invalid_name' }
    }
    if (typeof value !== 'string') return { ok: false, reason: 'invalid_shape' }
    headers[key] = value
  }
  return { ok: true, headers }
}

/** 排序列表移动：把 id 移到目标下标，越界 / 无变化返回原数组。 */
export function moveOrderItem<T extends { id: string }>(
  items: T[],
  id: string,
  target: number,
): T[] {
  const from = items.findIndex((item) => item.id === id)
  if (from < 0 || !Number.isInteger(target) || target < 0 || target >= items.length || from === target) {
    return items
  }
  const next = [...items]
  const [moved] = next.splice(from, 1)
  if (moved) next.splice(target, 0, moved)
  return next
}

/** 上游候选初始勾选：默认勾选已存在模型，新模型由管理员主动勾选。 */
export function selectExistingImportModels(
  candidates: string[],
  existingKeys: string[],
): string[] {
  const existing = new Set(existingKeys.map(normalizeFetchModelKey))
  return candidates.filter((name) => existing.has(normalizeFetchModelKey(name)))
}

/** 上游模型标识归一：去 `models/` 前缀、忽略大小写与首尾空白。 */
export function normalizeFetchModelKey(value: string): string {
  return value.trim().replace(/^models\//, '').toLowerCase()
}

/** 上游候选按关键字过滤。 */
export function filterImportModels(models: string[], keyword: string): string[] {
  const query = keyword.trim().toLowerCase()
  if (!query) return models
  return models.filter((name) => name.toLowerCase().includes(query))
}
