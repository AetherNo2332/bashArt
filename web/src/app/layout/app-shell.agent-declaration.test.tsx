import { afterEach, describe, expect, mock, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { AgentPanelBindings, AgentPanelDeclaration } from '@/features/agent'

/**
 * AppShell 的 Agent 面板挂载点：用桩替换面板宿主与顶栏，只验证每个路由拿到的
 * 声明（configId / definitionId / scope）与绑定（scopeId / 固定 selections）。
 */

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
Object.assign(scope, {
  window: win,
  document: win.document,
  navigator: win.navigator,
  HTMLElement: win.HTMLElement,
  Element: win.Element,
  Node: win.Node,
  IS_REACT_ACT_ENVIRONMENT: true,
})

interface CapturedMount {
  declaration: AgentPanelDeclaration
  bindings?: AgentPanelBindings
}

const mounts: CapturedMount[] = []

mock.module('./agent-panel-mount', () => ({
  AgentPanelMount: (props: CapturedMount) => {
    mounts.push({ declaration: props.declaration, bindings: props.bindings })
    return null
  },
}))

mock.module('./app-top-nav', () => ({
  AppTopNav: () => null,
}))

let cleanupRoot: (() => Promise<void>) | null = null

async function mountAt(pathname: string): Promise<CapturedMount[]> {
  mounts.length = 0
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { MemoryRouter, Route, Routes } = await import('react-router-dom')
  const { AppShell } = await import('./app-shell')

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        MemoryRouter,
        { initialEntries: [pathname] },
        createElement(
          Routes,
          null,
          createElement(
            Route,
            { path: '/', element: createElement(AppShell) },
            createElement(Route, { path: '*', element: createElement('div', { 'data-outlet': '' }) }),
          ),
        ),
      ),
    )
  })
  cleanupRoot = async () => {
    await act(async () => {
      root.unmount()
    })
    host.remove()
  }
  return mounts
}

afterEach(async () => {
  if (cleanupRoot) {
    await cleanupRoot()
    cleanupRoot = null
  }
})

describe('AppShell agent panel declarations', () => {
  test('/canvas/:canvasId mounts the canvas panel with scope canvas/<canvasId>', async () => {
    const captured = await mountAt('/canvas/canvas-7')
    expect(captured).toHaveLength(1)
    expect(captured[0]?.declaration).toEqual({
      configId: 'canvas',
      businessType: 'canvas',
      definitionId: 'canvas.default',
      scope: { kind: 'canvas', id: 'canvas-7' },
      enabled: true,
    })
    expect(captured[0]?.bindings).toEqual({ scopeId: 'canvas-7', extensions: [] })
  })

  test('/projects/:projectId mounts a drama panel (not platform) with scope drama/<workId>', async () => {
    const captured = await mountAt('/projects/work-7')
    expect(captured).toHaveLength(1)
    expect(captured[0]?.declaration).toEqual({
      configId: 'drama',
      businessType: 'drama',
      definitionId: 'drama.analysis',
      scope: { kind: 'drama', id: 'work-7' },
      enabled: true,
    })
    expect(captured[0]?.bindings).toBeUndefined()
  })

  test('/projects/:projectId/e/:episodeId mounts drama_episode scope with the work locator selection', async () => {
    const captured = await mountAt('/projects/work-7/e/episode-9')
    expect(captured).toHaveLength(1)
    expect(captured[0]?.declaration).toEqual({
      configId: 'drama',
      businessType: 'drama',
      definitionId: 'drama.analysis',
      scope: { kind: 'drama_episode', id: 'episode-9' },
      enabled: true,
    })
    expect(captured[0]?.bindings).toEqual({
      scopeId: 'episode-9',
      selections: [{ kind: 'drama', refId: 'work-7', label: 'work-7' }],
      extensions: [],
    })
  })

  test('/projects list keeps platform/self', async () => {
    const list = await mountAt('/projects')
    expect(list[0]?.declaration.scope).toEqual({ kind: 'platform', id: 'self' })
  })

  test('/projects/new keeps platform/self (not a drama work scope)', async () => {
    const create = await mountAt('/projects/new')
    expect(create[0]?.declaration.scope).toEqual({ kind: 'platform', id: 'self' })
  })

  test('/agent/* mounts no floating panel', async () => {
    const agentPage = await mountAt('/agent/session-1')
    expect(agentPage).toHaveLength(0)
  })
})
