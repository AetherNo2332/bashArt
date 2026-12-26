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

  test('未注入 skills 端口时沿用 fallback 空目录，不伪造技能正文', async () => {
    const ports = createAgentCapabilityPorts({} as AgentManagementPort, { accountScope: 'u1' })
    expect(await ports.transport.listSkills({ kind: 'platform', id: 'self' })).toEqual([])
  })
})
