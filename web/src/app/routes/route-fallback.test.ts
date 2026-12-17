import { describe, expect, test } from 'bun:test'
import { readFileSync, readdirSync } from 'node:fs'
import { join } from 'node:path'

const routesDir = join(import.meta.dir)
const layoutDir = join(import.meta.dir, '..', 'layout')

function readFile(abs: string): string {
  return readFileSync(abs, 'utf8')
}

const routeFiles = readdirSync(routesDir).filter((name) => name.endsWith('-route.tsx'))

describe('路由 fallback 统一走共享 RouteLoadingFallback', () => {
  test('所有路由文件不再定义局部 RouteFallback / CanvasFallback，且都接入共享组件', () => {
    expect(routeFiles.length).toBeGreaterThan(0)
    for (const name of routeFiles) {
      const code = readFile(join(routesDir, name))
      expect(code, `${name} 不得保留局部 function RouteFallback`).not.toMatch(/function\s+RouteFallback\b/)
      expect(code, `${name} 不得保留局部 function CanvasFallback`).not.toMatch(/function\s+CanvasFallback\b/)
      expect(code, `${name} 必须使用共享 RouteLoadingFallback`).toContain('RouteLoadingFallback')
    }
  })

  test('独立场景（auth-scene / welcome）使用 page 整屏变体', () => {
    for (const name of ['auth-scene-route.tsx', 'creation-route.tsx']) {
      const code = readFile(join(routesDir, name))
      expect(code, `${name} 必须含 variant="page"`).toContain('variant="page"')
    }
  })

  test('AppShell 内容区与画布壳都带 relative，content fallback 绝对定位不遮侧栏', () => {
    const code = readFile(join(layoutDir, 'app-shell.tsx'))

    const main = code.match(/<main\s+className="([^"]*)"/)
    expect(main, '非画布 <main> 存在').not.toBeNull()
    expect(main?.[1], '非画布 <main> 需带 relative 定位祖先').toContain('relative')

    const canvasShell = code.match(/<div\s+className="([^"]*flex h-full min-h-0 flex-col[^"]*)"/)
    expect(canvasShell, '画布分支容器存在').not.toBeNull()
    expect(canvasShell?.[1], '画布分支容器需带 relative 定位祖先').toContain('relative')
  })

  test('共享 fallback 延迟常量为 140ms，整屏类名只由 page 变体门控', () => {
    const code = readFile(join(layoutDir, 'route-loading-fallback.tsx'))
    expect(code).toContain('ROUTE_FALLBACK_DELAY_MS = 140')
    // 整屏覆盖类名只在 page 变体挂载；默认 content 变体不携带全屏定位。
    expect(code).toContain("variant === 'page' && 'route-loading-fallback-page'")
    expect(code).not.toContain('position: fixed')
    expect(code).not.toContain('inset: 0')
  })
})
