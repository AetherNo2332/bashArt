import { describe, expect, test } from 'bun:test'
import { capabilityIncompatibilities, type CanvasModelCapability } from './model-capability'
import type { CanvasNode } from './types'

function nodeOf(settings: CanvasNode['settings']): CanvasNode {
  return {
    id: 'n1',
    type: 'image',
    rawType: 'image',
    scopeId: null,
    version: 1,
    fields: {},
    settings,
    runtime: {},
    slots: {},
  }
}

const CAPABILITY: CanvasModelCapability = {
  modelRef: 'target',
  capability: 'image',
  options: {
    ratio: { values: ['1:1', '16:9'] },
    quality: { values: ['high'] },
    resolution: { values: [] },
  },
}

describe('capabilityIncompatibilities', () => {
  test('目标模型支持当前设定：无冲突（ratio 原样保留）', () => {
    expect(capabilityIncompatibilities(nodeOf({ ratio: '16:9', quality: 'high' }), CAPABILITY)).toEqual([])
  })

  test('目标模型不支持当前设定：列出全部冲突字段与值', () => {
    expect(
      capabilityIncompatibilities(nodeOf({ ratio: '4:3', quality: 'ultra', sizeSource: 'manual' }), CAPABILITY),
    ).toEqual([
      { key: 'quality', value: 'ultra' },
      { key: 'ratio', value: '4:3' },
    ])
  })

  test('空 / auto / any 保留；sizeSource=reference 跳过尺寸键；能力未声明或 values 为空表示不限', () => {
    expect(capabilityIncompatibilities(nodeOf({ ratio: 'auto', quality: '' }), CAPABILITY)).toEqual([])
    expect(
      capabilityIncompatibilities(nodeOf({ sizeSource: 'reference', ratio: '4:3', size: 'odd' }), CAPABILITY),
    ).toEqual([])
    expect(
      capabilityIncompatibilities(nodeOf({ resolution: '8k', duration: '99' }), CAPABILITY),
    ).toEqual([])
  })
})