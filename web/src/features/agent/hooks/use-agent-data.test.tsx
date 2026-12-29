import { describe, expect, test } from 'bun:test'
import { win } from '../ui/test-dom.test'
import type { AgentPorts, AgentSessionSnapshot, AgentTransport } from '../api/ports'
import type { AgentPanelDeclaration, ModelOption } from '../model/types'
import { emitSkillsChanged } from '@/lib/skills-events'

const PLATFORM_DECLARATION: AgentPanelDeclaration = {
  configId: 'platform',
  businessType: 'platform',
  definitionId: 'platform.agent',
  scope: { kind: 'platform', id: 'self' },
  enabled: true,
}

const MODEL_A: ModelOption = {
  id: 'text-a',
  label: 'Text A',
  requirements: { text: true },
}

function makeSnapshot(sessionId: string, text = 'restored'): AgentSessionSnapshot {
  return {
    sessionId,
    messages: [
      {
        id: `m-${sessionId}`,
        kind: 'user',
        author: 'user',
        text,
        reasoning: [],
        toolCalls: [],
        attachments: [],
        createdAt: 1,
      },
    ],
    approval: null,
    context: { measured: true, used: 100, budget: 1000, remaining: 900, cacheHitRatio: 0.2, breakdown: [] },
    capabilities: { available: false, permissionModes: [], skills: [], writeTools: [] },
    trace: { stats: { requests: 1, totalUsed: 100, cacheHitRatio: 0.2 }, rows: [] },
  }
}

async function waitFor(check: () => boolean, timeoutMs = 2000): Promise<void> {
  const { act } = await import('react')
  const start = Date.now()
  while (!check()) {
    if (Date.now() - start > timeoutMs) throw new Error('waitFor timeout')
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 10))
    })
  }
}

