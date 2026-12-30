import { describe, expect, test } from 'bun:test'
import {
  MAX_TIER_SECONDS,
  newPriceTierDraft,
  priceTierDraftFromRecord,
  priceTierErrorKey,
  priceTierFromDraft,
  priceTierDraftPriceFields,
  type PriceTierDraft,
  type PriceTierErrorReason,
} from './price-tier-form'
import { PRICE_TIER_SELECTOR_FIELDS } from './price-tier-form'
import type { AdminPriceTierRecord } from './types'

const RECORD: AdminPriceTierRecord = {
  id: 't1',
  channelModelId: 'm1',
  selectorKey: 'token-1080p-8s',
  selector: {
    attributes: { quality: 'hd' },
    billing_mode: 'token',
    provider_model_key: 'up-1',
    resolution: '1080p',
    video_seconds: 8,
  },
  resolution: '1080p',
  videoSeconds: 8,
  providerModelKey: 'up-1',
  billingMode: 'token',
  unitPriceMicrocredits: 0,
  inputTokenPriceMicrocredits: 1_000_000,
  outputTokenPriceMicrocredits: 2_000_000,
  cachedTokenPriceMicrocredits: 500_000,
  cacheWriteTokenPriceMicrocredits: 250_000,
  costUnitPriceMicrocredits: 0,
  costInputTokenPriceMicrocredits: 0,
  costOutputTokenPriceMicrocredits: 0,
  costCachedTokenPriceMicrocredits: 0,
  costCacheWriteTokenPriceMicrocredits: 0,
  costConfigured: false,
  tokenPriceRulesEnabled: true,
  tokenPriceRules: { rules: [] },
  referenceVideoUnitPriceMicrocredits: 0,
  referenceVideoOutputTokenPriceMicrocredits: 0,
  priceConfigured: true,
  enabled: true,
  priceVersion: 3,
}

function draftOf(overrides: Partial<PriceTierDraft> = {}): PriceTierDraft {
  const base = newPriceTierDraft({ id: 'm1', billingMode: 'fixed_request', providerModelKey: 'up-1' })
  return { ...base, ...overrides }
}

