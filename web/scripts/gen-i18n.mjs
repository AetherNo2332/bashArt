#!/usr/bin/env node
/**
 * i18n 注册表 codegen（唯一注册表）。
 *
 * 源：src/features/<域>/messages/<locale>.ts（默认导出对象字面量）
 *     src/app/messages/<locale>.ts（装配层自己的文案，key 前缀 `app.`）
 * 产物：src/i18n/generated/registry.ts（key 联合类型 + 按语言分块的加载器）
 *
 * 校验：
 * - 每个源目录下语言文件集合一致，且必须覆盖 SUPPORTED_LOCALES；
 * - 同一文件 key 不重复；
 * - 各语言 key 集合一致，占位符集合一致；
 * - `--check` 模式下与磁盘产物逐字节比较，漂移即失败。
 */
import { existsSync, readdirSync, readFileSync, statSync, writeFileSync, mkdirSync } from 'node:fs'
import { dirname, join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const webRoot = resolve(here, '..')
const srcRoot = join(webRoot, 'src')
const featuresRoot = join(srcRoot, 'features')
const outFile = join(srcRoot, 'i18n', 'generated', 'registry.ts')
const checkOnly = process.argv.includes('--check')

const problems = []
const fail = (message) => problems.push(message)

function readLocales() {
  const localesFile = join(srcRoot, 'i18n', 'locales.ts')
  const source = readFileSync(localesFile, 'utf8')
  const match = source.match(/SUPPORTED_LOCALES\s*=\s*\[([^\]]+)\]/)
  if (!match) {
    fail('i18n/locales.ts 未找到 SUPPORTED_LOCALES')
    return []
  }
  return [...match[1].matchAll(/'([^']+)'/g)].map((m) => m[1])
}

function listFeatures() {
  if (!existsSync(featuresRoot)) return []
  return readdirSync(featuresRoot).filter((name) => statSync(join(featuresRoot, name)).isDirectory())
}

/**
 * 文案源：每个业务域自带 messages/；装配层（app/）也有自己的一份。
 * key 前缀必须等于源名（`canvas.` / `app.`），跨源重复即失败。
 */
function listSources() {
  const sources = listFeatures().map((name) => ({
    name,
    dir: join(featuresRoot, name),
    importBase: `@/features/${name}/messages`,
    label: `features/${name}`,
  }))
  const appDir = join(srcRoot, 'app')
  if (existsSync(join(appDir, 'messages'))) {
    sources.push({ name: 'app', dir: appDir, importBase: '@/app/messages', label: 'app' })
  }
  // auth-scene 是装配层场景（app/auth-scene/），不独立成域，但自带文案落点；
  // 源名 `auth`：key 前缀 `auth.`，输出 chunk 仍按域共置、运行时按语言分发。
  const authSceneDir = join(appDir, 'auth-scene')
  if (existsSync(join(authSceneDir, 'messages'))) {
    sources.push({
      name: 'auth',
      dir: authSceneDir,
      importBase: '@/app/auth-scene/messages',
      label: 'app/auth-scene',
    })
  }
  return sources
}

function listMessagesFiles(featureDir) {
  const messagesDir = join(featureDir, 'messages')
  if (!existsSync(messagesDir)) return []
  return readdirSync(messagesDir)
    // `index.ts` 是消息目录的再导出桶，不是语言表；语言文件仍按 `<locale>.ts` 严格校验。
    .filter((name) => name.endsWith('.ts') && name !== 'index.ts')
    .map((name) => ({ locale: name.slice(0, -3), file: join(messagesDir, name) }))
}

function parseMessages(file) {
  const source = readFileSync(file, 'utf8')
  const keys = new Map()
  const lines = source.split(/\r?\n/)
  lines.forEach((line, index) => {
    const match = line.match(/^\s*'([^']+)':\s*(['"`])(.*)\2,\s*$/)
    if (!match) return
    const [, key, , value] = match
    if (keys.has(key)) fail(`${relative(webRoot, file)}:${index + 1} 重复 key "${key}"`)
    const placeholders = [...value.matchAll(/\{([a-zA-Z0-9_]+)\}/g)].map((m) => m[1]).sort()
    keys.set(key, placeholders)
  })
  if (keys.size === 0) fail(`${relative(webRoot, file)} 未解析出任何 key（格式必须为 'key': '值',）`)
  return keys
}

const locales = readLocales()
const sources = listSources()
const perLocale = new Map(locales.map((locale) => [locale, new Map()]))

for (const source of sources) {
  const files = listMessagesFiles(source.dir)
  if (files.length === 0) {
    fail(`${source.label} 缺少 messages/<locale>.ts（每个文案源必须自带落点）`)
    continue
  }
  const present = new Set(files.map((f) => f.locale))
  for (const locale of locales) {
    if (!present.has(locale)) fail(`${source.label}/messages 缺少 ${locale}.ts`)
  }
  for (const extra of present) {
    if (!locales.includes(extra)) fail(`${source.label}/messages/${extra}.ts 不在 SUPPORTED_LOCALES 内`)
  }
  for (const { locale, file } of files) {
    if (!locales.includes(locale)) continue
    const keys = parseMessages(file)
    const bucket = perLocale.get(locale)
    for (const [key, placeholders] of keys) {
      if (!key.startsWith(`${source.name}.`)) {
        fail(`${relative(webRoot, file)}: key "${key}" 必须以源名为前缀 "${source.name}."`)
      }
      if (bucket.has(key)) fail(`${locale}: 跨源重复 key "${key}"`)
      bucket.set(key, { source: file, placeholders })
    }
  }
}

