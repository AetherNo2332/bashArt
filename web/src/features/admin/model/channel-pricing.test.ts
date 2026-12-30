import { describe, expect, test } from 'bun:test'
import {
  billingModeLabelKey,
  creditInputFromMicrocredits,
  formatCreditAmount,
  formatMarkupPercent,
  formatTokenPricePerMillion,
  markupPercentFromPrices,
  parseCreditInput,
  priceUnitLabelKey,
  saleFromCostMarkup,
  tierPriceLines,
  tierSpecLabel,
  tierSpecParts,
} from './channel-pricing'
import type { AdminPriceTierRecord } from './types'

const TIER: AdminPriceTierRecord = {
  id: 't1',
  channelModelId: 'm1',
  selectorKey: 'default',
  selector: {},
  resolution: '',
  videoSeconds: 0,
  providerModelKey: '',
  billingMode: 'fixed_request',
  unitPriceMicrocredits: 1_500_000,
  inputTokenPriceMicrocredits: 1_000_000,
  outputTokenPriceMicrocredits: 2_000_000,
  cachedTokenPriceMicrocredits: 100_000,
  cacheWriteTokenPriceMicrocredits: 250_000,
  costUnitPriceMicrocredits: 0,
  costInputTokenPriceMicrocredits: 0,
  costOutputTokenPriceMicrocredits: 0,
  costCachedTokenPriceMicrocredits: 0,
  costCacheWriteTokenPriceMicrocredits: 0,
  costConfigured: false,
  tokenPriceRulesEnabled: false,
  tokenPriceRules: null,
  referenceVideoUnitPriceMicrocredits: 0,
  referenceVideoOutputTokenPriceMicrocredits: 0,
  priceConfigured: true,
  enabled: true,
  priceVersion: 1,
}

describe('channel-pricing：金额换算与格式化', () => {
  test('microcredits → 积分展示（1 积分 = 1_000_000 microcredits）与非法值占位', () => {
    expect(formatCreditAmount(1_300_000, 'en-US')).toBe('1.30')
    expect(formatCreditAmount(500_000, 'en-US')).toBe('0.50')
    expect(formatCreditAmount(0, 'en-US')).toBe('0.00')
    expect(formatCreditAmount(Number.NaN, 'en-US')).toBe('—')
    expect(formatCreditAmount(-1, 'en-US')).toBe('—')
    expect(formatCreditAmount(undefined, 'en-US')).toBe('—')
  })

  test('token 价格按每百万 Token 展示，复用同一换算口径', () => {
    expect(formatTokenPricePerMillion(2_000_000, 'en-US')).toBe('2.00')
    expect(formatTokenPricePerMillion(1_234_567, 'en-US')).toBe('1.234567')
    expect(formatTokenPricePerMillion(null, 'en-US')).toBe('—')
  })

  test('积分输入解析：合法值与 6 位小数折算', () => {
    expect(parseCreditInput('0')).toEqual({ ok: true, microcredits: 0 })
    expect(parseCreditInput(' 0.5 ')).toEqual({ ok: true, microcredits: 500_000 })
    expect(parseCreditInput('1.234567')).toEqual({ ok: true, microcredits: 1_234_567 })
    expect(parseCreditInput('.25')).toEqual({ ok: true, microcredits: 250_000 })
    expect(parseCreditInput('1000000')).toEqual({ ok: true, microcredits: 1_000_000_000_000 })
  })

  test('积分输入解析：空串 / NaN / 负数 / 精度 / 超范围分类失败', () => {
    expect(parseCreditInput('')).toEqual({ ok: false, reason: 'empty' })
    expect(parseCreditInput('   ')).toEqual({ ok: false, reason: 'empty' })
    expect(parseCreditInput('abc')).toEqual({ ok: false, reason: 'nan' })
    expect(parseCreditInput('NaN')).toEqual({ ok: false, reason: 'nan' })
    expect(parseCreditInput('Infinity')).toEqual({ ok: false, reason: 'nan' })
    expect(parseCreditInput('1e3')).toEqual({ ok: false, reason: 'nan' })
    expect(parseCreditInput('-1')).toEqual({ ok: false, reason: 'negative' })
    expect(parseCreditInput('-0.000001')).toEqual({ ok: false, reason: 'negative' })
    expect(parseCreditInput('1.1234567')).toEqual({ ok: false, reason: 'too_precise' })
    expect(parseCreditInput('1000001')).toEqual({ ok: false, reason: 'out_of_range' })
  })

  test('microcredits → 输入框原文：去尾随 0，非法值返回空串', () => {
    expect(creditInputFromMicrocredits(0)).toBe('0')
    expect(creditInputFromMicrocredits(500_000)).toBe('0.5')
    expect(creditInputFromMicrocredits(1_234_567)).toBe('1.234567')
    expect(creditInputFromMicrocredits(Number.NaN)).toBe('')
    expect(creditInputFromMicrocredits(-1)).toBe('')
    expect(creditInputFromMicrocredits(undefined)).toBe('')
  })
})

