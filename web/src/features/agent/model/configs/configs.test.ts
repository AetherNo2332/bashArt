import { describe, expect, test } from 'bun:test'
import { controlEnabled, describeConfigStatus, resolveAgentPanelConfig } from '../panel-config'
import { registerBuiltinAgentPanelConfigs } from './index'

describe('内置 Agent 面板配置（platform / canvas / drama）', () => {
  test('三种面板都启用技能控件并已声明；drama 使用 project-text 模型来源', () => {
    registerBuiltinAgentPanelConfigs()
    for (const id of ['platform', 'canvas', 'drama']) {
      const config = resolveAgentPanelConfig(id)
      expect(config).not.toBeNull()
      expect(describeConfigStatus(id)).toBe('declared')
      expect(controlEnabled(config!, 'skills')).toBe(true)
    }
    expect(resolveAgentPanelConfig('drama')?.modelSource).toBe('project-text')
    expect(resolveAgentPanelConfig('canvas')?.modelSource).toBe('user-text')
    expect(resolveAgentPanelConfig('platform')?.modelSource).toBe('user-text')
  })
})
