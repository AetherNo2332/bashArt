import { describe, expect, test } from 'bun:test'
import {
  SKILL_PROMPT_CHAR_LIMIT,
  buildSkillPromptBudget,
  effectiveSkillIds,
  estimateSkillTokens,
  utf8ByteLength,
} from './skill-prompt-budget'

describe('skill prompt budget', () => {
  test('UTF-8 byte and token estimates follow the skills capability byte口径', () => {
    expect(utf8ByteLength('abc')).toBe(3)
    expect(utf8ByteLength('技能')).toBe(6)
    expect(utf8ByteLength('a😀')).toBe(5)
    expect(estimateSkillTokens('技能')).toBe(2)
    expect(estimateSkillTokens('')).toBe(0)
  })

  test('defaults ∪ selected is deduplicated with defaults first', () => {
    expect(effectiveSkillIds([{ id: 'def-b' }, { id: 'def-a' }], ['user-x', 'def-a', 'user-x'])).toEqual([
      'def-b',
      'def-a',
      'user-x',
    ])
  })

  test('sums chars, keeps server tokens, counts only known instruction blocks, and warns over the cap', () => {
    const limit = 20
    const budget = buildSkillPromptBudget(
      [
        { id: 'a', name: 'Alpha', version: 'v2', instructions: '1234567890', estimatedTokens: 7 },
        { id: 'a', name: 'Duplicate', instructions: 'ignored' },
        { id: 'b', name: 'Beta', instructions: '123456789012345' },
        { id: 'c', name: 'Missing' },
      ],
      limit,
    )
    expect(budget.entries.map((entry) => entry.id)).toEqual(['a', 'b', 'c'])
    expect(budget.entries[0]).toMatchObject({ chars: 10, tokens: 7, missingInstructions: false })
    expect(budget.entries[1]).toMatchObject({ chars: 15, tokens: 4, missingInstructions: false })
    expect(budget.entries[2]).toMatchObject({ chars: 0, tokens: 0, missingInstructions: true })
    expect(budget.totalChars).toBe(25)
    expect(budget.totalTokens).toBe(11)
    expect(budget.exceeded).toBe(true)
    expect(budget.overBy).toBe(5)
    expect(budget.missingInstructions).toBe(1)
    expect(budget.limitChars).toBe(limit)
    expect(budget.preview).toContain('## Alpha (v2) [a]')
    expect(budget.preview).not.toContain('Duplicate')
    expect(budget.preview.length).toBe(limit)
    expect(budget.previewTruncated).toBe(true)
  })

  test('uses the shared 16,000 character limit by default', () => {
    expect(SKILL_PROMPT_CHAR_LIMIT).toBe(16_000)
    const budget = buildSkillPromptBudget([{ id: 'a', instructions: 'x'.repeat(16_001) }])
    expect(budget.exceeded).toBe(true)
    expect(budget.overBy).toBe(1)
  })
})
