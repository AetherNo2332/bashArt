import { describe, expect, test } from 'bun:test'
import { capabilitySpecFromJson, summarizeCapabilitySpec } from './logical-capability-view'
import type { CapabilitySpec } from './capability-specs'

function spec(partial: Partial<CapabilitySpec>): CapabilitySpec {
  return { version: 1, capability: 'image', operations: [], inputs: {}, options: {}, resolutions: [], ...partial }
}

describe('capabilitySpecFromJson', () => {
  test('空串 / 非法 JSON / 非规格对象返回 null，不伪造来源', () => {
    expect(capabilitySpecFromJson('')).toBeNull()
    expect(capabilitySpecFromJson('{not-json')).toBeNull()
    expect(capabilitySpecFromJson('{"operations":"no"}')).toBeNull()
    expect(capabilitySpecFromJson('{"capability":"image","operations":["text_to_image"]}')).not.toBeNull()
  })
})

describe('summarizeCapabilitySpec', () => {
  test('空规格 / null 返回空令牌（视图层展示基础能力）', () => {
    expect(summarizeCapabilitySpec(null)).toEqual([])
    expect(summarizeCapabilitySpec(undefined)).toEqual([])
    expect(summarizeCapabilitySpec(spec({}))).toEqual([])
  })

  test('派生 operations、参考素材区间、枚举值域与数值范围令牌', () => {
    const tokens = summarizeCapabilitySpec(spec({
      operations: ['text_to_image'],
      inputs: { image: { min: 1, max: 4 } },
      options: {
        size: { values: ['1:1', '16:9'] },
        quality: { min: 0, max: 100, step: 1 },
      },
      resolutions: [{ name: 'square', width: 1024, height: 1024 }],
    }))
    expect(tokens).toEqual([
      { kind: 'operation', name: 'text_to_image' },
      { kind: 'input', name: 'image', min: 1, max: 4 },
      { kind: 'optionValues', name: 'size', values: ['1:1', '16:9'] },
      { kind: 'optionRange', name: 'quality', min: 0, max: 100, step: 1 },
    ])
  })

  test('不修改入参规格', () => {
    const source = spec({ operations: ['text_to_image'], inputs: { image: { min: 1, max: 2 } } })
    summarizeCapabilitySpec(source)
    expect(source.inputs).toEqual({ image: { min: 1, max: 2 } })
    expect(source.operations).toEqual(['text_to_image'])
  })
})
