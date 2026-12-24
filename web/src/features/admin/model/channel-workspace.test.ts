import { describe, expect, test } from 'bun:test'
import {
  channelModelHealthKey,
  channelSuccessRate,
  filterImportModels,
  formatRate,
  healthTone,
  moveOrderItem,
  parseHeadersJson,
  selectExistingImportModels,
  selectVisibleChannels,
  selectVisibleModels,
  tierSpecLabel,
} from './channel-workspace'
import type {
  AdminChannelHealth,
  AdminChannelModelHealth,
  AdminChannelModelRecord,
  AdminChannelRecord,
  AdminPriceTierRecord,
} from './types'

function channel(partial: Partial<AdminChannelRecord>): AdminChannelRecord {
  return {
    id: 'c1',
    name: 'Primary',
    baseUrl: 'https://api.example.com',
    apiFormat: 'openai',
    concurrencyLimit: 4,
    proxyUrl: '',
    catalogProviderId: '',
    enabled: true,
    sortOrder: 0,
    revision: 1,
    updatedAt: '2026-12-24T00:00:00Z',
    ...partial,
  }
}

function model(partial: Partial<AdminChannelModelRecord>): AdminChannelModelRecord {
  return {
    id: 'm1',
    channelId: 'c1',
    channelName: 'Primary',
    channelEnabled: true,
    modelKey: 'gpt-image',
    providerModelKey: 'gpt-image-1',
    displayName: 'GPT Image',
    channelLabel: 'Official',
    tagsJson: '',
    description: '',
    icon: '',
    capability: 'image',
    protocol: 'openai',
    billingMode: 'per_call',
    unitPriceMicrocredits: 100,
    inputTokenPriceMicrocredits: 0,
    outputTokenPriceMicrocredits: 0,
    cachedTokenPriceMicrocredits: 0,
    cacheWriteTokenPriceMicrocredits: 0,
    priceConfigured: true,
    capabilityConfigJson: '',
    enabled: true,
    sortOrder: 0,
    revision: 1,
    updatedAt: '2026-12-24T00:00:00Z',
    ...partial,
  }
}

function health(partial: Partial<AdminChannelModelHealth>): AdminChannelModelHealth {
  return {
    channelId: 'c1',
    channelName: 'Primary',
    modelKey: 'gpt-image',
    requests24h: 10,
    succeeded24h: 9,
    failed24h: 1,
    successRate24h: 0.9,
    requests7d: 50,
    succeeded7d: 45,
    failed7d: 5,
    successRate7d: 0.9,
    p95LatencyMs24h: 120,
    recentResults: [true, false],
    lastErrorCode: '',
    lastFailedAt: '',
    lastCalledAt: '',
    ...partial,
  }
}

