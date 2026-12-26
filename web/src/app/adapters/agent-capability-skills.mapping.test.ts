// 必须先于 `@/features/agent`（UI 模块图）初始化：见 capabilities/agent/test-dom.test.ts 注释。
import '@/capabilities/agent/test-dom.test'
import { describe, expect, test } from 'bun:test'
import type { AgentManagementPort } from '@/capabilities/agent'
import type { ResolvedSkillsSnapshotDTO, SkillsCatalogPort } from '@/capabilities/skills'
import { createAgentCapabilityPorts } from './agent-capability-ports'

describe('createAgentCapabilityPorts listSkills 技能目录映射', () => {
  test('经 resolveSkills 投影 SkillSummary 并透传 category / instructions / bytes / estimatedTokens', async () => {
    const scopes: Array<string | undefined> = []
    const snapshot: ResolvedSkillsSnapshotDTO = {
      scope: 'platform',
      items: [
        {
          skillId: 'sk-default',
          slug: 'default-skill',
          name: 'Default Skill',
          summary: 'Always on',
          categoryId: 'cat-writing',
          scope: 'platform',
          source: 'default',
          versionId: 'ver-1',
          versionLabel: 'v1',
          entryPath: 'SKILL.md',
          files: [],
          instructions: '# Default\nUse always.',
          bytes: 22,
          estimatedTokens: 11,
          sortOrder: 0,
        },
        {
          skillId: 'sk-user',
          slug: 'user-skill',
          name: 'User Skill',
          summary: 'Mine',
          categoryId: '',
          scope: 'platform',
          source: 'user',
          versionId: 'ver-2',
          versionLabel: 'v2',
          entryPath: 'SKILL.md',
          files: [],
          instructions: '# User\nCustom.',
          bytes: 14,
          estimatedTokens: 7,
          sortOrder: 1,
        },
      ],
      totalBytes: 36,
      estimatedTokens: 18,
    }
    const skills: Pick<SkillsCatalogPort, 'resolveSkills'> = {
      async resolveSkills(scope, signal) {
        scopes.push(scope)
        expect(signal).toBeUndefined()
        return snapshot
      },
    }
    const ports = createAgentCapabilityPorts({} as AgentManagementPort, { accountScope: 'u1', skills })
    const items = await ports.transport.listSkills({ kind: 'platform', id: 'self' })

    expect(scopes).toEqual(['platform'])
    expect(items).toEqual([
      {
        id: 'sk-default',
        label: 'Default Skill',
        description: 'Always on',
        category: 'cat-writing',
        locked: true,
        version: 'v1',
        source: 'default',
        instructions: '# Default\nUse always.',
        bytes: 22,
        estimatedTokens: 11,
      },
      {
        id: 'sk-user',
        label: 'User Skill',
        description: 'Mine',
        category: '',
        locked: false,
        version: 'v2',
        source: 'installed',
        instructions: '# User\nCustom.',
        bytes: 14,
        estimatedTokens: 7,
      },
    ])
    expect(items[0]?.category).toBe('cat-writing')
    // DTO 的 categoryId 是唯一来源：空字符串照实透传，不在适配器里编造分类。
    expect(items[1]?.category).toBe('')
  })

  test('经 getCuration / listCategories 将分类 UUID 解析为可读名，无法解析的 UUID 置空不泄漏', async () => {
    const curationCatId = '11111111-1111-4111-8111-111111111111'
    const personalCatId = '22222222-2222-4222-8222-222222222222'
    const unknownCatId = '33333333-3333-4333-8333-333333333333'
    const skills = {
      async resolveSkills(): Promise<ResolvedSkillsSnapshotDTO> {
        return {
          scope: 'platform',
          items: [
            {
              skillId: 's-curation',
              slug: 's-curation',
              name: 'Curation Skill',
              summary: 'Curated',
              categoryId: curationCatId,
              scope: 'marketplace',
              source: 'user',
              versionId: 'v1',
              versionLabel: 'v1',
              entryPath: 'SKILL.md',
              files: [],
              instructions: 'a',
              bytes: 1,
              estimatedTokens: 1,
              sortOrder: 0,
            },
            {
              skillId: 's-personal',
              slug: 's-personal',
              name: 'Personal Skill',
              summary: 'Personal',
              categoryId: personalCatId,
              scope: 'user',
              source: 'user',
              versionId: 'v1',
              versionLabel: 'v1',
              entryPath: 'SKILL.md',
              files: [],
              instructions: 'b',
              bytes: 1,
              estimatedTokens: 1,
              sortOrder: 1,
            },
            {
              skillId: 's-unknown',
              slug: 's-unknown',
              name: 'Unknown Cat Skill',
              summary: 'Other user category',
              categoryId: unknownCatId,
              scope: 'user',
              source: 'user',
              versionId: 'v1',
              versionLabel: 'v1',
              entryPath: 'SKILL.md',
              files: [],
              instructions: 'c',
              bytes: 1,
              estimatedTokens: 1,
              sortOrder: 2,
            },
          ],
          totalBytes: 3,
          estimatedTokens: 3,
        }
      },
      async getCuration() {
        return {
          revision: 1,
          roots: [],
          categories: [{ id: curationCatId, rootTag: 'writing', name: '平台写作', sortOrder: 0, enabled: true }],
          assignments: [],
          updatedBy: '',
          updatedAt: '',
        }
      },
      async listCategories() {
        return [{ id: personalCatId, userId: 'u1', name: '我的分镜', sortOrder: 0, createdAt: '', updatedAt: '' }]
      },
    }
    const ports = createAgentCapabilityPorts({} as AgentManagementPort, { accountScope: 'u1', skills })
    const items = await ports.transport.listSkills({ kind: 'platform', id: 'self' })
    expect(items.map((item) => item.category)).toEqual(['平台写作', '我的分镜', ''])
  })

  test('未注入 skills 端口时沿用 fallback 空目录，不伪造技能正文', async () => {
    const ports = createAgentCapabilityPorts({} as AgentManagementPort, { accountScope: 'u1' })
    expect(await ports.transport.listSkills({ kind: 'platform', id: 'self' })).toEqual([])
  })

  test('listSkills 按运行时 scope 解析：platform/canvas/drama 原样透传，drama_episode 复用 drama 默认技能', async () => {
    const scopes: Array<string | undefined> = []
    const skills: Pick<SkillsCatalogPort, 'resolveSkills'> = {
      async resolveSkills(scope) {
        scopes.push(scope)
        return { scope: scope ?? 'global', items: [], totalBytes: 0, estimatedTokens: 0 }
      },
    }
    const ports = createAgentCapabilityPorts({} as AgentManagementPort, { accountScope: 'u1', skills })
    await ports.transport.listSkills({ kind: 'platform', id: 'self' })
    await ports.transport.listSkills({ kind: 'canvas', id: 'canvas-1' })
    await ports.transport.listSkills({ kind: 'drama', id: 'work-1' })
    await ports.transport.listSkills({ kind: 'drama_episode', id: 'episode-1' })

    expect(scopes).toEqual(['platform', 'canvas', 'drama', 'drama'])
    expect(scopes).not.toContain('global')
  })
})
