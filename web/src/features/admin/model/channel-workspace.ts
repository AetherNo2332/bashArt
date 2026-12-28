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
  AdminRow,
} from './types'

/** 规格价格档标签实现已归位 `channel-pricing`（单一真源）；此处仅保留既有出口。 */
export { tierSpecLabel } from './channel-pricing'

export type ChannelWorkspaceView = 'channels' | 'models' | 'logical-models'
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

function tagsFromRow(value: AdminRow[string] | undefined): AdminChannelModelRecord['tags'] {
  if (!Array.isArray(value)) return []
  const tags: AdminChannelModelRecord['tags'] = []
  for (const item of value) {
    if (typeof item !== 'object' || item === null || Array.isArray(item)) continue
    const record = item as Record<string, unknown>
    if (typeof record.text !== 'string' || typeof record.color !== 'string') continue
    tags.push({ text: record.text, color: record.color })
  }
  return tags
}

function capabilityConfigFromRow(value: AdminRow[string] | undefined): AdminChannelModelRecord['capabilityConfig'] {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {}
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
    tags: tagsFromRow(row.tags),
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
    capabilityConfig: capabilityConfigFromRow(row.capabilityConfig),
    priceVersion: Number(row.priceVersion ?? 0),
    priceCurrency: String(row.priceCurrency ?? ''),
    capabilityVersion: Number(row.capabilityVersion ?? 0),
    catalogModelKey: String(row.catalogModelKey ?? ''),
    referenceVideoBilling: String(row.referenceVideoBilling ?? ''),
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

/** 上游候选选择逻辑已归位 `import-selection`（单一真源）；此处仅保留既有出口。 */
export {
  filterImportModels,
  normalizeFetchModelKey,
  selectExistingImportModels,
} from './import-selection'
