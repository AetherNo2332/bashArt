import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import {
  isGuestWorkspacePath,
  resolveRouteFeature,
  type FeatureKey,
  type RouteHandle,
} from './route-paths'

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document

interface RouteLike {
  path?: string
  index?: boolean
  handle?: Partial<RouteHandle>
  children?: RouteLike[]
}

function joinPath(parent: string, child: string): string {
  const base = parent === '/' ? '' : parent.replace(/\/+$/, '')
  return `${base}/${child.replace(/^\/+/, '')}`
}

/** 把路由模式里的参数/ splat 换成可解析的样例段，用来校验路径解析与路由表一致。 */
function sampleOf(pattern: string): string {
  return pattern
    .replace(/\/\*$/, '')
    .replace(/:[A-Za-z0-9_]+/g, 'sample')
}

function collectRoutes(routes: RouteLike[], parentPath: string, out: Array<{ path: string; route: RouteLike }>): void {
  for (const route of routes) {
    const path = route.index ? parentPath : joinPath(parentPath, route.path ?? '')
    if (route.handle?.feature) out.push({ path, route })
    if (route.children) collectRoutes(route.children, path || '/', out)
  }
}

describe('路由路径 → 域解析', () => {
  test('工作区 / 独立场景 / 参数路径都命中正确域', () => {
    expect(resolveRouteFeature('/')).toBe('creation')
    expect(resolveRouteFeature('/create')).toBe('creation')
    expect(resolveRouteFeature('/welcome')).toBe('creation')
    expect(resolveRouteFeature('/agent')).toBe('agent')
    expect(resolveRouteFeature('/agent/new')).toBe('agent')
    expect(resolveRouteFeature('/agent/s1')).toBe('agent')
    expect(resolveRouteFeature('/canvas')).toBe('canvas')
    expect(resolveRouteFeature('/canvas/demo-canvas')).toBe('canvas')
    expect(resolveRouteFeature('/projects')).toBe('drama')
    expect(resolveRouteFeature('/projects/p1/e/e2')).toBe('drama')
    expect(resolveRouteFeature('/toolbox/video')).toBe('workbench')
    expect(resolveRouteFeature('/skills')).toBe('skills')
    expect(resolveRouteFeature('/skills/s1/edit')).toBe('skills')
    expect(resolveRouteFeature('/settings')).toBe('account')
    expect(resolveRouteFeature('/admin/channels')).toBe('admin')
    expect(resolveRouteFeature('/login')).toBe('auth')
    expect(resolveRouteFeature('/auth/callback')).toBe('auth')
    expect(resolveRouteFeature('/share/canvas/token-1')).toBe('auth')
  })

  test('尾斜杠等价；未知路径返回 null（404 不预热任何域）', () => {
    expect(resolveRouteFeature('/projects/')).toBe('drama')
    expect(resolveRouteFeature('/no-such-page')).toBeNull()
    expect(resolveRouteFeature('/plugins')).toBeNull()
    expect(resolveRouteFeature('/plugins/unknown')).toBeNull()
    expect(resolveRouteFeature('/plugins/eagle')).toBeNull()
  })

  test('游客白名单仅 / 与 /create（含尾斜杠）放行，未知/子路径一律拒绝', () => {
    expect(isGuestWorkspacePath('/')).toBe(true)
    expect(isGuestWorkspacePath('/create')).toBe(true)
    expect(isGuestWorkspacePath('/create/')).toBe(true)
    expect(isGuestWorkspacePath('/settings')).toBe(false)
    expect(isGuestWorkspacePath('/agent')).toBe(false)
    expect(isGuestWorkspacePath('/agent/new')).toBe(false)
    expect(isGuestWorkspacePath('/agent/s1')).toBe(false)
    expect(isGuestWorkspacePath('/canvas')).toBe(false)
    expect(isGuestWorkspacePath('/create/xxx')).toBe(false)
    expect(isGuestWorkspacePath('/no-such-page')).toBe(false)
  })

  test('与 router 的 handle.feature 声明逐条一致', async () => {
    const { router } = await import('../router')
    const leaves: Array<{ path: string; route: RouteLike }> = []
    collectRoutes(router.routes as unknown as RouteLike[], '/', leaves)
    expect(leaves.length).toBeGreaterThan(20)
    for (const { path, route } of leaves) {
      const sample = sampleOf(path)
      const expected: FeatureKey | null = route.handle?.feature ?? null
      expect(resolveRouteFeature(sample), `${expected ?? '?'} ${sample}`).toBe(expected)
      expect(route.handle?.requirePageLogin === true, `${expected ?? '?'} ${sample}`).toBe(
        path === '/admin/*',
      )
    }
  })
})
