import { describe, expect, test } from 'bun:test'
import {
  BATCH_PRICE_COLUMNS,
  batchProtocolCapability,
  batchProtocolErrorKey,
  batchProtocolImpact,
  batchRepriceErrorKey,
  batchRepriceImpact,
  buildBatchRepricePatch,
  emptyBatchRepriceDraft,
  selectBatchModels,
  setBatchPriceValue,
  summarizeBatchModels,
  toggleBatchPriceColumn,
  validateBatchProtocol,
  type BatchRepriceErrorReason,
} from './batch-ops'
import type { ProtocolMetadataDTO } from '@/capabilities/protocol'
import type { AdminChannelModelRecord } from './types'

function model(overrides: Partial<AdminChannelModelRecord> & { id: string }): AdminChannelModelRecord {
  return {
    channelId: 'c1',
    channelName: 'Primary',
    channelEnabled: true,
    modelKey: overrides.id,
    providerModelKey: overrides.id,
    displayName: '',
    channelLabel: '',
    tagsJson: '',
    description: '',
    icon: '',
    capability: 'text',
    protocol: 'openai.chat',
    billingMode: 'fixed_request',
    unitPriceMicrocredits: 1_000_000,
    inputTokenPriceMicrocredits: 0,
    outputTokenPriceMicrocredits: 0,
    cachedTokenPriceMicrocredits: 0,
    cacheWriteTokenPriceMicrocredits: 0,
    priceConfigured: true,
    capabilityConfigJson: '',
    enabled: true,
    sortOrder: 1,
    revision: 1,
    updatedAt: '',
    ...overrides,
  }
}

function protocol(overrides: Partial<ProtocolMetadataDTO> & { id: string }): ProtocolMetadataDTO {
  return {
    version: '1.0.0',
    name: overrides.id,
    vendor: 'vendor',
    categories: ['text'],
    scopes: ['admin.system-channel'],
    enabled: true,
    ...overrides,
  }
}

const PROTOCOLS: ProtocolMetadataDTO[] = [
  protocol({ id: 'openai.chat', name: 'OpenAI Chat', categories: ['text'] }),
  protocol({ id: 'image.gen', name: 'Image Gen', categories: ['image'] }),
  protocol({ id: 'disabled.proto', name: 'Disabled', categories: ['text'], enabled: false }),
]

