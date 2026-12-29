import { describe, expect, test } from 'bun:test'
import { controlEnabled, describeConfigStatus, resolveAgentPanelConfig } from '../panel-config'
import { registerBuiltinAgentPanelConfigs } from './index'

describe('内置 Agent 面板配置', () => {
  test('home / platform / canvas / drama 都启用技能控件；home 与 platform 使用不同范围', async () => {
    registerBuiltinAgentPanelConfigs()
    for (const id of ['home', 'platform', 'canvas', 'drama']) {
      const config = resolveAgentPanelConfig(id)
      expect(config).not.toBeNull()
      expect(describeConfigStatus(id)).toBe('declared')
      expect(controlEnabled(config!, 'skills')).toBe(true)
    }
    expect(resolveAgentPanelConfig('drama')?.modelSource).toBe('project-text')
    expect(resolveAgentPanelConfig('canvas')?.modelSource).toBe('user-text')
    expect(resolveAgentPanelConfig('platform')?.modelSource).toBe('user-text')
    const { homePanelDeclaration } = await import('./home')
    expect(homePanelDeclaration).toMatchObject({
      configId: 'home',
      definitionId: 'platform.agent',
      scope: { kind: 'home', id: 'self' },
    })
  })
})