describe('price-tier-form：草稿 ↔ 记录', () => {
  test('已有记录 → 草稿 → 记录往返一致（含选择器结构化字段与 token 规则）', () => {
    const parsed = priceTierDraftFromRecord(RECORD)
    expect(parsed.ok).toBe(true)
    if (!parsed.ok) return
    expect(parsed.draft).toMatchObject({
      id: 't1',
      channelModelId: 'm1',
      selectorKey: RECORD.selectorKey,
      resolution: '1080p',
      videoSeconds: '8',
      providerModelKey: 'up-1',
      billingMode: 'token',
      attributesJson: '{"quality":"hd"}',
      unitPrice: '0',
      inputTokenPrice: '1',
      outputTokenPrice: '2',
      cachedTokenPrice: '0.5',
      cacheWriteTokenPrice: '0.25',
      tokenPriceRulesEnabled: true,
      tokenPriceRulesJson: '{"rules":[]}',
      priceConfigured: true,
      enabled: true,
      priceVersion: 3,
    })
    const built = priceTierFromDraft(parsed.draft, 'm1')
    expect(built).toEqual({ ok: true, record: RECORD })
  })

  test('新建草稿默认值跟随模型计费模式，价格从 0 起步', () => {
    const draft = newPriceTierDraft({ id: 'm1', billingMode: '', providerModelKey: 'up-1' })
    expect(draft).toMatchObject({
      id: '',
      channelModelId: 'm1',
      selectorKey: '',
      billingMode: 'fixed_request',
      providerModelKey: '',
      unitPrice: '0',
      inputTokenPrice: '0',
      outputTokenPrice: '0',
      cachedTokenPrice: '0',
      cacheWriteTokenPrice: '0',
      referenceVideoUnitPrice: '0',
      referenceVideoOutputTokenPrice: '0',
      priceConfigured: true,
      enabled: true,
      priceVersion: 0,
    })
  })

  test('选择器 JSON 仅由结构化字段生成，不含白名单外的额外字段', () => {
    const built = priceTierFromDraft(
      draftOf({
        resolution: '720p',
        videoSeconds: '8',
        providerModelKey: 'up-2',
        referenceSeconds: '4',
        attributesJson: '{"fps":"24"}',
        unitPrice: '0.5',
        referenceVideoUnitPrice: '1',
      }),
      'm1',
    )
    expect(built.ok).toBe(true)
    if (!built.ok) return
    const record = built.record
    expect(record.selectorKey).toBe('')
    expect(record.unitPriceMicrocredits).toBe(500_000)
    expect(record.referenceVideoUnitPriceMicrocredits).toBe(1_000_000)
    expect(record.referenceVideoOutputTokenPriceMicrocredits).toBe(0)
    const selector = record.selector
    expect(selector).toEqual({
      attributes: { fps: '24' },
      billing_mode: 'fixed_request',
      provider_model_key: 'up-2',
      reference_seconds: 4,
      reference_video: true,
      resolution: '720p',
      video_seconds: 8,
    })
    for (const key of Object.keys(selector)) {
      expect((PRICE_TIER_SELECTOR_FIELDS as readonly string[]).includes(key)).toBe(true)
    }
  })

  test('参考视频 Token 价同样触发选择器 referenceVideo 标记', () => {
    const built = priceTierFromDraft(
      draftOf({ billingMode: 'token', outputTokenPrice: '2', referenceVideoOutputTokenPrice: '3' }),
      'm1',
    )
    expect(built.ok).toBe(true)
    if (!built.ok) return
    expect(built.record.selector).toEqual({ billing_mode: 'token', reference_video: true })
    expect(built.record.referenceVideoOutputTokenPriceMicrocredits).toBe(3_000_000)
  })

  test('草稿解析失败分类：非对象 / 未知字段 / camelCase 旧键 / 字段类型非法', () => {
    expect(priceTierDraftFromRecord({ ...RECORD, selector: [] as unknown as AdminPriceTierRecord['selector'] })).toEqual({
      ok: false,
      reason: 'selector_invalid_shape',
    })
    expect(priceTierDraftFromRecord({ ...RECORD, selector: { resolution: '1080p', quality: 'hd' } as unknown as AdminPriceTierRecord['selector'] })).toEqual({
      ok: false,
      reason: 'selector_unknown_field',
      field: 'quality',
    })
    expect(priceTierDraftFromRecord({ ...RECORD, selector: { videoSeconds: 8 } as unknown as AdminPriceTierRecord['selector'] })).toEqual({
      ok: false,
      reason: 'selector_unknown_field',
      field: 'videoSeconds',
    })
    expect(priceTierDraftFromRecord({ ...RECORD, selector: { video_seconds: '8' } as unknown as AdminPriceTierRecord['selector'] })).toEqual({
      ok: false,
      reason: 'selector_invalid_field',
      field: 'video_seconds',
    })
    expect(priceTierDraftFromRecord({ ...RECORD, selector: { video_seconds: -1 } })).toEqual({
      ok: false,
      reason: 'selector_invalid_field',
      field: 'video_seconds',
    })
    expect(priceTierDraftFromRecord({ ...RECORD, selector: {} }).ok).toBe(true)
  })
})

