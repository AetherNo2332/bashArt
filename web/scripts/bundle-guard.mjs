#!/usr/bin/env node
/**
 * bundle 归属守卫：查结构（模块归属是否符合分层意图），不查体积数字。
 * 数据源：dist/.vite/manifest.json（chunk 图）+ bundle-modules.json（每个 chunk 的 module id）。
 * 后者由 vite.config.ts 的 bundle-module-sidecar plugin 在 generateBundle 阶段写出：
 * Vite/Rolldown 的 build manifest 不含模块级来源，B1/B2 只能靠该 sidecar 判定。
 *
 *   node scripts/bundle-guard.mjs
 *   node scripts/bundle-guard.mjs --manifest <path>   # 指定 manifest，sidecar 从同目录读
 */
import { existsSync, readFileSync } from 'node:fs'
import { dirname, join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const webRoot = resolve(here, '..')

function flagValue(flag) {
  const idx = process.argv.indexOf(flag)
  return idx >= 0 && idx + 1 < process.argv.length ? process.argv[idx + 1] : undefined
}

const manifestArg = flagValue('--manifest')
const manifestPath = manifestArg ? resolve(manifestArg) : join(webRoot, 'dist', '.vite', 'manifest.json')
const sidecarPath = join(dirname(manifestPath), 'bundle-modules.json')

for (const [label, path] of [
  ['manifest', manifestPath],
  ['sidecar', sidecarPath],
]) {
  if (!existsSync(path)) {
    console.error(`[bundle] 缺少 ${label}：${relative(webRoot, path)}，先运行 bun run build`)
    process.exit(1)
  }
}

const manifest = JSON.parse(readFileSync(manifestPath, 'utf8'))
const sidecar = JSON.parse(readFileSync(sidecarPath, 'utf8'))

const FEATURE_RE = /^src\/features\/([^/]+)\/(.+)$/
const isFacade = (rest) => rest === 'index.ts'
function featurePart(id) {
  const m = FEATURE_RE.exec(id)
  return m ? { name: m[1], rest: m[2] } : null
}
function isBusinessModule(id) {
  return id.startsWith('src/') || id === 'index.html'
}

// manifest 的 file（assets/xxx.js）→ { key, entry }；sidecar 以同一 file 为键。
const fileToEntry = new Map()
for (const [key, entry] of Object.entries(manifest)) {
  if (entry && typeof entry.file === 'string') fileToEntry.set(entry.file, { key, entry })
}

const violations = []

// B1 业务模块归属：每个 feature chunk 只能含本 feature 的内部模块，门面 index.ts 除外。
// 镜像 G1「禁止深层 import」在产物侧的成立；恰好能化验 en-US/zh-CN 重复 chunk 是否跨 feature。
for (const [file, modules] of Object.entries(sidecar)) {
  const hit = fileToEntry.get(file)
  if (!hit) continue
  const ownerMatch = /^src\/features\/([^/]+)\//.exec(hit.entry.src ?? '')
  if (!ownerMatch) continue // 仅对有明确 feature 归属的业务 chunk 判定
  const owner = ownerMatch[1]
  for (const id of modules) {
    const part = featurePart(id)
    if (!part || part.name === owner || isFacade(part.rest)) continue
    violations.push({
      rule: 'B1',
      file,
      detail: `chunk 归属 feature "${owner}" 却混入其他 feature 内部模块：${id}`,
    })
  }
}

// B2 vendor 纯净：vendor-react chunk 不得混入任何 src/ 业务模块。
// 其余 node_modules（react 生态传递依赖，manualChunks 按 node_modules/react 前缀圈定）只报告不判红。
for (const [file, modules] of Object.entries(sidecar)) {
  if (!/(^|\/)vendor-react-[^/]*\.js$/.test(file)) continue
  for (const id of modules) {
    if (!isBusinessModule(id)) continue
    violations.push({ rule: 'B2', file, detail: `vendor-react 混入业务模块：${id}` })
  }
}

// B3 入口轻壳：入口 chunk + 静态 imports 递归闭包，不得含 features 实现模块。
// i18n 门 messages/* 与路由清单门面 index.ts 允许。
const entryKeys = Object.entries(manifest)
  .filter(([, entry]) => entry && entry.isEntry === true)
  .map(([key]) => key)
for (const entryKey of entryKeys) {
  const seen = new Set()
  const walk = (key) => {
    if (!key || seen.has(key)) return
    seen.add(key)
    for (const dep of manifest[key]?.imports ?? []) walk(dep)
  }
  walk(entryKey)
  for (const key of seen) {
    const file = manifest[key]?.file
    if (!file) continue
    for (const id of sidecar[file] ?? []) {
      const part = featurePart(id)
      if (!part || isFacade(part.rest) || part.rest.startsWith('messages/')) continue
      violations.push({ rule: 'B3', file, detail: `入口静态闭包含 feature 实现模块：${id}` })
    }
  }
}

// 体检报告（数字只作报告，绝不判红）：每个 chunk 的模块数与顶层来源分布。
function originOf(id) {
  if (id.startsWith('\0')) return 'virtual'
  if (id.startsWith('node_modules/')) return 'node_modules'
  const f = /^src\/features\/([^/]+)\//.exec(id)
  if (f) return `src/features/${f[1]}`
  const s = /^(src\/[^/]+)\//.exec(id)
  return s ? s[1] : 'other'
}
console.log(`[bundle] 结构体检报告（数字仅体检，不判红）`)
console.log(`[bundle] manifest: ${relative(webRoot, manifestPath)}  chunks: ${Object.keys(sidecar).length}`)
for (const [file, modules] of Object.entries(sidecar).sort(([a], [b]) => a.localeCompare(b))) {
  const dist = {}
  for (const id of modules) {
    const origin = originOf(id)
    dist[origin] = (dist[origin] ?? 0) + 1
  }
  const summary = Object.entries(dist)
    .sort((a, b) => b[1] - a[1])
    .map(([origin, count]) => `${origin}:${count}`)
    .join('  ')
  console.log(`[bundle]   ${file}  modules=${modules.length}  ${summary}`)
}

// 重复命名 chunk（en-US/zh-CN 各两份）只列出，不判红：manifest 无法断定是否预期。
const byName = new Map()
for (const [, entry] of Object.entries(manifest)) {
  if (!entry?.name || !entry?.file) continue
  if (!byName.has(entry.name)) byName.set(entry.name, new Set())
  byName.get(entry.name).add(entry.file)
}
const duplicates = [...byName].filter(([, files]) => files.size > 1)
if (duplicates.length > 0) {
  console.log('[bundle] 重复命名 chunk（仅列出，不判红）：')
  for (const [name, files] of duplicates) {
    console.log(`[bundle]   ${name}: ${[...files].join(', ')}`)
  }
}

if (violations.length > 0) {
  console.error(`[bundle] 结构违规 ${violations.length} 项：`)
  for (const v of violations) console.error(`  [${v.rule}] ${v.file}: ${v.detail}`)
  process.exit(1)
}
console.log('[bundle] B1/B2/B3 全部通过：业务归属、vendor 纯净、入口轻壳均符合分层意图。')
