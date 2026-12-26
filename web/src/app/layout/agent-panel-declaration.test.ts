import { describe, expect, test } from 'bun:test'
import {
  PLATFORM_DECLARATION,
  canvasBindings,
  canvasDeclaration,
  dramaEpisodeBindings,
  dramaEpisodeDeclaration,
  dramaWorkDeclaration,
  resolveAgentPanelMount,
} from './agent-panel-declaration'

/**
 * 路由 → Agent 面板声明：画布 / 短剧作品 / 短剧分集各自独立 scope；
 * 短剧分集把所属作品作为固定 selection 定位项随面板绑定注入。
 */
describe('resolveAgentPanelMount', () => {
  test('canvas route binds canvas/<canvasId> and its scopeId binding', () => {
    const mount = resolveAgentPanelMount('/canvas/canvas-1')
    expect(mount.declaration).toEqual(canvasDeclaration('canvas-1'))
    expect(mount.declaration).toEqual({
      configId: 'canvas',
      businessType: 'canvas',
      definitionId: 'canvas.default',
      scope: { kind: 'canvas', id: 'canvas-1' },
      enabled: true,
    })
    expect(mount.bindings).toEqual(canvasBindings('canvas-1'))
  })

  test('drama work route binds its own drama/<workId> scope', () => {
    const mount = resolveAgentPanelMount('/projects/work-1')
    expect(mount.declaration).toEqual(dramaWorkDeclaration('work-1'))
    expect(mount.declaration).toEqual({
      configId: 'drama',
      businessType: 'drama',
      definitionId: 'drama.analysis',
      scope: { kind: 'drama', id: 'work-1' },
      enabled: true,
    })
    expect(mount.bindings).toBeUndefined()
  })

  test('drama episode route binds drama_episode/<episodeId> and carries the work locator selection', () => {
    const mount = resolveAgentPanelMount('/projects/work-1/e/episode-1')
    expect(mount.declaration).toEqual(dramaEpisodeDeclaration('episode-1'))
    expect(mount.declaration).toEqual({
      configId: 'drama',
      businessType: 'drama',
      definitionId: 'drama.analysis',
      scope: { kind: 'drama_episode', id: 'episode-1' },
      enabled: true,
    })
    expect(mount.bindings).toEqual(dramaEpisodeBindings('work-1', 'episode-1'))
    expect(mount.bindings).toEqual({
      scopeId: 'episode-1',
      selections: [{ kind: 'drama', refId: 'work-1', label: 'work-1' }],
      extensions: [],
    })
  })

  test('platform/self is the fallback for non-business and non-object routes', () => {
    for (const pathname of ['/', '/projects', '/projects/new', '/canvas', '/assets', '/agent/new', '/unknown']) {
      const mount = resolveAgentPanelMount(pathname)
      expect(mount.declaration).toEqual(PLATFORM_DECLARATION)
      expect(mount.declaration.scope).toEqual({ kind: 'platform', id: 'self' })
      expect(mount.bindings).toBeUndefined()
    }
  })

  test('trailing slashes and percent-encoded ids resolve to decoded scope ids', () => {
    expect(resolveAgentPanelMount('/projects/work%201/').declaration.scope).toEqual({
      kind: 'drama',
      id: 'work 1',
    })
    expect(resolveAgentPanelMount('/projects/work-1/e/episode%2F1/').declaration.scope).toEqual({
      kind: 'drama_episode',
      id: 'episode/1',
    })
    expect(resolveAgentPanelMount('/canvas/c%2B1').declaration.scope).toEqual({ kind: 'canvas', id: 'c+1' })
  })

  test('a work-scoped declaration never aliases to platform or global', () => {
    for (const pathname of ['/canvas/c1', '/projects/w1', '/projects/w1/e/e1']) {
      const { declaration } = resolveAgentPanelMount(pathname)
      expect(declaration.scope.kind).not.toBe('platform')
      expect(declaration.configId).not.toBe('platform')
    }
  })
})
