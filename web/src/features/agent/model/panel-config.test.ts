import { beforeEach, describe, expect, test } from 'bun:test'
import {
  UNDECLARED_CONFIG_IDS,
  applyCapabilities,
  controlEnabled,
  defaultControls,
  describeConfigStatus,
  registerAgentPanelConfig,
  resolveAgentPanelConfig,
} from './panel-config'
import type { AgentCapabilities, AgentPanelConfig } from './types'

const fixture: AgentPanelConfig = {
  id: 'platform',
  businessType: 'platform',
  agentDefinitionId: 'platform.default',
  titleKey: 'agent.config.platform.title',
  placeholderKey: 'agent.config.platform.placeholder',
  welcomeKey: 'agent.config.platform.welcome',
  modelSource: 'user-text',
  controls: defaultControls(),
  extensions: [],
  docking: 'floating',
}

describe('配置注册表', () => {
  // 注册表是模块级单例：每个用例自备已注册基线，不依赖兄弟用例先跑。
  beforeEach(() => {
    registerAgentPanelConfig(fixture)
  })

  test('注册后可解析；未注册返回 null', () => {
    expect(resolveAgentPanelConfig('platform')?.id).toBe('platform')
    expect(resolveAgentPanelConfig('missing')).toBeNull()
  })

  test('状态判定：已声明 / 未声明空位 / 未知', () => {
    expect(describeConfigStatus('platform')).toBe('declared')
    expect(describeConfigStatus(UNDECLARED_CONFIG_IDS[0])).toBe('undeclared')
    expect(describeConfigStatus('random')).toBe('unknown')
  })

  test('controlEnabled 直读声明控件', () => {
    expect(controlEnabled(fixture, 'modelPicker')).toBe(true)
  })
})

describe('applyCapabilities 服务端覆盖', () => {
  test('无覆盖时原样返回', () => {
    expect(applyCapabilities(fixture, { available: false, permissionModes: [], skills: [], writeTools: [] })).toBe(fixture)
  })

  test('逐字段覆盖标题 / 占位 / 控件 / 停靠 / 扩展槽', () => {
    const capabilities: AgentCapabilities = {
      available: true,
      permissionModes: ['auto'],
      skills: ['summarize'],
      writeTools: [],
      panel: {
        titleKey: 'agent.config.canvas.title',
        controls: { modelPicker: false, reasoning: true, sendMode: true, permissions: true, skills: true, approvalAccessory: true },
        docking: 'docked',
        extensions: ['artifact'],
      },
    }
    const next = applyCapabilities(fixture, capabilities)
    expect(next.titleKey).toBe('agent.config.canvas.title')
    expect(next.controls.modelPicker).toBe(false)
    expect(next.docking).toBe('docked')
    expect(next.extensions).toEqual(['artifact'])
  })
})
