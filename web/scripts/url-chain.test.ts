import { describe, expect, test } from 'bun:test'
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'

const webRoot = join(import.meta.dir, '..')
const repoRoot = join(webRoot, '..')

function walk(root: string, suffix: string): string[] {
  const out: string[] = []
  for (const entry of readdirSync(root)) {
    const full = join(root, entry)
    if (statSync(full).isDirectory()) {
      out.push(...walk(full, suffix))
    } else if (entry.endsWith(suffix)) {
      out.push(full)
    }
  }
  return out
}

/** 解析 nginx `/api/` 剥前缀白名单：命中的请求会以去掉 `/api` 的路径落到后端。 */
function nginxStrippedPrefixes(): Set<string> {
  const conf = readFileSync(join(repoRoot, 'nginx.conf'), 'utf8')
  const prefixes = new Set<string>()
  const rootLine = conf.match(/rewrite \^\/api\/\(\(\?:([^)]+)\)\(\?:\/\.\*\)\?\)\$/)
  if (rootLine) for (const item of rootLine[1].split('|')) prefixes.add(item)
  const adminLine = conf.match(/rewrite \^\/api\/\(admin\/\(\?:([^)]+)\)\(\?:\/\.\*\)\?\)\$/)
  if (adminLine) for (const item of adminLine[1].split('|')) prefixes.add(`admin/${item}`)
  expect(prefixes.size, 'nginx /api 剥前缀白名单解析失败').toBeGreaterThan(0)
  return prefixes
}

/** 解析后端 Routes.Handle 字面量注册（不依赖手写清单，直接读真实装配代码）。 */
function backendRoutes(): Set<string> {
  const routes = new Set<string>()
  for (const file of walk(join(repoRoot, 'backend'), '.go')) {
    if (file.endsWith('_test.go')) continue
    const code = readFileSync(file, 'utf8')
    for (const match of code.matchAll(/\bRoutes\.Handle\("([^"]+)"/g)) {
      routes.add(match[1])
    }
  }
  expect(routes.size, '后端路由注册解析失败').toBeGreaterThan(0)
  return routes
}

function normalizePath(literal: string): string {
  return literal.split('?')[0].split('${')[0].replace(/\/$/, '')
}

function prefixOf(path: string): string {
  const parts = normalizePath(path).split('/').filter(Boolean)
  return parts[0] === 'admin' ? `admin/${parts[1] ?? ''}` : (parts[0] ?? '')
}

/** 后端按前缀挂载后由各 handler 内部分发：只要命中挂载前缀即视为可达。 */
function routeMatches(routes: Set<string>, path: string): boolean {
  const clean = normalizePath(path)
  return [...routes].some((r) => {
    const prefix = r.replace(/\/$/, '')
    return clean === prefix || clean.startsWith(`${prefix}/`)
  })
}

/** 能力包 adapter 中出现的根路径字面量（排除注释与相对片段）。 */
function adapterPathLiterals(): { file: string; path: string }[] {
  const out: { file: string; path: string }[] = []
  for (const file of walk(join(webRoot, 'src/capabilities'), 'adapter.ts')) {
    const code = readFileSync(file, 'utf8')
      .replace(/\/\*[\s\S]*?\*\//g, '')
      .replace(/\/\/[^\n]*/g, '')
    for (const match of code.matchAll(/['"`](\/[^'"\n`]*)['"`]/g)) {
      out.push({ file, path: normalizePath(match[1]) })
    }
  }
  return out
}

describe('单一 URL 链路可达性（能力包 → /api → nginx → 后端）', () => {
  const stripped = nginxStrippedPrefixes()
  const routes = backendRoutes()
  const literals = adapterPathLiterals()
  const rootPrefixes = new Set(
    [...routes]
      .filter((r) => !r.startsWith('/api/'))
      .map((r) => prefixOf(r))
      .filter(Boolean),
  )
  const nativePrefixes = new Set(
    [...routes]
      .filter((r) => r.startsWith('/api/'))
      .map((r) => r.slice(1)),
  )

  test('能力包 adapter 所有根路径经 /api 反代后均命中后端注册路由', () => {
    const checked = literals.filter(({ path }) => {
      const prefix = prefixOf(path)
      return rootPrefixes.has(prefix) || nativePrefixes.has(prefix)
    })
    expect(checked.length, '未从能力包提取到任何根路径').toBeGreaterThan(0)

    const failures = checked.filter(({ path }) => {
      const prefix = prefixOf(path)
      const backendPath = stripped.has(prefix) ? path : `/api${path}`
      return !routeMatches(routes, backendPath)
    })
    expect(
      failures.map((item) => `${item.file}: ${item.path}`),
      '以下请求路径在 nginx 反代后无法命中后端路由',
    ).toEqual([])
  })

  test('前端使用的后端根挂载前缀全部在 nginx 剥前缀白名单内', () => {
    const usedPrefixes = new Set(
      literals
        .map(({ path }) => prefixOf(path))
        .filter((prefix) => rootPrefixes.has(prefix)),
    )
    expect(usedPrefixes.size, '未识别到前端使用的后端根前缀').toBeGreaterThan(0)
    expect([...usedPrefixes].filter((prefix) => !stripped.has(prefix)).sort()).toEqual([])
  })

  test('后端原生 /api 路由不被 nginx 二次剥前缀', () => {
    expect([...nativePrefixes].filter((prefix) => stripped.has(prefixOf(prefix))).sort()).toEqual([])
  })
})
