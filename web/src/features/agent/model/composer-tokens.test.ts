import { describe, expect, test } from 'bun:test'
import {
  effectiveSkillChips,
  filterComposerCandidates,
  insertToken,
  parseComposerToken,
  removeComposerToken,
  selectableSkillCandidates,
} from './composer-tokens'
import type { SkillSummary } from './types'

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

  test('单独 / 也触发技能候选，区间覆盖整个草稿', () => {
    expect(parseComposerToken('/')).toMatchObject({
      kind: 'skill',
      query: '',
      rangeStart: 0,
      rangeEnd: 1,
    })
  })

  test('前导空白后的 / 只从斜杠开始计区间，前导空白不属于 token', () => {
    expect(parseComposerToken('  /ali')).toMatchObject({
      kind: 'skill',
      query: 'ali',
      rangeStart: 2,
      rangeEnd: 6,
    })
  })

  test('行中（非末尾）的 / 不触发候选，也不应被移除逻辑波及', () => {
    expect(parseComposerToken('行中 /sk 还有后文')).toBeNull()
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

  test('@ mention 仍按原行为插入 `@label` 并补空格', () => {
    const token = parseComposerToken('引用 @镜')!
    expect(insertToken('引用 @镜', token, '@镜头规划')).toBe('引用 @镜头规划 ')
  })
})

describe('removeComposerToken', () => {
  test('单独 / 清除后为空草稿', () => {
    expect(removeComposerToken('/', parseComposerToken('/')!)).toBe('')
    expect(removeComposerToken('', parseComposerToken('') ?? { kind: 'skill', query: '', rangeStart: 0, rangeEnd: 0 })).toBe(
      '',
    )
  })

  test('行首 /ali 整段移除，不留字面 token', () => {
    expect(removeComposerToken('/ali', parseComposerToken('/ali')!)).toBe('')
  })

  test('行尾 token 前的正文与前导空白原样保留', () => {
    expect(removeComposerToken('帮我写 /ali', parseComposerToken('帮我写 /ali')!)).toBe('帮我写 ')
    expect(removeComposerToken('  /ali', parseComposerToken('  /ali')!)).toBe('  ')
  })

  test('仅按 rangeStart/rangeEnd 切片；行中区间移除也不吞前后正文', () => {
    const token = { kind: 'skill' as const, query: 'sk', rangeStart: 3, rangeEnd: 6 }
    expect(removeComposerToken('前文 /sk 后文', token)).toBe('前文  后文')
  })

  test('越界区间被夹紧，不抛错也不丢失草稿', () => {
    const token = { kind: 'skill' as const, query: '', rangeStart: 99, rangeEnd: 120 }
    expect(removeComposerToken('保留正文', token)).toBe('保留正文')
  })
})

function skill(overrides: Partial<SkillSummary> & Pick<SkillSummary, 'id' | 'label'>): SkillSummary {
  return {
    description: '',
    locked: false,
    source: 'installed',
    ...overrides,
  }
}

describe('selectableSkillCandidates', () => {
  const skills: SkillSummary[] = [
    skill({ id: 'sk-default', label: '默认分镜', locked: true, source: 'default' }),
    skill({ id: 'sk-locked', label: '锁定镜头', locked: true }),
    skill({ id: 'sk-align', label: '对齐镜头' }),
    skill({ id: 'sk-tone', label: '调色', source: 'installed' }),
  ]

  test('排除默认 / 锁定技能', () => {
    expect(selectableSkillCandidates(skills, []).map((item) => item.id)).toEqual(['sk-align', 'sk-tone'])
  })

  test('排除已选用户技能，保留其它可选技能', () => {
    expect(selectableSkillCandidates(skills, [' sk-align ', 'sk-default']).map((item) => item.id)).toEqual([
      'sk-tone',
    ])
  })

  test('空 id 与重复默认项不进入候选', () => {
    const withBlank = [...skills, { ...skill({ id: '   ', label: '空' }) }]
    expect(selectableSkillCandidates(withBlank).map((item) => item.id)).toEqual(['sk-align', 'sk-tone'])
  })
})

describe('effectiveSkillChips', () => {
  const skills: SkillSummary[] = [
    skill({ id: 'sk-tone', label: '调色' }),
    skill({ id: 'sk-default', label: '默认分镜', locked: true, source: 'default' }),
    skill({ id: 'sk-locked', label: '锁定镜头', locked: true }),
    skill({ id: 'sk-align', label: '对齐镜头' }),
  ]

  test('默认锁定技能在前，用户已选在后；默认标记 locked', () => {
    expect(effectiveSkillChips(skills, ['sk-align', 'sk-tone'])).toEqual([
      { id: 'sk-default', label: '默认分镜', locked: true },
      { id: 'sk-locked', label: '锁定镜头', locked: true },
      { id: 'sk-align', label: '对齐镜头', locked: false },
      { id: 'sk-tone', label: '调色', locked: false },
    ])
  })

  test('已选 id 与默认重复时只出现一次，且保持 locked 不可移除', () => {
    expect(effectiveSkillChips(skills, ['sk-default', 'sk-align', 'sk-align'])).toEqual([
      { id: 'sk-default', label: '默认分镜', locked: true },
      { id: 'sk-locked', label: '锁定镜头', locked: true },
      { id: 'sk-align', label: '对齐镜头', locked: false },
    ])
  })

  test('目录暂未加载的已选 id 仍展示并可用 id 兜底、可移除', () => {
    expect(effectiveSkillChips([], [' sk-missing '])).toEqual([
      { id: 'sk-missing', label: 'sk-missing', locked: false },
    ])
  })
})