// key / 占位符对齐（以源语言为准）
const sourceLocale = locales[0]
const sourceBucket = perLocale.get(sourceLocale) ?? new Map()
for (const locale of locales.slice(1)) {
  const bucket = perLocale.get(locale) ?? new Map()
  for (const [key, meta] of sourceBucket) {
    const other = bucket.get(key)
    if (!other) {
      fail(`${locale}: 缺少 key "${key}"（源文件 ${relative(webRoot, meta.source)}）`)
      continue
    }
    const a = meta.placeholders.join(',')
    const b = other.placeholders.join(',')
    if (a !== b) fail(`${locale}: key "${key}" 占位符不一致（${a || '无'} vs ${b || '无'}）`)
  }
  for (const key of bucket.keys()) {
    if (!sourceBucket.has(key)) fail(`${locale}: 多出 key "${key}"（源语言没有）`)
  }
}

// 声明字段的标签 key：面板标签按约定 `canvas.field.<扁平 key>` 派生，
// 所以"每个声明字段必须有该 key"是硬门禁——缺一条，面板就会显示裸 key。
// 真源是后端 `modules/canvas/node` 生成的 node-declarations.json（这里只读，不生成）。
const declarationArtifact = join(
  srcRoot,
  'features',
  'canvas',
  'model',
  'generated',
  'node-declarations.json',
)
if (existsSync(declarationArtifact)) {
  const artifact = JSON.parse(readFileSync(declarationArtifact, 'utf8'))
  const fieldKeys = new Set()
  for (const type of artifact.types ?? []) {
    for (const field of type.fields ?? []) fieldKeys.add(field.key)
  }
  for (const key of [...fieldKeys].sort()) {
    const labelKey = `canvas.field.${key}`
    if (!sourceBucket.has(labelKey)) {
      fail(
        `声明字段 "${key}" 缺少文案 key "${labelKey}"（面板标签由声明派生；在 features/canvas/messages/${sourceLocale}.ts 补）`,
      )
    }
  }
}

if (problems.length > 0) {
  console.error('[i18n] 注册表校验失败：')
  for (const problem of problems) console.error(' - ' + problem)
  process.exit(1)
}

const quote = (value) => "'" + value.replace(/\\/g, '\\\\').replace(/'/g, "\\'") + "'"
const allKeys = [...sourceBucket.keys()].sort()

const importLines = []
const keyRefs = []
for (const source of sources) {
  for (const locale of locales) {
    const alias = `${source.name.replace(/[^a-zA-Z0-9]/g, '')}_${locale.replace(/[^a-zA-Z0-9]/g, '')}`
    importLines.push(`import type ${alias} from '${source.importBase}/${locale}'`)
    if (locale === sourceLocale) keyRefs.push(alias)
  }
}

const chunkLines = locales.map((locale) => {
  const loaders = sources
    .map((source) => `    () => import('${source.importBase}/${locale}'),`)
    .join('\n')
  return `  ${quote(locale)}: [\n${loaders}\n  ],`
})

const keyLines = allKeys.map((key) => `  ${quote(key)},`).join('\n')

const generated = `// AUTO-GENERATED by scripts/gen-i18n.mjs. DO NOT EDIT.
// 源：src/features/*/messages/<locale>.ts；改文案后运行 \`bun run i18n:gen\`。
import type { Locale } from '../locales'
${importLines.join('\n')}

/** 全应用唯一的 key 联合类型（源语言推导）。 */
export type MessageKey = keyof ${keyRefs.length === 1 ? `typeof ${keyRefs[0]}` : '(' + keyRefs.map((k) => `typeof ${k}`).join(' & ') + ')'}

/** 一份完整语言表的形状。 */
export type Messages = Record<MessageKey, string>

/** 语言 → 该语言的域 chunk 加载器（构建期生成，运行期只加载当前语言）。 */
export const localeChunks: Record<Locale, ReadonlyArray<() => Promise<{ default: Partial<Messages> }>>> = {
${chunkLines.join('\n')}
}

/** key 清单（构建期生成，避免为取 key 而静态引入整份译文）。 */
export const MESSAGE_KEYS = [
${keyLines}
] as const satisfies readonly MessageKey[]
`

mkdirSync(dirname(outFile), { recursive: true })
const previous = existsSync(outFile) ? readFileSync(outFile, 'utf8') : null
if (checkOnly) {
  if (previous !== generated) {
    console.error('[i18n] 注册表与源文案漂移，请运行 `bun run i18n:gen` 后提交产物。')
    process.exit(1)
  }
  console.log(`[i18n] 注册表一致（${allKeys.length} keys × ${locales.length} locales）。`)
} else {
  if (previous !== generated) writeFileSync(outFile, generated, 'utf8')
  console.log(`[i18n] 已生成 ${relative(webRoot, outFile)}（${allKeys.length} keys × ${locales.length} locales）。`)
}