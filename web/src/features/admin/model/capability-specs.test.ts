import { describe, expect, test } from 'bun:test'
import {
  capabilitySpecFromChannelModel,
  capabilitySourceError,
  mergeCapabilitySpecs,
  normalizeCapabilitySpecForSources,
  sanitizeDefaults,
  type CapabilitySourceError,
  type CapabilitySpec,
} from './capability-specs'
import type { AdminChannelModelRecord } from './types'

function record(overrides: Partial<AdminChannelModelRecord> = {}): AdminChannelModelRecord {
  return {
    id: 'cm-1',
    channelId: 'ch-1',
    channelName: 'Channel',
    channelEnabled: true,
    modelKey: 'model-key',
    providerModelKey: 'provider-key',
    displayName: 'Model',
    channelLabel: 'Channel',
    tagsJson: '[]',
    description: '',
    icon: '',
    capability: 'image',
    protocol: '',
    billingMode: 'fixed_request',
    unitPriceMicrocredits: 0,
    inputTokenPriceMicrocredits: 0,
    outputTokenPriceMicrocredits: 0,
    cachedTokenPriceMicrocredits: 0,
    cacheWriteTokenPriceMicrocredits: 0,
    priceConfigured: false,
    capabilityConfigJson: '',
    enabled: true,
    sortOrder: 0,
    revision: 0,
    updatedAt: '',
    ...overrides,
  }
}

function spec(partial: Partial<CapabilitySpec> = {}): CapabilitySpec {
  return {
    version: 1,
    capability: 'image',
    operations: [],
    inputs: {},
    options: {},
    resolutions: [],
    ...partial,
  }
}

describe('capabilitySpecFromChannelModel：渠道来源推导', () => {
  test('text 规格：operations / inputs 保留', () => {
    const source = capabilitySpecFromChannelModel(
      record({
        capability: 'text',
        capabilityConfigJson: JSON.stringify({
          version: 1,
          capability: 'text',
          operations: ['text'],
          inputs: { image: { min: 0, max: 2 } },
        }),
      }),
    )
    expect(source.error).toBeNull()
    expect(source.spec?.capability).toBe('text')
    expect(source.spec?.operations).toEqual(['text'])
    expect(source.spec?.inputs?.image).toEqual({ min: 0, max: 2 })
  })

  test('image 规格：options 值域与 resolutions 保留', () => {
    const source = capabilitySpecFromChannelModel(
      record({
        capability: 'image',
        capabilityConfigJson: JSON.stringify({
          version: 1,
          capability: 'image',
          operations: ['text_to_image'],
          options: { size: { values: ['1K', '2K'] } },
          resolutions: [{ name: '1024x1024', width: 1024, height: 1024 }],
        }),
      }),
    )
    expect(source.error).toBeNull()
    expect(source.spec?.options?.size).toEqual({ values: ['1K', '2K'] })
    expect(source.spec?.resolutions).toEqual([{ name: '1024x1024', width: 1024, height: 1024 }])
  })

  test('video 规格：多类参考素材区间保留', () => {
    const source = capabilitySpecFromChannelModel(
      record({
        capability: 'video',
        capabilityConfigJson: JSON.stringify({
          version: 1,
          capability: 'video',
          operations: ['text_to_video', 'image_to_video'],
          inputs: { image: { min: 0, max: 4 }, video: { min: 0, max: 1 }, audio: { min: 0, max: 1 } },
        }),
      }),
    )
    expect(source.error).toBeNull()
    expect(source.spec?.operations).toEqual(['text_to_video', 'image_to_video'])
    expect(source.spec?.inputs?.video).toEqual({ min: 0, max: 1 })
  })

  test('audio 空规格保留空 operations（后端通配语义）并按记录能力归一', () => {
    const source = capabilitySpecFromChannelModel(record({ capability: 'audio', capabilityConfigJson: '{}' }))
    expect(source.error).toBeNull()
    expect(source.spec?.capability).toBe('audio')
    expect(source.spec?.operations).toEqual([])
    expect(capabilitySourceError('audio', [source.spec!], spec({ capability: 'audio', operations: ['any_operation'] }))).toBeUndefined()
  })

  test('非法 JSON 返回 invalid_json，不伪造规格', () => {
    const source = capabilitySpecFromChannelModel(record({ capabilityConfigJson: '{' }))
    expect(source.spec).toBeNull()
    expect(source.error?.reason).toBe('invalid_json')
  })

  test('非对象返回 invalid_shape', () => {
    const source = capabilitySpecFromChannelModel(record({ capabilityConfigJson: '[]' }))
    expect(source.spec).toBeNull()
    expect(source.error?.reason).toBe('invalid_shape')
  })

  test('字段形状不符返回 invalid_field 与定位字段', () => {
    const source = capabilitySpecFromChannelModel(
      record({ capabilityConfigJson: JSON.stringify({ operations: ['ok', 42] }) }),
    )
    expect(source.spec).toBeNull()
    expect(source.error?.reason).toBe('invalid_field')
    expect(source.error?.field).toBe('operations')
  })
})

