import { describe, expect, test } from 'bun:test'
import {
  MAX_MODEL_TAGS,
  MAX_MODEL_TAG_LENGTH,
  capabilityOperationCandidates,
  capabilitySpecCompatibility,
  capabilitySpecJson,
  capabilitySpecTemplate,
  channelModelCopyDraft,
  channelModelDraftFromRecord,
  channelModelFormErrorKey,
  channelModelPayloadFromDraft,
  channelModelSubmitId,
  modelTagsError,
  modelTagsFromList,
  modelTagsToList,
  modelTagsWithColor,
  modelTagsWithTag,
  modelTagsWithoutIndex,
  newChannelModelDraft,
  parseCapabilitySpecJson,
  referenceVideoBillingFromWire,
  referenceVideoBillingToWire,
  type ChannelModelFormDraft,
  type ModelTagAddResult,
} from './channel-model-form'
import type { AdminChannelModelRecord } from './types'
import type { ProtocolMetadataDTO } from '@/capabilities/protocol'

const RECORD: AdminChannelModelRecord = {
  id: 'm1',
  channelId: 'c1',
  channelName: 'Primary',
  channelEnabled: true,
  modelKey: 'sora-2',
  providerModelKey: 'sora-2-upstream',
  displayName: 'Sora 2',
  channelLabel: 'Official',
  tags: [
    { text: 'video', color: 'purple' },
    { text: 'fast', color: 'green' },
  ],
  description: 'video model',
  icon: 'video',
  capability: 'video',
  protocol: 'seedance',
  billingMode: 'per_second',
  unitPriceMicrocredits: 1_500_000,
  inputTokenPriceMicrocredits: 0,
  outputTokenPriceMicrocredits: 2_000_000,
  cachedTokenPriceMicrocredits: 0,
  cacheWriteTokenPriceMicrocredits: 0,
  priceConfigured: true,
  capabilityConfig: { version: 1, capability: 'video', operations: ['text_to_video', 'image_to_video'] },
  priceVersion: 4,
  priceCurrency: 'credits',
  capabilityVersion: 2,
  catalogModelKey: 'vendor/sora-2',
  referenceVideoBilling: 'true',
  enabled: true,
  sortOrder: 3,
  revision: 7,
  updatedAt: '2026-12-24T00:00:00Z',
}

const PROTOCOLS: ProtocolMetadataDTO[] = [
  {
    id: 'seedance',
    version: '1.0.0',
    name: 'Seedance',
    vendor: 'bytedance',
    description: 'video protocol',
    categories: ['video'],
    scopes: ['admin.system-channel'],
    enabled: true,
  },
  {
    id: 'openai',
    version: '1.0.0',
    name: 'OpenAI',
    vendor: 'openai',
    categories: ['text', 'image'],
    scopes: ['admin.system-channel'],
    enabled: true,
  },
  {
    id: 'legacy-video',
    version: '1.0.0',
    name: 'Legacy Video',
    vendor: 'acme',
    categories: ['video'],
    scopes: ['admin.system-channel'],
    enabled: false,
  },
]

function draftOf(overrides: Partial<ChannelModelFormDraft> = {}): ChannelModelFormDraft {
  return {
    ...channelModelDraftFromRecord(RECORD),
    ...overrides,
  }
}

