/** 运行请求轴（run-request）· 窄测试：三个 scope 的请求形状 + configId 解析。 */
import { describe, expect, test } from 'bun:test'
import { platformAdapter } from './platform'
import { dramaAdapter } from './drama'
import { canvasAdapter } from './canvas'
import { getAgentPanelAdapter, registerAgentPanelAdapter } from './registry'
import type { AgentCapabilities, AgentSelection } from '../types'

const idleCapabilities: AgentCapabilities = {
  available: false,
  permissionModes: [],
  skills: [],
  writeTools: ['write_canvas', 'write_slot'],
}

const selection: AgentSelection = {
  mode: 'queue',
  refs: [],
  prompt: 'draw a cat',
  scopeId: 'canvas-1',
  modelId: 'model-a',
  reasoningLevel: 'balanced',
}

describe('平台适配器', () => {
  test('固定 platform/self，基础文本预算 20', () => {
    const request = platformAdapter.buildRequest(selection, idleCapabilities)
    expect(request.scope).toEqual({ kind: 'platform', id: 'self' })
    expect(request.budget).toBe(20)
    expect(request.requirements.text).toBe(true)
  })
})

describe('短剧适配器', () => {
  test('scope=drama/<scopeId>，不补默认对象', () => {
    const request = dramaAdapter.buildRequest(selection, idleCapabilities)
    expect(request.scope).toEqual({ kind: 'drama', id: 'canvas-1' })
    expect(request.budget).toBe(20)
  })
})

describe('画布适配器', () => {
  test('scope=canvas/<scopeId>；工具调用需求与预算随 writeTools 上浮', () => {
    const request = canvasAdapter.buildRequest(selection, idleCapabilities)
    expect(request.scope).toEqual({ kind: 'canvas', id: 'canvas-1' })
    expect(request.requirements.toolCalling).toBe(true)
    expect(request.budget).toBe(12 + idleCapabilities.writeTools.length)
  })
})

describe('适配器注册表', () => {
  test('注册后按 configId 取回；未注册返回 null', () => {
    registerAgentPanelAdapter(platformAdapter)
    registerAgentPanelAdapter(dramaAdapter)
    expect(getAgentPanelAdapter('platform')?.configId).toBe('platform')
    expect(getAgentPanelAdapter('drama')?.configId).toBe('drama')
    expect(getAgentPanelAdapter('missing')).toBeNull()
  })
})