describe('mergeCapabilitySpecs：多来源合并', () => {
  test('operations 取并集并去重', () => {
    const merged = mergeCapabilitySpecs('image', [
      spec({ operations: ['text_to_image', 'image_to_image'] }),
      spec({ operations: ['text_to_image'] }),
    ])
    expect(merged.operations).toEqual(['text_to_image', 'image_to_image'])
  })

  test('inputs 取最宽覆盖区间', () => {
    const merged = mergeCapabilitySpecs('image', [
      spec({ inputs: { image: { min: 0, max: 2 } } }),
      spec({ inputs: { image: { min: 1, max: 4 } } }),
    ])
    expect(merged.inputs?.image).toEqual({ min: 0, max: 4 })
  })

  test('options 枚举值取并集', () => {
    const merged = mergeCapabilitySpecs('image', [
      spec({ options: { size: { values: ['1K', '2K'] } } }),
      spec({ options: { size: { values: ['2K', '4K'] } } }),
    ])
    expect(merged.options?.size).toEqual({ values: ['1K', '2K', '4K'] })
  })

  test('options 数值范围合并为最宽覆盖区间', () => {
    const merged = mergeCapabilitySpecs('image', [
      spec({ options: { count: { min: 1, max: 4 } } }),
      spec({ options: { count: { min: 2, max: 8, step: 1 } } }),
    ])
    expect(merged.options?.count?.min).toBe(1)
    expect(merged.options?.count?.max).toBe(8)
  })

  test('含通配 `*` 的来源保留通配并合并具体值', () => {
    const merged = mergeCapabilitySpecs('image', [
      spec({ options: { size: { values: ['*'] } } }),
      spec({ options: { size: { values: ['1K', '2K'] } } }),
    ])
    expect(merged.options?.size?.values).toContain('*')
    expect(merged.options?.size?.values).toContain('1K')
  })

  test('resolutions 按名称去重合并', () => {
    const merged = mergeCapabilitySpecs('video', [
      spec({ capability: 'video', resolutions: [{ name: '720p', width: 1280, height: 720 }] }),
      spec({ capability: 'video', resolutions: [{ name: '720p', width: 1280, height: 720 }, { name: '1080p', width: 1920, height: 1080 }] }),
    ])
    expect(merged.resolutions).toEqual([
      { name: '720p', width: 1280, height: 720 },
      { name: '1080p', width: 1920, height: 1080 },
    ])
  })

  test('能力不匹配的来源不参与合并', () => {
    const merged = mergeCapabilitySpecs('image', [
      spec({ capability: 'text', operations: ['text'] }),
      spec({ capability: 'image', operations: ['text_to_image'] }),
    ])
    expect(merged.operations).toEqual(['text_to_image'])
  })

  test('无匹配来源返回该能力空规格', () => {
    const merged = mergeCapabilitySpecs('image', [])
    expect(merged.capability).toBe('image')
    expect(merged.operations).toEqual(expect.any(Array))
    expect(merged.inputs).toEqual({})
    expect(merged.options).toEqual({})
  })
})