describe('渠道模型草稿：新建 / 编辑 / 复制', () => {
  test('新建草稿走安全默认：文本能力、按次计费、credits、启用、零价格', () => {
    const draft = newChannelModelDraft('c9')
    expect(draft.channelId).toBe('c9')
    expect(draft.capability).toBe('text')
    expect(draft.billingMode).toBe('fixed_request')
    expect(draft.priceCurrency).toBe('credits')
    expect(draft.enabled).toBe(true)
    expect(draft.unitPrice).toBe('0')
    expect(draft.tags).toEqual([])
    expect(draft.referenceVideoBilling).toBe(false)
  })

  test('记录 → 草稿：价格按积分回填并保留 channelId / modelKey / 能力规格版本等透传字段', () => {
    const draft = channelModelDraftFromRecord(RECORD)
    expect(draft.channelId).toBe('c1')
    expect(draft.modelKey).toBe('sora-2')
    expect(draft.unitPrice).toBe('1.5')
    expect(draft.outputPrice).toBe('2')
    expect(draft.inputPrice).toBe('0')
    expect(draft.tags).toEqual([
      { text: 'video', color: 'purple' },
      { text: 'fast', color: 'green' },
    ])
    expect(draft.referenceVideoBilling).toBe(true)
    expect(draft.capabilityVersion).toBe(2)
    expect(draft.catalogModelKey).toBe('vendor/sora-2')
    expect(draft.sortOrder).toBe('3')
  })

  test('记录缺失扩展列时按缺省回填，不伪造能力版本或参考视频计费', () => {
    const draft = channelModelDraftFromRecord({
      ...RECORD,
      billingMode: '',
      priceCurrency: undefined,
      capabilityVersion: undefined,
      catalogModelKey: undefined,
      referenceVideoBilling: undefined,
    })
    expect(draft.billingMode).toBe('fixed_request')
    expect(draft.priceCurrency).toBe('credits')
    expect(draft.capabilityVersion).toBe(0)
    expect(draft.catalogModelKey).toBe('')
    expect(draft.referenceVideoBilling).toBe(false)
  })

  test('复制模式清空 modelKey / providerModelKey，保留其余能力与价格草稿；提交 id 仅编辑模式携带', () => {
    const copied = channelModelCopyDraft(RECORD)
    expect(copied.modelKey).toBe('')
    expect(copied.providerModelKey).toBe('')
    expect(copied.channelId).toBe('c1')
    expect(copied.displayName).toBe('Sora 2')
    expect(copied.capabilityConfigJson).toBe(JSON.stringify(RECORD.capabilityConfig, null, 2))
    expect(copied.tags).toHaveLength(2)
    expect(channelModelSubmitId('copy', RECORD)).toBeUndefined()
    expect(channelModelSubmitId('create', null)).toBeUndefined()
    expect(channelModelSubmitId('edit', RECORD)).toBe('m1')
    expect(channelModelSubmitId('edit', null)).toBeUndefined()
  })

  test('非视频能力一律关闭参考视频计费，即使记录里残留 true', () => {
    const draft = channelModelDraftFromRecord({ ...RECORD, capability: 'image', referenceVideoBilling: 'true' })
    expect(draft.referenceVideoBilling).toBe(false)
  })
})