describe('channel-pricing：加价率 / 售价派生', () => {
  test('加价率由成本与售价计算，缺失成本明确返回 cost_unavailable', () => {
    expect(markupPercentFromPrices(1_000_000, 1_500_000)).toEqual({ ok: true, percent: 50 })
    expect(markupPercentFromPrices(1_000_000, 500_000)).toEqual({ ok: true, percent: -50 })
    expect(markupPercentFromPrices(undefined, 1_500_000)).toEqual({ ok: false, reason: 'cost_unavailable' })
    expect(markupPercentFromPrices(1_000_000, undefined)).toEqual({ ok: false, reason: 'cost_unavailable' })
    expect(markupPercentFromPrices(0, 1_500_000)).toEqual({ ok: false, reason: 'zero_cost' })
    expect(markupPercentFromPrices(-1, 1_500_000)).toEqual({ ok: false, reason: 'invalid_price' })
    expect(formatMarkupPercent(50, 'en-US')).toBe('50%')
    expect(formatMarkupPercent(12.345, 'en-US')).toBe('12.35%')
    expect(formatMarkupPercent(Number.NaN, 'en-US')).toBe('—')
  })

  test('售价由成本与加价率派生，向上取整并校验范围', () => {
    expect(saleFromCostMarkup(1_000_000, 25)).toEqual({ ok: true, microcredits: 1_250_000 })
    expect(saleFromCostMarkup(3, 33.33)).toEqual({ ok: true, microcredits: 4 })
    expect(saleFromCostMarkup(0, 10)).toEqual({ ok: true, microcredits: 0 })
    expect(saleFromCostMarkup(undefined, 10)).toEqual({ ok: false, reason: 'cost_unavailable' })
    expect(saleFromCostMarkup(-5, 10)).toEqual({ ok: false, reason: 'invalid_price' })
    expect(saleFromCostMarkup(1_000_000, -1)).toEqual({ ok: false, reason: 'invalid_markup' })
    expect(saleFromCostMarkup(1_000_000, 1001)).toEqual({ ok: false, reason: 'invalid_markup' })
    expect(saleFromCostMarkup(1_000_000, Number.NaN)).toEqual({ ok: false, reason: 'invalid_markup' })
    expect(saleFromCostMarkup(1_000_000_000_000, 100)).toEqual({ ok: false, reason: 'out_of_range' })
  })
})