describe('channel-workspace 纯求值', () => {
  test('渠道筛选按名称 / Base URL 与状态组合求值', () => {
    const channels = [
      channel({ id: 'c1', name: 'Primary', baseUrl: 'https://a.example.com', enabled: true }),
      channel({ id: 'c2', name: 'Backup', baseUrl: 'https://b.example.com', enabled: false }),
    ]
    expect(selectVisibleChannels(channels, 'A.EXAMPLE', 'all').map((item) => item.id)).toEqual(['c1'])
    expect(selectVisibleChannels(channels, '', 'disabled').map((item) => item.id)).toEqual(['c2'])
    expect(selectVisibleChannels(channels, 'backup', 'enabled')).toEqual([])
  })

  test('模型筛选按关键词 / 能力 / 渠道 / 状态与低成功率求值', () => {
    const models = [
      model({ id: 'm1' }),
      model({ id: 'm2', channelId: 'c2', channelName: 'Backup', channelEnabled: false, modelKey: 'other', providerModelKey: 'other-1' }),
      model({ id: 'm3', capability: 'video', enabled: false, modelKey: 'video', providerModelKey: 'video-1' }),
    ]
    const healthByKey = new Map([[channelModelHealthKey('c1', 'gpt-image'), health({ successRate24h: 0.75 })]])
    const base = { keyword: '', capability: 'all' as const, channelId: 'all', healthByKey }
    expect(selectVisibleModels(models, { ...base, status: 'enabled' }).map((item) => item.id)).toEqual(['m1'])
    expect(selectVisibleModels(models, { ...base, status: 'disabled' }).map((item) => item.id)).toEqual(['m2', 'm3'])
    expect(selectVisibleModels(models, { ...base, status: 'unhealthy' }).map((item) => item.id)).toEqual(['m1'])
    expect(
      selectVisibleModels(models, { ...base, status: 'all', keyword: 'gpt-image-1', capability: 'image' }).map((item) => item.id),
    ).toEqual(['m1'])
    expect(
      selectVisibleModels(models, { ...base, status: 'all', channelId: 'c2' }).map((item) => item.id),
    ).toEqual(['m2'])
  })

  test('健康色阶与格式化不伪造无样本成功率', () => {
    const chHealth: AdminChannelHealth = {
      channelId: 'c1',
      channelName: 'Primary',
      enabled: true,
      calls24h: 0,
      success24h: 0,
      failure24h: 0,
      calls7d: 0,
      success7d: 0,
      failure7d: 0,
      lastFailureAt: '',
      recentFailures: [],
    }
    expect(channelSuccessRate(chHealth)).toBeNull()
    expect(healthTone(null, 0)).toBe('neutral')
    expect(healthTone(0.96, 25)).toBe('success')
    expect(healthTone(0.85, 20)).toBe('warning')
    expect(healthTone(0.7, 10)).toBe('danger')
    expect(formatRate(null)).toBe('--')
    expect(formatRate(0.9123)).toBe('91.2%')
  })

  test('价格档规格与自定义请求头求值：合法透传、非法分类', () => {
    const tier: AdminPriceTierRecord = {
      id: 't1',
      channelModelId: 'm1',
      selectorKey: '{"resolution":"720p","videoSeconds":5}',
      selector: '{"resolution":"720p","videoSeconds":5}',
      resolution: '',
      videoSeconds: 0,
      providerModelKey: '',
      billingMode: '',
      unitPriceMicrocredits: 10,
      inputTokenPriceMicrocredits: 0,
      outputTokenPriceMicrocredits: 0,
      cachedTokenPriceMicrocredits: 0,
      cacheWriteTokenPriceMicrocredits: 0,
      tokenPriceRulesEnabled: false,
      tokenPriceRules: '',
      referenceVideoUnitPriceMicrocredits: 0,
      referenceVideoOutputTokenPriceMicrocredits: 0,
      priceConfigured: true,
      enabled: true,
      priceVersion: 1,
    }
    expect(tierSpecLabel(tier)).toBe('720p / 5')
    expect(tierSpecLabel({ ...tier, selector: '{bad' })).toBe('')
    expect(parseHeadersJson('{"X-A":"1"}')).toEqual({ ok: true, headers: { 'X-A': '1' } })
    expect(parseHeadersJson('')).toEqual({ ok: true, headers: {} })
    expect(parseHeadersJson('[]')).toEqual({ ok: false, reason: 'invalid_shape' })
    expect(parseHeadersJson('{bad')).toEqual({ ok: false, reason: 'invalid_json' })
    expect(parseHeadersJson('{"Bad Key":"1"}')).toEqual({ ok: false, reason: 'invalid_name' })
  })

  test('排序移动与上游候选勾选规则', () => {
    const items = [{ id: 'a' }, { id: 'b' }, { id: 'c' }]
    expect(moveOrderItem(items, 'c', 0).map((item) => item.id)).toEqual(['c', 'a', 'b'])
    expect(moveOrderItem(items, 'a', 9)).toBe(items)
    expect(selectExistingImportModels(['models/GPT-Image', 'new-model'], ['gpt-image'])).toEqual([
      'models/GPT-Image',
    ])
    expect(filterImportModels(['gpt-4', 'gpt-image'], 'IMAGE')).toEqual(['gpt-image'])
  })
})