describe('草稿 → payload', () => {
  test('合法草稿产出完整写 payload：积分换算 microcredits、标签去重序列化、透传扩展字段', () => {
    const draft = draftOf({
      tags: [
        { text: ' video ', color: 'purple' },
        { text: ' fast', color: 'green' },
      ],
    })
    const result = channelModelPayloadFromDraft(draft, { protocols: PROTOCOLS })
    expect(result.ok).toBe(true)
    if (!result.ok) return
    expect(result.input).toMatchObject({
      channelId: 'c1',
      modelKey: 'sora-2',
      providerModelKey: 'sora-2-upstream',
      displayName: 'Sora 2',
      channelLabel: 'Official',
      tags: [
        { text: 'video', color: 'purple' },
        { text: 'fast', color: 'green' },
      ],
      capability: 'video',
      protocol: 'seedance',
      billingMode: 'per_second',
      unitPriceMicrocredits: 1_500_000,
      outputTokenPriceMicrocredits: 2_000_000,
      priceConfigured: true,
      capabilityConfig: RECORD.capabilityConfig,
      enabled: true,
      sortOrder: 3,
      priceCurrency: 'credits',
      capabilityVersion: 2,
      catalogModelKey: 'vendor/sora-2',
      referenceVideoBilling: 'true',
    })
  })

  test('视频模型关闭参考视频计费时 wire 为空串；非视频能力恒为空串', () => {
    const off = channelModelPayloadFromDraft(draftOf({ referenceVideoBilling: false }))
    expect(off.ok && off.input.referenceVideoBilling).toBe('')
    const image = channelModelPayloadFromDraft(
      draftOf({ capability: 'image', protocol: 'openai', referenceVideoBilling: true }),
      { protocols: PROTOCOLS },
    )
    expect(image.ok && image.input.referenceVideoBilling).toBe('')
  })

  test('空必填项全部收集：所属渠道 / 模型标识 / 展示名称 / 能力 / 协议', () => {
    const draft = draftOf({ channelId: '', modelKey: '  ', displayName: '', capability: '', protocol: '' })
    const result = channelModelPayloadFromDraft(draft)
    expect(result.ok).toBe(false)
    if (result.ok) return
    const reasons = result.errors.map((error) => error.reason)
    expect(reasons).toContain('channel_required')
    expect(reasons).toContain('model_key_required')
    expect(reasons).toContain('display_name_required')
    expect(reasons).toContain('capability_required')
    expect(reasons).toContain('protocol_required')
  })

  test('非法价格按列与原因分类（空 / 非数字 / 负数 / 精度超限 / 越界）', () => {
    const draft = draftOf({
      unitPrice: '',
      inputPrice: 'abc',
      outputPrice: '-1',
      cachedPrice: '0.1234567',
      cacheWritePrice: '1000001',
    })
    const result = channelModelPayloadFromDraft(draft)
    expect(result.ok).toBe(false)
    if (result.ok) return
    const byField = new Map(result.errors.map((error) => [error.field, error.reason]))
    expect(byField.get('unitPrice')).toBe('price_empty')
    expect(byField.get('inputPrice')).toBe('price_nan')
    expect(byField.get('outputPrice')).toBe('price_negative')
    expect(byField.get('cachedPrice')).toBe('price_too_precise')
    expect(byField.get('cacheWritePrice')).toBe('price_out_of_range')
  })

  test('非法能力规格 JSON 明确报错且不回写 / 不丢字段', () => {
    const raw = '{"version":1,'
    const result = channelModelPayloadFromDraft(draftOf({ capabilityConfigJson: raw }))
    expect(result.ok).toBe(false)
    if (result.ok) return
    expect(result.errors).toContainEqual({
      field: 'capabilityConfigJson',
      reason: 'capability_config_invalid_json',
    })
    const shape = channelModelPayloadFromDraft(draftOf({ capabilityConfigJson: '[1,2,3]' }))
    expect(shape.ok).toBe(false)
    if (shape.ok) return
    expect(shape.errors[0]?.reason).toBe('capability_config_invalid_shape')
    const field = channelModelPayloadFromDraft(
      draftOf({ capabilityConfigJson: '{"resolutions":[{"name":"720p","width":0,"height":720}]}' }),
    )
    expect(field.ok).toBe(false)
    if (field.ok) return
    expect(field.errors[0]).toEqual({
      field: 'capabilityConfigJson',
      reason: 'capability_config_invalid_field',
      detail: 'resolutions[0]',
    })
  })

  test('协议必须属于当前能力且已启用；目录为空时只校验必填，不伪造不支持', () => {
    const mismatched = channelModelPayloadFromDraft(
      draftOf({ capability: 'image', protocol: 'seedance' }),
      { protocols: PROTOCOLS },
    )
    expect(mismatched.ok).toBe(false)
    if (!mismatched.ok) {
      expect(mismatched.errors).toContainEqual({ field: 'protocol', reason: 'protocol_unsupported' })
    }
    const disabled = channelModelPayloadFromDraft(
      draftOf({ capability: 'video', protocol: 'legacy-video' }),
      { protocols: PROTOCOLS },
    )
    expect(disabled.ok).toBe(false)
    if (!disabled.ok) {
      expect(disabled.errors).toContainEqual({ field: 'protocol', reason: 'protocol_unsupported' })
    }
    const noCatalog = channelModelPayloadFromDraft(draftOf({ capability: 'image', protocol: 'seedance' }))
    expect(noCatalog.ok).toBe(true)
  })

  test('计费模式非法 / 排序值非法 / 展示名与描述超长均分类报错', () => {
    const result = channelModelPayloadFromDraft(
      draftOf({
        billingMode: 'per_minute',
        sortOrder: '3.5',
        channelLabel: 'x'.repeat(81),
        description: 'y'.repeat(501),
      }),
    )
    expect(result.ok).toBe(false)
    if (result.ok) return
    const byField = new Map(result.errors.map((error) => [error.field, error.reason]))
    expect(byField.get('billingMode')).toBe('billing_mode_invalid')
    expect(byField.get('sortOrder')).toBe('sort_order_invalid')
    expect(byField.get('channelLabel')).toBe('channel_label_too_long')
    expect(byField.get('description')).toBe('description_too_long')
  })

  test('空排序值按 0 落库；空能力配置按空对象提交（后端回退 {}）', () => {
    const result = channelModelPayloadFromDraft(draftOf({ sortOrder: '', capabilityConfigJson: '   ' }))
    expect(result.ok).toBe(true)
    if (!result.ok) return
    expect(result.input.sortOrder).toBe(0)
    expect(result.input.capabilityConfig).toEqual({})
  })
})

