import { describe, expect, test } from 'bun:test'
import {
  filterComposerCandidates,
  insertToken,
  parseComposerToken,
} from './composer-tokens'

describe('parseComposerToken', () => {
  test('行首斜杠触发技能候选，取斜杠后查询', () => {
    const token = parseComposerToken('/sk')
    expect(token).toMatchObject({ kind: 'skill', query: 'sk', rangeStart: 0 })
  })

  test('空白后斜杠同样触发，区间从前缀后开始', () => {
    const token = parseComposerToken('帮我写 /dr')
    expect(token).toMatchObject({ kind: 'skill', query: 'dr', rangeStart: 4 })
  })

  test('@ 触发引用候选', () => {
    const token = parseComposerToken('引用 @node')
    expect(token).toMatchObject({ kind: 'mention', query: 'node', rangeStart: 3 })
  })

  test('无触发前缀返回 null', () => {
    expect(parseComposerToken('普通文本')).toBeNull()
  })
})

describe('filterComposerCandidates', () => {
  const items = [
    { id: '1', label: '短剧构思', description: '主题人物冲突' },
    { id: '2', label: '镜头规划', description: '景别动作节奏' },
  ]

  test('空查询原样返回', () => {
    expect(filterComposerCandidates('', items)).toHaveLength(2)
  })

  test('按名称或描述包含过滤', () => {
    expect(filterComposerCandidates('镜头', items)).toHaveLength(1)
    expect(filterComposerCandidates('冲突', items)).toHaveLength(1)
  })
})

describe('insertToken', () => {
  test('替换 token 区间并尾部补空格', () => {
    const token = parseComposerToken('/sk')!
    expect(insertToken('/sk', token, '@[skill:1]')).toBe('@[skill:1] ')
  })
})