describe('batch-ops：批量调价草稿与补丁', () => {
  test('未勾选任何列时失败为 no_columns，不产出补丁', () => {
    const result = buildBatchRepricePatch(emptyBatchRepriceDraft())
    expect(result.ok).toBe(false)
    if (!result.ok) {
      expect(result.errors).toEqual([{ field: null, reason: 'no_columns' }])
    }
  })

  test('只勾选单列时补丁只含该列，其余列省略（未勾选列不下发）', () => {
    let draft = emptyBatchRepriceDraft()
    draft = toggleBatchPriceColumn(draft, 'unitPriceMicrocredits', true)
    draft = setBatchPriceValue(draft, 'unitPriceMicrocredits', '1.5')
    const result = buildBatchRepricePatch(draft)
    expect(result).toEqual({
      ok: true,
      patch: { unitPriceMicrocredits: 1_500_000 },
      fields: ['unitPriceMicrocredits'],
    })
    if (result.ok) {
      expect(Object.keys(result.patch)).toEqual(['unitPriceMicrocredits'])
    }
  })

  test('多列同时勾选时各自折算 microcredits 整数并保留全部列', () => {
    let draft = emptyBatchRepriceDraft()
    draft = toggleBatchPriceColumn(draft, 'unitPriceMicrocredits', true)
    draft = setBatchPriceValue(draft, 'unitPriceMicrocredits', '0.25')
    draft = toggleBatchPriceColumn(draft, 'inputTokenPriceMicrocredits', true)
    draft = setBatchPriceValue(draft, 'inputTokenPriceMicrocredits', '2')
    draft = toggleBatchPriceColumn(draft, 'outputTokenPriceMicrocredits', true)
    draft = setBatchPriceValue(draft, 'outputTokenPriceMicrocredits', '3.123456')
    const result = buildBatchRepricePatch(draft)
    expect(result).toEqual({
      ok: true,
      patch: {
        unitPriceMicrocredits: 250_000,
        inputTokenPriceMicrocredits: 2_000_000,
        outputTokenPriceMicrocredits: 3_123_456,
      },
      fields: [
        'unitPriceMicrocredits',
        'inputTokenPriceMicrocredits',
        'outputTokenPriceMicrocredits',
      ],
    })
  })

  test('未勾选列的残留原文不参与校验也不下发', () => {
    let draft = emptyBatchRepriceDraft()
    draft = setBatchPriceValue(draft, 'outputTokenPriceMicrocredits', 'not-a-number')
    draft = toggleBatchPriceColumn(draft, 'unitPriceMicrocredits', true)
    draft = setBatchPriceValue(draft, 'unitPriceMicrocredits', '0')
    const result = buildBatchRepricePatch(draft)
    expect(result.ok).toBe(true)
    if (result.ok) {
      expect(result.patch).toEqual({ unitPriceMicrocredits: 0 })
      expect(Object.keys(result.patch)).toEqual(['unitPriceMicrocredits'])
    }
  })

  test('启用列非法输入按字段返回分类化错误（NaN / 负数 / 超精度 / 超范围 / 空）', () => {
    const cases: Array<[string, BatchRepriceErrorReason]> = [
      ['abc', 'price_nan'],
      ['-1', 'price_negative'],
      ['1.1234567', 'price_too_precise'],
      ['1000001', 'price_out_of_range'],
      ['', 'price_empty'],
    ]
    for (const [input, reason] of cases) {
      let draft = emptyBatchRepriceDraft()
      draft = toggleBatchPriceColumn(draft, 'unitPriceMicrocredits', true)
      draft = setBatchPriceValue(draft, 'unitPriceMicrocredits', input)
      const result = buildBatchRepricePatch(draft)
      expect(result.ok).toBe(false)
      if (!result.ok) {
        expect(result.errors).toEqual([{ field: 'unitPriceMicrocredits', reason }])
      }
    }
  })

  test('多列错误一次性全部返回，不产出半份补丁', () => {
    let draft = emptyBatchRepriceDraft()
    draft = toggleBatchPriceColumn(draft, 'unitPriceMicrocredits', true)
    draft = setBatchPriceValue(draft, 'unitPriceMicrocredits', '-2')
    draft = toggleBatchPriceColumn(draft, 'outputTokenPriceMicrocredits', true)
    draft = setBatchPriceValue(draft, 'outputTokenPriceMicrocredits', 'x')
    const result = buildBatchRepricePatch(draft)
    expect(result.ok).toBe(false)
    if (!result.ok) {
      expect(result.errors).toEqual([
        { field: 'unitPriceMicrocredits', reason: 'price_negative' },
        { field: 'outputTokenPriceMicrocredits', reason: 'price_nan' },
      ])
    }
  })

  test('影响面按当前价格计算改动模型数与逐列改动数；相同值无改动', () => {
    const models = [
      model({ id: 'm1', unitPriceMicrocredits: 1_000_000, outputTokenPriceMicrocredits: 2_000_000 }),
      model({ id: 'm2', unitPriceMicrocredits: 500_000, outputTokenPriceMicrocredits: 2_000_000 }),
    ]
    const changed = batchRepriceImpact(models, {
      unitPriceMicrocredits: 1_000_000,
      outputTokenPriceMicrocredits: 3_000_000,
    })
    expect(changed).toEqual({
      total: 2,
      changed: 2,
      perField: {
        unitPriceMicrocredits: 1,
        inputTokenPriceMicrocredits: 0,
        outputTokenPriceMicrocredits: 2,
      },
    })
    const unchanged = batchRepriceImpact(models, {
      unitPriceMicrocredits: 1_000_000,
    })
    expect(unchanged.changed).toBe(1)
    expect(batchRepriceImpact(models, {}).changed).toBe(0)
  })

  test('选中模型按勾选顺序解析，缺失 id 被忽略；摘要展示名与渠道兜底', () => {
    const models = [
      model({ id: 'm1', displayName: 'Model One', channelName: 'Primary' }),
      model({ id: 'm2', displayName: '', modelKey: 'gpt-x', channelId: 'c2', channelName: '' }),
    ]
    const selected = selectBatchModels(models, ['m2', 'missing', 'm1'])
    expect(selected.map((item) => item.id)).toEqual(['m2', 'm1'])
    const summaries = summarizeBatchModels(selected)
    expect(summaries[0]).toMatchObject({ id: 'm2', name: 'gpt-x', channelName: 'c2' })
    expect(summaries[1]).toMatchObject({ id: 'm1', name: 'Model One', channelName: 'Primary' })
  })

  test('价格列描述符覆盖三列且 i18n key 唯一', () => {
    expect(BATCH_PRICE_COLUMNS.map((column) => column.field)).toEqual([
      'unitPriceMicrocredits',
      'inputTokenPriceMicrocredits',
      'outputTokenPriceMicrocredits',
    ])
    expect(new Set(BATCH_PRICE_COLUMNS.map((column) => column.labelKey)).size).toBe(3)
  })

  test('调价错误 reason → i18n key 唯一映射', () => {
    expect(batchRepriceErrorKey('no_columns')).toBe('admin.channelWorkspace.batchReprice.error.noColumns')
    expect(batchRepriceErrorKey('price_out_of_range')).toBe(
      'admin.channelWorkspace.batchReprice.error.priceOutOfRange',
    )
  })
})