describe('标签校验与去重', () => {
  test('读取既有 tags 列表：过滤非法条目、按文本去重、颜色非法回退蓝色、超上限截断', () => {
    const tags = modelTagsFromList([
      { text: 'a', color: 'purple' },
      { text: 'a', color: 'green' },
      { text: '', color: 'blue' },
      { text: 'b', color: 'not-a-color' },
      { text: 'x'.repeat(MAX_MODEL_TAG_LENGTH + 1), color: 'blue' },
      'oops' as unknown as { text?: unknown; color?: unknown },
    ])
    expect(tags).toEqual([
      { text: 'a', color: 'purple' },
      { text: 'b', color: 'blue' },
    ])
    expect(modelTagsFromList('not-json' as unknown as undefined)).toEqual([])
    expect(modelTagsFromList({ text: 'a' } as unknown as undefined)).toEqual([])
  })

  test('追加标签拒绝重复 / 超长 / 空文本 / 超出数量上限', () => {
    const first = modelTagsWithTag([], ' video ', 'purple')
    expect(first.ok && first.tags).toEqual([{ text: 'video', color: 'purple' }])
    if (!first.ok) return
    expect(modelTagsWithTag(first.tags, 'video', 'green')).toEqual({ ok: false, reason: 'duplicate' })
    expect(modelTagsWithTag(first.tags, '   ', 'green')).toEqual({ ok: false, reason: 'text_empty' })
    expect(modelTagsWithTag(first.tags, 'x'.repeat(MAX_MODEL_TAG_LENGTH + 1), 'green')).toEqual({
      ok: false,
      reason: 'text_too_long',
    })
    let many: ModelTagAddResult = { ok: true, tags: [] }
    for (let index = 0; index < MAX_MODEL_TAGS; index += 1) {
      if (!many.ok) break
      many = modelTagsWithTag(many.tags, `t${index}`, 'blue')
    }
    expect(many.ok).toBe(true)
    if (!many.ok) return
    expect(modelTagsWithTag(many.tags, 'overflow', 'blue')).toEqual({ ok: false, reason: 'too_many' })
  })

  test('标签列表校验识别重复与超量；序列化去重且裁剪空白', () => {
    expect(modelTagsError([{ text: 'a', color: 'blue' }, { text: ' a ', color: 'green' }])).toEqual({
      index: 1,
      reason: 'duplicate',
    })
    const six = Array.from({ length: MAX_MODEL_TAGS + 1 }, (_, index) => ({
      text: `t${index}`,
      color: 'blue' as const,
    }))
    expect(modelTagsError(six)?.reason).toBe('too_many')
    expect(modelTagsToList([{ text: ' a ', color: 'blue' }, { text: 'a', color: 'green' }])).toEqual([
      { text: 'a', color: 'blue' },
    ])
  })

  test('移除 / 改色返回新数组，不改动入参', () => {
    const base = [
      { text: 'a', color: 'blue' as const },
      { text: 'b', color: 'green' as const },
    ]
    const removed = modelTagsWithoutIndex(base, 0)
    expect(removed).toEqual([{ text: 'b', color: 'green' }])
    expect(base).toHaveLength(2)
    const recolored = modelTagsWithColor(base, 1, 'pink')
    expect(recolored[1]?.color).toBe('pink')
    expect(base[1]?.color).toBe('green')
  })

  test('payload 校验拦截重复标签（草稿未去重时显式报错而非静默吞掉）', () => {
    const result = channelModelPayloadFromDraft(
      draftOf({
        tags: [
          { text: 'video', color: 'purple' },
          { text: 'video', color: 'green' },
        ],
      }),
    )
    expect(result.ok).toBe(false)
    if (result.ok) return
    expect(result.errors).toContainEqual({ field: 'tags', reason: 'tag_duplicate', detail: '1' })
  })
})

