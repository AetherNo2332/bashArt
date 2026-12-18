import { describe, expect, test } from 'bun:test'
import { filterModelsByRequirements, resolveDefaultModel, supportsRequirements } from './model-selection'
import type { ModelOption, ModelRequirements } from './types'

const textOnly: ModelRequirements = { text: true, toolCalling: false, streamOutput: true, vision: false }
const withTools: ModelRequirements = { text: true, toolCalling: true, streamOutput: true, vision: false }

const options: ModelOption[] = [
  { id: 'plain', label: 'Plain', requirements: textOnly },
  { id: 'tool', label: 'Tool', requirements: withTools },
]

const plain = options[0]
const tool = options[1]

describe('supportsRequirements', () => {
  test('工具调用需求只匹配开启工具的模型', () => {
    expect(supportsRequirements(plain!, withTools)).toBe(false)
    expect(supportsRequirements(tool!, withTools)).toBe(true)
  })
})

describe('filterModelsByRequirements', () => {
  test('按能力需求过滤目录', () => {
    expect(filterModelsByRequirements(options, withTools).map((item) => item.id)).toEqual(['tool'])
  })
})

describe('resolveDefaultModel', () => {
  test('优先指定 id 且满足需求；否则取首个满足项', () => {
    expect(resolveDefaultModel(options, withTools, 'tool')?.id).toBe('tool')
    expect(resolveDefaultModel(options, withTools, 'plain')?.id).toBe('tool')
    expect(resolveDefaultModel(options, textOnly)?.id).toBe('plain')
  })
})
