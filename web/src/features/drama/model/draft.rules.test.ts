import { describe, expect, test } from 'bun:test'
import { canCreate, draftIssues, initialDraft, unavailableQuote } from './draft.rules'

describe('draftIssues / canCreate', () => {
  test('空草稿报出标题 / 原文缺失', () => {
    const issues = draftIssues(initialDraft())
    expect(issues).toContain('titleEmpty')
    expect(issues).toContain('sourceEmpty')
  })

  test('表单齐备即可创建，报价属于独立的后置能力', () => {
    const draft = { ...initialDraft(), title: 'Demo', sourceText: 'Body', modelId: 'm1' }
    expect(draftIssues(draft)).toEqual([])
    expect(canCreate(draft, { known: true, episodeCount: 1, creditsMin: 1, creditsMax: 2 })).toBe(true)
    expect(canCreate(draft, unavailableQuote())).toBe(true)
  })
})

describe('initialDraft', () => {
  test('默认按章分集、9:16、样片审阅，模型与预算留空', () => {
    const draft = initialDraft()
    expect(draft.ratio).toBe('9:16')
    expect(draft.splitMode).toBe('byChapter')
    expect(draft.reviewMode).toBe('sample')
    expect(draft.modelId).toBeNull()
    expect(draft.budgetCap).toBeNull()
  })
})