describe('normalizeCapabilitySpecForSources：按来源归一与通配修复', () => {
  test('历史 `*` 通配值域补回来源具体值并保留通配', () => {
    const sources = [spec({ options: { size: { values: ['1K', '2K'] } } })]
    const normalized = normalizeCapabilitySpecForSources(
      spec({ options: { size: { values: ['*'] } } }),
      sources,
    )
    expect(normalized?.options?.size?.values).toContain('1K')
    expect(normalized?.options?.size?.values).toContain('*')
  })

  test('选中值域裁剪到来源支持值；被裁剪空时回落到来源约束', () => {
    const sources = [spec({ options: { size: { values: ['1K', '2K'] } } })]
    const kept = normalizeCapabilitySpecForSources(
      spec({ options: { size: { values: ['1K', '4K'] } } }),
      sources,
    )
    expect(kept?.options?.size?.values).toEqual(['1K'])
    const dropped = normalizeCapabilitySpecForSources(
      spec({ options: { size: { values: ['4K'] } } }),
      sources,
    )
    expect(dropped?.options?.size).toEqual({ values: ['1K', '2K'] })
  })

  test('当前无 resolutions 时回落到来源 resolutions', () => {
    const sources = [spec({ resolutions: [{ name: '720p', width: 1280, height: 720 }] })]
    const normalized = normalizeCapabilitySpecForSources(spec({ resolutions: [] }), sources)
    expect(normalized?.resolutions).toEqual([{ name: '720p', width: 1280, height: 720 }])
  })

  test('value 为 undefined 原样返回', () => {
    expect(normalizeCapabilitySpecForSources(undefined, [])).toBeUndefined()
  })
})

describe('capabilitySourceError：来源覆盖校验', () => {
  test('无来源返回 no_source', () => {
    expect(capabilitySourceError('image', [])).toEqual({ reason: 'no_source' })
  })

  test('当前未选生成方式而线路均支持生成方式时返回 operation_missing', () => {
    const sources = [spec({ operations: ['text_to_image'] })]
    expect(capabilitySourceError('image', sources, spec({ operations: [] }))).toEqual({
      reason: 'operation_missing',
    })
  })

  test('当前生成方式不受线路支持时返回 operation_unsupported', () => {
    const sources = [spec({ operations: ['text_to_image'] })]
    expect(capabilitySourceError('image', sources, spec({ operations: ['image_to_image'] }))).toEqual({
      reason: 'operation_unsupported',
      operation: 'image_to_image',
    })
  })

  test('输入数量超出线路覆盖时返回 input_uncovered', () => {
    const sources = [spec({ inputs: { image: { min: 0, max: 2 } } })]
    const error = capabilitySourceError('image', sources, spec({ inputs: { image: { min: 0, max: 5 } } }))
    expect(error).toEqual({ reason: 'input_uncovered', name: 'image' })
  })

  test('选项值超出线路覆盖时返回 option_uncovered', () => {
    const sources = [spec({ options: { size: { values: ['1K', '2K'] } } })]
    const error = capabilitySourceError('image', sources, spec({ options: { size: { values: ['4K'] } } }))
    expect(error).toEqual({ reason: 'option_uncovered', name: 'size' })
  })

  test('被来源覆盖时返回 undefined', () => {
    const sources = [
      spec({ operations: ['text_to_image'], inputs: { image: { min: 0, max: 2 } }, options: { size: { values: ['1K', '2K'] } } }),
    ]
    const current = spec({
      operations: ['text_to_image'],
      inputs: { image: { min: 0, max: 1 } },
      options: { size: { values: ['1K'] } },
    })
    expect(capabilitySourceError('image', sources, current)).toBeUndefined()
  })
})

describe('sanitizeDefaults：默认参数清理', () => {
  const current = spec({
    options: {
      size: { values: ['1K', '2K'] },
      count: { min: 1, max: 4, step: 1 },
      enabled: { values: [false, true] },
    },
  })

  test('`*` 替换为值域首个具体值', () => {
    expect(sanitizeDefaults(current, { size: '*' })).toEqual({ size: '1K' })
  })

  test('约束不含的值被丢弃；未知选项被丢弃', () => {
    expect(sanitizeDefaults(current, { size: '4K', unknown: 'x' })).toEqual({})
  })

  test('非法类型不进入数值约束', () => {
    expect(sanitizeDefaults(current, { count: 'many' })).toEqual({})
  })

  test('合法字符串 / 数字 / 布尔保留类型', () => {
    expect(sanitizeDefaults(current, { size: '2K', count: 2, enabled: true })).toEqual({
      size: '2K',
      count: 2,
      enabled: true,
    })
  })

  test('defaults 缺省返回空对象', () => {
    expect(sanitizeDefaults(current, undefined)).toEqual({})
  })
})
