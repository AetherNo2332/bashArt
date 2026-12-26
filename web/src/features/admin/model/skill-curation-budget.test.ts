import { describe, expect, test } from 'bun:test'
import { buildDefaultsBudget, pickSkillEntryFile } from './skill-curation-budget'
import type { AdminAgentSkillDefaultItem, AdminSkillDetail, AdminSkillFile } from './types'

function file(path: string, content = path): AdminSkillFile {
  return {
    id: path,
    skillId: 'sk-1',
    versionId: 'ver-1',
    path,
    content,
    mimeType: 'text/markdown',
    sizeBytes: content.length,
    createdAt: '',
    updatedAt: '',
  }
}

function item(
  overrides: Partial<AdminAgentSkillDefaultItem> & { skillId: string },
): AdminAgentSkillDefaultItem {
  return {
    scope: 'global',
    versionId: 'ver-1',
    sortOrder: 0,
    enabled: true,
    revision: 1,
    updatedBy: '',
    updatedAt: '',
    skillName: '',
    skillStatus: 'published',
    fileCount: 1,
    totalBytes: 0,
    estimatedTokens: 0,
    dangling: false,
    ...overrides,
    skillId: overrides.skillId,
  }
}

function detail(
  skillId: string,
  files: AdminSkillFile[],
  currentVersionId = 'ver-1',
  versions: AdminSkillDetail['versions'] = [],
): AdminSkillDetail {
  return {
    id: skillId,
    slug: skillId,
    ownerUserId: 'u-1',
    scope: 'marketplace',
    name: `Skill ${skillId}`,
    summary: '',
    status: 'published',
    tags: [],
    iconResourceId: '',
    categoryId: '',
    currentVersionId,
    versionLabel: '1.0.0',
    fileCount: files.length,
    totalBytes: files.reduce((sum, entry) => sum + entry.sizeBytes, 0),
    revision: 1,
    createdAt: '',
    updatedAt: '',
    versions,
    files,
  }
}

describe('skill curation budget helpers', () => {
  test('pickSkillEntryFile mirrors backend precedence', () => {
    expect(
      pickSkillEntryFile([file('docs/notes.md'), file('docs/SKILL.MD', 'body')])?.path,
    ).toBe('docs/SKILL.MD')
    expect(pickSkillEntryFile([file('notes.txt'), file('guide.markdown'), file('x.md')])?.path).toBe(
      'guide.markdown',
    )
    expect(pickSkillEntryFile([file('b.txt'), file('a.json')])?.path).toBe('b.txt')
    expect(pickSkillEntryFile([])).toBeNull()
  })

  test('buildDefaultsBudget uses enabled current-version bodies only and keeps unknown chars out', () => {
    const current = detail('sk-current', [file('SKILL.md', 'hello world')], 'ver-2', [
      { id: 'ver-1', skillId: 'sk-current', versionLabel: '1.0.0', summary: '', createdBy: '', createdAt: '' },
      { id: 'ver-2', skillId: 'sk-current', versionLabel: '2.0.0', summary: '', createdBy: '', createdAt: '' },
    ])
    const old = detail(
      'sk-old',
      [file('SKILL.md', 'NEW BODY MUST NOT LEAK')],
      'ver-2',
      [
        { id: 'ver-1', skillId: 'sk-old', versionLabel: '1.0.0', summary: '', createdBy: '', createdAt: '' },
        { id: 'ver-2', skillId: 'sk-old', versionLabel: '2.0.0', summary: '', createdBy: '', createdAt: '' },
      ],
    )
    const budget = buildDefaultsBudget(
      [
        item({ skillId: 'sk-current', versionId: 'ver-2', skillName: 'Current', estimatedTokens: 7 }),
        item({ skillId: 'sk-old', versionId: 'ver-1', skillName: 'Old', estimatedTokens: 11 }),
        item({ skillId: 'sk-off', versionId: 'ver-2', enabled: false, skillName: 'Off' }),
      ],
      {
        'sk-current': { status: 'ready', detail: current },
        'sk-old': { status: 'ready', detail: old },
        'sk-off': { status: 'missing', detail: null },
      },
    )

    expect(budget.enabled.totalChars).toBe('hello world'.length)
    expect(budget.enabled.exceeded).toBe(false)
    expect(budget.enabled.missingInstructions).toBe(1)
    expect(budget.enabled.totalTokens).toBe(7 + 11)
    expect(budget.enabled.preview).toContain('hello world')
    expect(budget.enabled.preview).not.toContain('NEW BODY MUST NOT LEAK')
    expect(budget.items['sk-current']?.reason).toBe('ready')
    expect(budget.items['sk-current']?.chars).toBe('hello world'.length)
    expect(budget.items['sk-current']?.versionLabel).toBe('2.0.0')
    expect(budget.items['sk-old']?.reason).toBe('historical-version')
    expect(budget.items['sk-old']?.chars).toBeNull()
    expect(budget.items['sk-old']?.tokens).toBe(11)
    expect(budget.items['sk-off']?.enabled).toBe(false)
    expect(budget.items['sk-off']?.reason).toBe('missing-detail')
  })
})