describe('batch-ops：批量修改协议', () => {
  test('能力一致时返回该能力，混合能力 / 缺失能力标记 mixed', () => {
    expect(
      batchProtocolCapability([
        model({ id: 'm1', capability: 'text' }),
        model({ id: 'm2', capability: 'TEXT' }),
      ]),
    ).toEqual({ capability: 'text', mixed: false })
    expect(
      batchProtocolCapability([
        model({ id: 'm1', capability: 'text' }),
        model({ id: 'm2', capability: 'video' }),
      ]),
    ).toEqual({ capability: '', mixed: true })
    expect(
      batchProtocolCapability([
        model({ id: 'm1', capability: 'text' }),
        model({ id: 'm2', capability: '' }),
      ]),
    ).toEqual({ capability: '', mixed: true })
    expect(batchProtocolCapability([])).toEqual({ capability: '', mixed: false })
  })

  test('协议空值 / 无模型失败，合法目标返回去空白后的协议 id', () => {
    const models = [model({ id: 'm1' })]
    expect(validateBatchProtocol([], PROTOCOLS, 'openai.chat')).toEqual({
      ok: false,
      reason: 'no_models',
    })
    expect(validateBatchProtocol(models, PROTOCOLS, '')).toEqual({
      ok: false,
      reason: 'protocol_empty',
    })
    expect(validateBatchProtocol(models, PROTOCOLS, '   ')).toEqual({
      ok: false,
      reason: 'protocol_empty',
    })
    expect(validateBatchProtocol(models, PROTOCOLS, ' openai.chat ')).toEqual({
      ok: true,
      protocol: 'openai.chat',
    })
  })

  test('协议不存在 / 已停用 / 不支持当前能力按分类失败；目录为空时不伪造不存在', () => {
    const textModels = [model({ id: 'm1', capability: 'text' })]
    expect(validateBatchProtocol(textModels, PROTOCOLS, 'missing')).toEqual({
      ok: false,
      reason: 'protocol_not_found',
    })
    expect(validateBatchProtocol(textModels, PROTOCOLS, 'disabled.proto')).toEqual({
      ok: false,
      reason: 'protocol_disabled',
    })
    expect(validateBatchProtocol(textModels, PROTOCOLS, 'image.gen')).toEqual({
      ok: false,
      reason: 'capability_mismatch',
    })
    expect(validateBatchProtocol(textModels, [], 'openai.chat')).toEqual({
      ok: true,
      protocol: 'openai.chat',
    })
  })

  test('混合能力时不过滤能力，协议存在于目录即可通过', () => {
    const mixedModels = [
      model({ id: 'm1', capability: 'text' }),
      model({ id: 'm2', capability: 'image' }),
    ]
    expect(validateBatchProtocol(mixedModels, PROTOCOLS, 'image.gen')).toEqual({
      ok: true,
      protocol: 'image.gen',
    })
  })

  test('影响面只统计当前协议不同的模型；目标为空或全部一致时 changed 为 0', () => {
    const models = [
      model({ id: 'm1', protocol: 'legacy.chat' }),
      model({ id: 'm2', protocol: 'openai.chat' }),
      model({ id: 'm3', protocol: '' }),
    ]
    expect(batchProtocolImpact(models, 'openai.chat')).toEqual({ total: 3, changed: 2 })
    expect(batchProtocolImpact(models, '')).toEqual({ total: 3, changed: 0 })
    expect(
      batchProtocolImpact([model({ id: 'm1', protocol: 'openai.chat' })], 'openai.chat'),
    ).toEqual({ total: 1, changed: 0 })
  })

  test('协议错误 reason → i18n key 唯一映射', () => {
    expect(batchProtocolErrorKey('protocol_empty')).toBe(
      'admin.channelWorkspace.batchProtocol.error.empty',
    )
    expect(batchProtocolErrorKey('capability_mismatch')).toBe(
      'admin.channelWorkspace.batchProtocol.error.capabilityMismatch',
    )
  })
})