describe('price-tier-form：校验失败分类', () => {
  test('价格列：空串 / NaN / 负数 / 精度 / 超范围', () => {
    const expectError = (overrides: Partial<PriceTierDraft>, field: keyof PriceTierDraft, reason: PriceTierErrorReason) => {
      const result = priceTierFromDraft(draftOf(overrides), 'm1')
      expect(result.ok).toBe(false)
      if (result.ok) return
      expect(result.errors).toContainEqual({ field, reason })
    }
    expectError({ unitPrice: '' }, 'unitPrice', 'price_empty')
    expectError({ unitPrice: 'abc' }, 'unitPrice', 'price_nan')
    expectError({ unitPrice: 'NaN' }, 'unitPrice', 'price_nan')
    expectError({ inputTokenPrice: '-1' }, 'inputTokenPrice', 'price_negative')
    expectError({ outputTokenPrice: '1.1234567' }, 'outputTokenPrice', 'price_too_precise')
    expectError({ referenceVideoUnitPrice: '1000001' }, 'referenceVideoUnitPrice', 'price_out_of_range')
    expectError({ cacheWriteTokenPrice: 'x' }, 'cacheWriteTokenPrice', 'price_nan')
  })

  test('秒数字段：非整数 / 负数 / 超范围 / 空值允许为 0', () => {
    for (const bad of ['1.5', '-1', 'abc', String(MAX_TIER_SECONDS + 1)]) {
      const result = priceTierFromDraft(draftOf({ videoSeconds: bad }), 'm1')
      expect(result.ok).toBe(false)
      if (!result.ok) expect(result.errors).toContainEqual({ field: 'videoSeconds', reason: 'video_seconds_invalid' })
    }
    const ref = priceTierFromDraft(draftOf({ referenceSeconds: '5.5' }), 'm1')
    expect(ref.ok).toBe(false)
    if (!ref.ok) {
      expect(ref.errors).toContainEqual({ field: 'referenceSeconds', reason: 'reference_seconds_invalid' })
    }
    const ok = priceTierFromDraft(draftOf({ videoSeconds: '', referenceSeconds: '' }), 'm1')
    expect(ok.ok).toBe(true)
  })

  test('计费模式必填；token 规则与扩展属性 JSON 对象校验', () => {
    const noMode = priceTierFromDraft(draftOf({ billingMode: '   ' }), 'm1')
    expect(noMode.ok).toBe(false)
    if (!noMode.ok) expect(noMode.errors).toContainEqual({ field: 'billingMode', reason: 'billing_mode_required' })

    const badRulesJson = priceTierFromDraft(draftOf({ tokenPriceRulesJson: '{bad' }), 'm1')
    expect(badRulesJson.ok).toBe(false)
    if (!badRulesJson.ok) {
      expect(badRulesJson.errors).toContainEqual({
        field: 'tokenPriceRulesJson',
        reason: 'token_rules_invalid_json',
      })
    }
    const arrayRules = priceTierFromDraft(draftOf({ tokenPriceRulesJson: '[]' }), 'm1')
    expect(arrayRules.ok).toBe(false)
    if (!arrayRules.ok) {
      expect(arrayRules.errors).toContainEqual({
        field: 'tokenPriceRulesJson',
        reason: 'token_rules_invalid_shape',
      })
    }
    const emptyRules = priceTierFromDraft(draftOf({ tokenPriceRulesJson: '' }), 'm1')
    expect(emptyRules.ok).toBe(true)
    if (emptyRules.ok) expect(emptyRules.record.tokenPriceRules).toBeNull()
    const objectRules = priceTierFromDraft(draftOf({ tokenPriceRulesJson: ' {"rules":[1]} ' }), 'm1')
    expect(objectRules.ok).toBe(true)
    if (objectRules.ok) expect(objectRules.record.tokenPriceRules).toEqual({ rules: [1] })

    const attrsJson = priceTierFromDraft(draftOf({ attributesJson: '{bad' }), 'm1')
    expect(attrsJson.ok).toBe(false)
    if (!attrsJson.ok) {
      expect(attrsJson.errors).toContainEqual({ field: 'attributesJson', reason: 'attributes_invalid_json' })
    }
    for (const bad of ['[]', '{"a":null}', '{"":1}', '{"a":{"nested":1}}', '{"a":[1]}']) {
      const result = priceTierFromDraft(draftOf({ attributesJson: bad }), 'm1')
      expect(result.ok).toBe(false)
      if (!result.ok) {
        expect(result.errors).toContainEqual({ field: 'attributesJson', reason: 'attributes_invalid_shape' })
      }
    }
  })

  test('多个错误聚合返回，不生成半成品记录', () => {
    const result = priceTierFromDraft(
      draftOf({ unitPrice: '', videoSeconds: '-2', attributesJson: '[]', tokenPriceRulesJson: '{bad' }),
      'm1',
    )
    expect(result.ok).toBe(false)
    if (result.ok) return
    expect(result.errors.map((error) => error.reason).sort()).toEqual(
      ([
        'attributes_invalid_shape',
        'price_empty',
        'token_rules_invalid_json',
        'video_seconds_invalid',
      ] satisfies PriceTierErrorReason[]).sort(),
    )
  })

  test('错误 key 映射与售价输入项派生按计费模式区分', () => {
    expect(priceTierErrorKey('price_empty')).toBe('admin.channelWorkspace.tier.error.priceEmpty')
    expect(priceTierErrorKey('selector_unknown_field')).toBe(
      'admin.channelWorkspace.tier.error.selectorUnknownField',
    )
    expect(priceTierDraftPriceFields('fixed_request', 'image').map((spec) => spec.field)).toEqual(['unitPrice'])
    expect(priceTierDraftPriceFields('per_second', 'video').map((spec) => spec.field)).toEqual([
      'unitPrice',
      'referenceVideoUnitPrice',
    ])
    expect(priceTierDraftPriceFields('token', 'video').map((spec) => spec.field)).toEqual([
      'outputTokenPrice',
      'referenceVideoOutputTokenPrice',
    ])
    expect(priceTierDraftPriceFields('token', 'text').map((spec) => spec.field)).toEqual([
      'inputTokenPrice',
      'outputTokenPrice',
      'cachedTokenPrice',
      'cacheWriteTokenPrice',
      'referenceVideoOutputTokenPrice',
    ])
  })
})