describe('useAgentData', () => {
  test('blank 模式只拉 models/sessions，不调 openSession、platform 下不调 listSkills、不写全局 store', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { createAgentStore, useAgentStore } = await import('../model/store')
    const { useAgentData } = await import('./use-agent-data')

    const calls = { open: 0, load: 0, models: 0, skills: 0, sessions: 0 }
    const transport: AgentTransport = {
      async openSession() {
        calls.open += 1
        return makeSnapshot('should-not-load')
      },
      async loadSession() {
        calls.load += 1
        return makeSnapshot('should-not-load')
      },
      async sendMessage() {
        throw new Error('unused')
      },
      async *subscribeEvents() {},
      async decideApproval() {},
      async listModels() {
        calls.models += 1
        return [MODEL_A]
      },
      async listSkills() {
        calls.skills += 1
        return []
      },
      async listSessions() {
        calls.sessions += 1
        return [{ sessionId: 's1', title: 'S1', pinned: false, updatedAt: 1, preview: '' }]
      },
    }
    const store = createAgentStore()
    const ports: AgentPorts = { transport, accountScope: 'u-1' }
    const baselineModels = useAgentStore.getState().models
    const baselineSessions = useAgentStore.getState().sessions

    function Harness() {
      useAgentData({ ports, declaration: PLATFORM_DECLARATION, store, mode: 'blank' })
      return null
    }
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(createElement(Harness))
      })
      await waitFor(() => store.getState().models.length === 1 && store.getState().sessions.length === 1)
      expect(calls).toEqual({ open: 0, load: 0, models: 1, skills: 0, sessions: 1 })
      expect(store.getState().modelId).toBe('text-a')
      expect(useAgentStore.getState().models).toBe(baselineModels)
      expect(useAgentStore.getState().sessions).toBe(baselineSessions)
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })

  test('applySessionSnapshot 清空陈旧 skillIds 并按已加载模型目录校验 modelId；classifyLoadSessionError 区分 404/403', async () => {
    const { createAgentStore } = await import('../model/store')
    const { applySessionSnapshot } = await import('../model/session-snapshot')
    const { classifyLoadSessionError } = await import('./use-agent-data')

    const store = createAgentStore()
    store.getState().setModels([MODEL_A])
    store.getState().setSkillIds(['stale-skill-1', 'stale-skill-2'])
    store.getState().setModelId('text-a')

    applySessionSnapshot(store, {
      ...makeSnapshot('s-2', 'msg-s-2'),
      modelId: 'archived-model',
    })
    expect(store.getState().sessionId).toBe('s-2')
    expect(store.getState().skillIds).toEqual([])
    expect(store.getState().modelId).toBe('text-a')
    expect(store.getState().messages[0]?.text).toBe('msg-s-2')
    expect(store.getState().context.measured).toBe(true)
    expect(store.getState().traceStats.requests).toBe(1)

    applySessionSnapshot(store, {
      ...makeSnapshot('s-3', 'msg-s-3'),
      skillIds: ['sk-next'],
    })
    expect(store.getState().skillIds).toEqual(['sk-next'])

    expect(classifyLoadSessionError({ kind: 'not_found', status: 404 })).toBe('session-not-found')
    expect(classifyLoadSessionError({ kind: 'forbidden', status: 403 })).toBe('session-forbidden')
    expect(classifyLoadSessionError({ kind: 'network', status: 500 })).toBe('open-session')
  })

  test('模型目录与会话偏好竞态收敛：无论谁先返回，已归档/移除的 modelId 都回落到目录首项且清理陈旧 skillIds', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { createAgentStore } = await import('../model/store')
    const { useAgentData } = await import('./use-agent-data')

    let resolveModels!: (list: ModelOption[]) => void
    let resolveOpen!: (snap: AgentSessionSnapshot) => void
    const transport: AgentTransport = {
      openSession() {
        return new Promise((resolve) => {
          resolveOpen = resolve
        })
      },
      async sendMessage() {
        throw new Error('unused')
      },
      async *subscribeEvents() {},
      async decideApproval() {},
      listModels() {
        return new Promise((resolve) => {
          resolveModels = resolve
        })
      },
      async listSkills() {
        return []
      },
      async listSessions() {
        return []
      },
    }
    const store = createAgentStore()
    store.getState().setSkillIds(['stale-prev-skill'])
    const ports: AgentPorts = { transport, accountScope: 'u-1' }

    function Harness() {
      useAgentData({ ports, declaration: PLATFORM_DECLARATION, store, mode: 'restore-latest' })
      return null
    }
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(createElement(Harness))
      })
      // 顺序一：openSession 先返回已归档 modelId，listModels 后返回。
      await act(async () => {
        resolveOpen({
          ...makeSnapshot('s-race-1'),
          modelId: 'archived-model',
          skillIds: [],
        })
      })
      await waitFor(() => store.getState().sessionId === 's-race-1')
      expect(store.getState().skillIds).toEqual([])
      expect(store.getState().modelId).toBe('archived-model')

      await act(async () => {
        resolveModels([MODEL_A])
      })
      await waitFor(() => store.getState().models.length === 1 && store.getState().modelId === 'text-a')

      // 顺序二：目录已加载后，外部（如 switchSession）写入不存在的 modelId 仍会被收敛回目录首项。
      await act(async () => {
        store.getState().setModelId('removed-model')
      })
      await waitFor(() => store.getState().modelId === 'text-a')
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })

  test('业务 scope 声明（canvas / drama / drama_episode）按声明自身 scope 拉取技能目录与模型', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { createAgentStore } = await import('../model/store')
    const { useAgentData } = await import('./use-agent-data')
    const declarations: AgentPanelDeclaration[] = [
      {
        configId: 'canvas',
        businessType: 'canvas',
        definitionId: 'canvas.default',
        scope: { kind: 'canvas', id: 'canvas-1' },
        enabled: true,
      },
      {
        configId: 'drama',
        businessType: 'drama',
        definitionId: 'drama.analysis',
        scope: { kind: 'drama', id: 'work-1' },
        enabled: true,
      },
      {
        configId: 'drama',
        businessType: 'drama',
        definitionId: 'drama.analysis',
        scope: { kind: 'drama_episode', id: 'episode-1' },
        enabled: true,
      },
    ]

    for (const declaration of declarations) {
      const skillScopes: string[] = []
      const modelScopes: string[] = []
      const transport: AgentTransport = {
        async openSession() {
          return makeSnapshot(`s-${declaration.scope.id}`)
        },
        async sendMessage() {
          throw new Error('unused')
        },
        async *subscribeEvents() {},
        async decideApproval() {},
        async listModels(scope) {
          modelScopes.push(scope.kind)
          return [MODEL_A]
        },
        async listSkills(scope) {
          skillScopes.push(scope.kind)
          return [{ id: 'sk-1', label: 'Scoped Skill', description: '', locked: false }]
        },
        async listSessions() {
          return []
        },
      }
      const store = createAgentStore()
      const ports: AgentPorts = { transport, accountScope: 'u-1' }

      function Harness() {
        useAgentData({ ports, declaration, store })
        return null
      }
      const host = win.document.createElement('div')
      win.document.body.appendChild(host)
      const root = createRoot(host as unknown as HTMLDivElement)
      try {
        await act(async () => {
          root.render(createElement(Harness))
        })
        await waitFor(() => store.getState().skills.length === 1 && store.getState().models.length === 1)
        expect(skillScopes).toEqual([declaration.scope.kind])
        expect(modelScopes).toEqual([declaration.scope.kind])
        expect(store.getState().skills.map((skill) => skill.id)).toEqual(['sk-1'])
      } finally {
        await act(async () => {
          root.unmount()
        })
        host.remove()
      }
    }
  })

  test('收到 skills-changed 事件后仅重拉 listSkills 并刷新 store', async () => {
    const { createElement, act } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { createAgentStore } = await import('../model/store')
    const { useAgentData } = await import('./use-agent-data')

    let skillCalls = 0
    let modelCalls = 0
    const transport: AgentTransport = {
      async openSession() {
        return makeSnapshot('s-refresh')
      },
      async sendMessage() {
        throw new Error('unused')
      },
      async *subscribeEvents() {},
      async decideApproval() {},
      async listModels() {
        modelCalls += 1
        return [MODEL_A]
      },
      async listSkills() {
        skillCalls += 1
        return skillCalls === 1
          ? []
          : [{ id: 'sk-new', label: 'New Skill', description: '', locked: false }]
      },
      async listSessions() {
        return []
      },
    }
    const store = createAgentStore()
    const ports: AgentPorts = { transport, accountScope: 'u-1' }

    function Harness() {
      useAgentData({ ports, declaration: PLATFORM_DECLARATION, store })
      return null
    }
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(createElement(Harness))
      })
      await waitFor(() => skillCalls === 1 && modelCalls === 1)
      expect(store.getState().skills).toEqual([])
      await act(async () => {
        emitSkillsChanged()
      })
      await waitFor(() => store.getState().skills.length === 1)
      expect(store.getState().skills[0]?.id).toBe('sk-new')
      expect(modelCalls).toBe(1)
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })
})
