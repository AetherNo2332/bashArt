#!/usr/bin/env node
/**
 * 体积基线（只收紧不放宽）。
 * 度量对象是 build 产物的 gzip 字节，不是源码行数。
 *   node scripts/size-baseline.mjs           # 对比基线
 *   node scripts/size-baseline.mjs --update  # 写入基线（新增依赖同批提交）
 */
import { existsSync, readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { gzipSync } from 'node:zlib'

const here = dirname(fileURLToPath(import.meta.url))
const webRoot = resolve(here, '..')
const distDir = join(webRoot, 'dist', 'assets')
const baselineFile = join(webRoot, 'size-baseline.json')
const update = process.argv.includes('--update')

if (!existsSync(distDir)) {
  console.error('[size] dist/assets 不存在，先运行 bun run build')
  process.exit(1)
}

const files = readdirSync(distDir)
  .filter((name) => /\.(js|css)$/.test(name))
  .sort()

const gzipOf = (file) => gzipSync(readFileSync(join(distDir, file)), { level: 9 }).length
const entries = {}
let total = 0
for (const file of files) {
  const size = gzipOf(file)
  const normalized = file.replace(/-[A-Za-z0-9_-]{8}\./, '.[hash].')
  entries[normalized] = (entries[normalized] ?? 0) + size
  total += size
}

const snapshot = { totalGzip: total, entries }

if (update || !existsSync(baselineFile)) {
  writeFileSync(baselineFile, JSON.stringify(snapshot, null, 2) + '\n', 'utf8')
  console.log(`[size] 已写入基线：total ${total} B gzip`)
  process.exit(0)
}

const baseline = JSON.parse(readFileSync(baselineFile, 'utf8'))
const failures = []
const TOTAL_TOLERANCE = 1.05
const FILE_TOLERANCE = 1.1

for (const [name, size] of Object.entries(entries)) {
  const previous = baseline.entries?.[name]
  if (typeof previous !== 'number') {
    console.log(`[size] 新增产物 ${name}: ${size} B`)
    continue
  }
  if (size > previous * FILE_TOLERANCE) {
    failures.push(`${name}: ${previous} → ${size} B（超过 ${Math.round((FILE_TOLERANCE - 1) * 100)}%）`)
  }
}

if (total > baseline.totalGzip * TOTAL_TOLERANCE) {
  failures.push(
    `total: ${baseline.totalGzip} → ${total} B（超过 ${Math.round((TOTAL_TOLERANCE - 1) * 100)}%）`,
  )
}

console.log(`[size] total ${total} B gzip（基线 ${baseline.totalGzip} B）`)
if (failures.length > 0) {
  console.error('[size] 超出基线：')
  for (const failure of failures) console.error(' - ' + failure)
  console.error('[size] 体积增大必须同批提交依赖台账与理由，并显式更新基线。')
  process.exit(1)
}
console.log('[size] 与基线一致。')