describe('channel-pricing：售价展示行与计费标签', () => {
  test('按次 / 按秒档与参考视频价格行', () => {
    const perRequest = tierPriceLines(TIER, 'image')
    expect(perRequest).toEqual([
      {
        field: 'unitPriceMicrocredits',
        labelKey: 'admin.channelWorkspace.tier.price.perRequest',
        unit: 'per_request',
        unitKey: 'admin.channelWorkspace.tier.unit.perRequest',
        microcredits: 1_500_000,
        reference: false,
      },
    ])

    const perSecond = tierPriceLines(
      {
        ...TIER,
        billingMode: 'per_second',
        unitPriceMicrocredits: 800_000,
        referenceVideoUnitPriceMicrocredits: 1_200_000,
      },
      'video',
    )
    expect(perSecond.map((line) => line.field)).toEqual([
      'unitPriceMicrocredits',
      'referenceVideoUnitPriceMicrocredits',
    ])
    expect(perSecond[1]).toMatchObject({
      labelKey: 'admin.channelWorkspace.tier.price.referencePerSecond',
      unit: 'per_second',
      unitKey: 'admin.channelWorkspace.tier.unit.perSecond',
      reference: true,
    })
  })

  test('token 档：文本四列；视频只看输出价；带参考视频 Token 行按需追加', () => {
    const textLines = tierPriceLines({ ...TIER, billingMode: 'token' }, 'text')
    expect(textLines.map((line) => line.field)).toEqual([
      'inputTokenPriceMicrocredits',
      'outputTokenPriceMicrocredits',
      'cachedTokenPriceMicrocredits',
      'cacheWriteTokenPriceMicrocredits',
    ])
    expect(textLines.every((line) => line.unit === 'per_million_tokens')).toBe(true)

    const videoLines = tierPriceLines({ ...TIER, billingMode: 'token' }, 'video')
    expect(videoLines).toHaveLength(1)
    expect(videoLines[0]).toMatchObject({
      field: 'outputTokenPriceMicrocredits',
      labelKey: 'admin.channelWorkspace.tier.price.videoToken',
      unit: 'per_million_video_tokens',
      unitKey: 'admin.channelWorkspace.tier.unit.perMillionVideoTokens',
    })

    const withReference = tierPriceLines(
      { ...TIER, billingMode: 'token', referenceVideoOutputTokenPriceMicrocredits: 3_000_000 },
      'video',
    )
    expect(withReference.map((line) => line.field)).toEqual([
      'outputTokenPriceMicrocredits',
      'referenceVideoOutputTokenPriceMicrocredits',
    ])
    expect(withReference[1]).toMatchObject({
      labelKey: 'admin.channelWorkspace.tier.price.referenceToken',
      unit: 'per_million_video_tokens',
      reference: true,
      microcredits: 3_000_000,
    })
  })

  test('计费模式与单位标签 key 映射', () => {
    expect(billingModeLabelKey('fixed_request')).toBe('admin.channelWorkspace.tier.billingMode.fixedRequest')
    expect(billingModeLabelKey('per_second')).toBe('admin.channelWorkspace.tier.billingMode.perSecond')
    expect(billingModeLabelKey('token')).toBe('admin.channelWorkspace.tier.billingMode.token')
    expect(billingModeLabelKey('custom')).toBe('admin.channelWorkspace.tier.billingMode.fixedRequest')
    expect(priceUnitLabelKey('per_million_video_tokens')).toBe(
      'admin.channelWorkspace.tier.unit.perMillionVideoTokens',
    )
  })
})

describe('channel-pricing：规格摘要', () => {
  test('选择器字段与扁平列投影为规格摘要，含上游键 / 计费模式 / 扩展属性', () => {
    const tier: AdminPriceTierRecord = {
      ...TIER,
      selector: {
        resolution: '1080p',
        video_seconds: 8,
        provider_model_key: 'up-1',
        billing_mode: 'per_second',
        reference_seconds: 4,
        attributes: { b: 2, a: 'x' },
      },
    }
    expect(tierSpecParts(tier)).toEqual(['1080p', '8', 'up-1', 'per_second', '4', 'a=x', 'b=2'])
    expect(tierSpecLabel(tier)).toBe('1080p / 8 / up-1 / per_second / 4 / a=x / b=2')
  })

  test('通配符忽略、空选择器退回扁平列、空规格返回空串', () => {
    const bare: AdminPriceTierRecord = { ...TIER, billingMode: '' }
    expect(tierSpecLabel({ ...bare, selector: { resolution: '*' }, resolution: '720p' })).toBe('720p')
    expect(tierSpecLabel({ ...bare, selector: {}, resolution: '720p', videoSeconds: 5 })).toBe('720p / 5')
    expect(tierSpecLabel({ ...bare, selector: {} })).toBe('')
    expect(tierSpecLabel(bare)).toBe('')
    expect(tierSpecLabel(TIER)).toBe('fixed_request')
  })
})