describe('能力规格：解析 / 模板 / 切换能力兼容', () => {
  test('空串按 {} 解析；保留未知字段不丢弃', () => {
    expect(parseCapabilitySpecJson('')).toEqual({ ok: true, spec: {} })
    const parsed = parseCapabilitySpecJson(
      '{"version":1,"capability":"video","operations":["text_to_video"],"customVendor":{"x":1}}',
    )
    expect(parsed.ok).toBe(true)
    if (!parsed.ok) return
    expect(parsed.spec.customVendor).toEqual({ x: 1 })
    const reserialized = parseCapabilitySpecJson(capabilitySpecJson(parsed.spec))
    expect(reserialized.ok && reserialized.spec.customVendor).toEqual({ x: 1 })
  })

  test('字段形状不合法时给出定位路径（inputs / options / resolutions）', () => {
    expect(parseCapabilitySpecJson('{"inputs":{"image":{"min":-1,"max":2}}}')).toEqual({
      ok: false,
      reason: 'invalid_field',
      field: 'inputs.image',
    })
    expect(parseCapabilitySpecJson('{"options":{"quality":{"values":"720p"}}}')).toEqual({
      ok: false,
      reason: 'invalid_field',
      field: 'options.quality',
    })
    expect(parseCapabilitySpecJson('{"resolutions":[{"name":"","width":1,"height":1}]}')).toEqual({
      ok: false,
      reason: 'invalid_field',
      field: 'resolutions[0]',
    })
    expect(parseCapabilitySpecJson('{"operations":[1]}')).toEqual({
      ok: false,
      reason: 'invalid_field',
      field: 'operations',
    })
  })

  test('模板按能力给出操作候选与约束，且自身可通过解析', () => {
    for (const capability of ['text', 'image', 'video', 'audio']) {
      const template = capabilitySpecTemplate(capability)
      const parsed = parseCapabilitySpecJson(template)
      expect(parsed.ok).toBe(true)
      if (parsed.ok) expect(parsed.spec.capability).toBe(capability)
      expect(capabilityOperationCandidates(capability).length).toBeGreaterThan(0)
    }
    expect(capabilityOperationCandidates('video')).toContain('text_to_video')
    expect(capabilityOperationCandidates('unknown')).toEqual([])
  })

  test('切换能力兼容判定：未声明或同能力为 compatible、异能力 mismatch、非法 JSON 为 invalid', () => {
    expect(capabilitySpecCompatibility('{"version":1,"capability":"video"}', 'video')).toBe('compatible')
    expect(capabilitySpecCompatibility('{"version":1,"operations":["text"]}', 'image')).toBe('compatible')
    expect(capabilitySpecCompatibility('{"version":1,"capability":"video"}', 'image')).toBe('mismatch')
    expect(capabilitySpecCompatibility('{oops', 'video')).toBe('invalid')
  })
})

describe('参考视频计费 wire 标记与错误文案映射', () => {
  test('wire 标记往返：true / 1 / on / yes 开启，其余关闭，开启写 true、关闭写空串', () => {
    expect(referenceVideoBillingFromWire('true')).toBe(true)
    expect(referenceVideoBillingFromWire(' TRUE ')).toBe(true)
    expect(referenceVideoBillingFromWire('1')).toBe(true)
    expect(referenceVideoBillingFromWire('on')).toBe(true)
    expect(referenceVideoBillingFromWire('false')).toBe(false)
    expect(referenceVideoBillingFromWire('')).toBe(false)
    expect(referenceVideoBillingFromWire(undefined)).toBe(false)
    expect(referenceVideoBillingToWire(true)).toBe('true')
    expect(referenceVideoBillingToWire(false)).toBe('')
  })

  test('每个错误 reason 都映射到非空 i18n key', () => {
    const keys = [
      channelModelFormErrorKey('channel_required'),
      channelModelFormErrorKey('price_too_precise'),
      channelModelFormErrorKey('capability_config_invalid_field'),
      channelModelFormErrorKey('tag_duplicate'),
    ]
    for (const key of keys) expect(key.startsWith('admin.channelWorkspace.modelForm.')).toBe(true)
  })
})
