import { describe, expect, test } from 'bun:test'
import { catalogTagTone } from './provider-catalog-labels'
import {
  applyMarkup,
  formatCatalogDate,
  formatCredits,
  keyPatternMatches,
  matchesProvider,
  parseMarkupInput,
  promotionExpiryDays,
  tierPriceLines,
  tierSpecLabel,
  usedCatalogTags,
  validMarkup,
} from './provider-catalog-pricing'
import type { AdminProviderCatalogPriceTier, AdminProviderCatalogProvider } from './types'

const TIER: AdminProviderCatalogPriceTier = {
  selector: { resolution: '1024x1024', video_seconds: 5, attributes: { quality: 'hd' } },
  billingMode: 'token',
  costUnitMicrocredits: 0,
  costInputMicrocredits: 1_000_000,
  costOutputMicrocredits: 2_000_000,
  costCachedMicrocredits: 500_000,
  costCacheWriteMicrocredits: 250_000,
}

const PROVIDER: AdminProviderCatalogProvider = {
  id: 'p1',
  name: 'Alpha Cloud',
  tags: ['hot'],
  logo: '',
  summary: 'fast inference',
  website: 'https://alpha.example',
  startsAt: '2026-12-01T00:00:00Z',
  endsAt: '2027-01-01T00:00:00Z',
  permanent: false,
  baseUrl: 'https://api.alpha.example/v1',
  keyGuide: { url: '', steps: [], keyPattern: '', promo: '' },
  models: [
    {
      modelKey: 'alpha-chat',
      providerModelKey: 'alpha-chat-v1',
      displayName: 'Alpha Chat',
      capability: 'text',
      protocol: 'openai',
      description: '',
      icon: '',
      supported: true,
      unsupportedReason: '',
      priceTiers: [TIER],
    },
  ],
  installedCount: 0,
}

describe('provider-catalog-pricing 纯函数', () => {
  test('validMarkup 接受 0..1000 且最多两位小数，拒绝越界 / 非有限 / 三位小数', () => {
    expect(validMarkup(0)).toBe(true)
    expect(validMarkup(30)).toBe(true)
    expect(validMarkup(30.25)).toBe(true)
    expect(validMarkup(1000)).toBe(true)
    expect(validMarkup(null)).toBe(false)
    expect(validMarkup(undefined)).toBe(false)
    expect(validMarkup(-1)).toBe(false)
    expect(validMarkup(1000.01)).toBe(false)
    expect(validMarkup(Number.NaN)).toBe(false)
    expect(validMarkup(1.234)).toBe(false)
    expect(parseMarkupInput('')).toBeNull()
    expect(parseMarkupInput(' 30.5 ')).toBe(30.5)
    expect(Number.isNaN(parseMarkupInput('abc'))).toBe(true)
  })

  test('applyMarkup 按 microcredits 向上取整，与后端 ApplyMarkup 同口径', () => {
    expect(applyMarkup(1_000_000, 30)).toBe(1_300_000)
    expect(applyMarkup(1, 30)).toBe(2)
    expect(applyMarkup(3, 50)).toBe(5)
    expect(applyMarkup(1_000_000, 0)).toBe(1_000_000)
    expect(applyMarkup(0, 30)).toBe(0)
    expect(applyMarkup(-1, 30)).toBe(0)
  })

  test('formatCredits 以 1 积分 = 1_000_000 microcredits 展示', () => {
    expect(formatCredits(1_300_000, 'en-US')).toBe('1.30')
    expect(formatCredits(500_000, 'en-US')).toBe('0.50')
  })

  test('tierPriceLines 按计费模式与能力派生价格项并逐项加价', () => {
    expect(tierPriceLines('text', TIER, 30)).toEqual([
      { labelKey: 'admin.providerCatalog.price.inputToken', cost: 1_000_000, sale: 1_300_000 },
      { labelKey: 'admin.providerCatalog.price.outputToken', cost: 2_000_000, sale: 2_600_000 },
      { labelKey: 'admin.providerCatalog.price.cachedToken', cost: 500_000, sale: 650_000 },
    ])
    expect(tierPriceLines('video', TIER, 30)).toEqual([
      { labelKey: 'admin.providerCatalog.price.videoToken', cost: 2_000_000, sale: 2_600_000 },
    ])
    expect(
      tierPriceLines('image', { ...TIER, billingMode: 'per_second', costUnitMicrocredits: 300_000 }, 10),
    ).toEqual([
      { labelKey: 'admin.providerCatalog.price.perSecond', cost: 300_000, sale: 330_000 },
    ])
    expect(
      tierPriceLines('image', { ...TIER, billingMode: 'fixed_request', costUnitMicrocredits: 100_000 }, 25),
    ).toEqual([
      { labelKey: 'admin.providerCatalog.price.perRequest', cost: 100_000, sale: 125_000 },
    ])
  })

  test('tierSpecLabel 由 typed selector 派生：已知字段按固定键序，attributes 泛化，跳过 * / 空值', () => {
    expect(tierSpecLabel({})).toBe('')
    expect(
      tierSpecLabel({
        resolution: '720p',
        video_seconds: 5,
        provider_model_key: 'alpha-v1',
        billing_mode: 'per_second',
        reference_video: true,
        reference_seconds: 4,
        attributes: { quality: '*', note: '', ratio: 16, tags: ['hd', 'pro'] },
      }),
    ).toBe(
      'resolution=720p · video_seconds=5 · provider_model_key=alpha-v1 · billing_mode=per_second · reference_video=true · reference_seconds=4 · ratio=16 · tags=["hd","pro"]',
    )
    expect(
      tierSpecLabel({ resolution: '', attributes: { size: '1024x1024' } }),
    ).toBe('size=1024x1024')
  })

  test('matchesProvider 覆盖名称 / 简介 / 网址 / 模型名与 model_key', () => {
    expect(matchesProvider(PROVIDER, 'ALPHA')).toBe(true)
    expect(matchesProvider(PROVIDER, 'inference')).toBe(true)
    expect(matchesProvider(PROVIDER, 'alpha-chat-v1')).toBe(true)
    expect(matchesProvider(PROVIDER, 'nonexistent')).toBe(false)
  })

  test('usedCatalogTags 从目录 tags 派生并过滤未被服务商引用的标签', () => {
    const tags = [
      { id: 'hot', label: 'Hot', tone: 'success' },
      { id: 'unused', label: 'Unused', tone: 'info' },
    ]
    expect(usedCatalogTags(tags, [PROVIDER])).toEqual([tags[0]!])
  })

  test('keyPatternMatches 校验格式提示，pattern 非法时返回 null', () => {
    expect(keyPatternMatches('^sk-', 'sk-abc')).toBe(true)
    expect(keyPatternMatches('^sk-', 'other')).toBe(false)
    expect(keyPatternMatches('[', 'sk-abc')).toBeNull()
    expect(keyPatternMatches('^sk-', '  ')).toBeNull()
  })

  test('formatCatalogDate / promotionExpiryDays / catalogTagTone 归一只读事实', () => {
    expect(formatCatalogDate('2026-12-24T00:00:00Z')).toBe('2026-12-24')
    expect(formatCatalogDate('not-a-date')).toBe('not-a-date')
    const now = Date.parse('2026-12-24T00:00:00Z')
    expect(promotionExpiryDays('2026-12-27T00:00:00Z', now)).toBe(3)
    expect(promotionExpiryDays('2026-12-20T00:00:00Z', now)).toBeLessThanOrEqual(0)
    expect(catalogTagTone('success')).toBe('success')
    expect(catalogTagTone('unknown')).toBe('default')
  })
})
