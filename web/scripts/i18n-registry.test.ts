import { describe, expect, test } from 'bun:test'
import { existsSync, readdirSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { LOCALE_AREAS, MESSAGE_KEYS, localeChunks } from '../src/i18n/generated/registry'

/**
 * 源：所有业务域 messages + 装配层 app/messages + app/auth-scene/messages。
 * 从目录扫描派生，不手写域清单；注册表必须正好等于这些源文件的并集。
 */
type Table = Record<string, string>

function collectSources(locale: string): string[] {
  const srcRoot = join(import.meta.dir, '..', 'src')
  const files: string[] = []
  const featuresRoot = join(srcRoot, 'features')
  if (existsSync(featuresRoot)) {
    for (const name of readdirSync(featuresRoot)) {
      const dir = join(featuresRoot, name)
      if (!statSync(dir).isDirectory()) continue
      const file = join(dir, 'messages', `${locale}.ts`)
      if (existsSync(file)) files.push(file)
    }
  }
  const appFile = join(srcRoot, 'app', 'messages', `${locale}.ts`)
  if (existsSync(appFile)) files.push(appFile)
  const authFile = join(srcRoot, 'app', 'auth-scene', 'messages', `${locale}.ts`)
  if (existsSync(authFile)) files.push(authFile)
  return files
}

async function loadSources(locale: string): Promise<Table> {
  const merged: Table = {}
  for (const file of collectSources(locale)) {
    const mod = await import(file)
    Object.assign(merged, mod.default as Table)
  }
  return merged
}

describe('文案注册表', () => {
  test('两个 locale key 集合完全对齐（缺 key 由 codegen 拦）', async () => {
    const zhCN = await loadSources('zh-CN')
    const enUS = await loadSources('en-US')
    expect(Object.keys(enUS).sort()).toEqual(Object.keys(zhCN).sort())
  })

  test('生成 key 清单与实际文案一一对应，无幽灵 key', async () => {
    const zhCN = await loadSources('zh-CN')
    expect([...MESSAGE_KEYS].sort()).toEqual(Object.keys(zhCN).sort())
  })

  test('每个 locale 的域 chunk 都能加载出全量 key', async () => {
    for (const locale of Object.keys(localeChunks) as Array<keyof typeof localeChunks>) {
      const merged: Record<string, string> = {}
      for (const load of Object.values(localeChunks[locale])) {
        const chunk = await load()
        Object.assign(merged, chunk.default)
      }
      expect(Object.keys(merged).sort(), locale).toEqual([...MESSAGE_KEYS].sort())
      expect(Object.keys(localeChunks[locale]).sort(), locale).toEqual([...LOCALE_AREAS].sort())
    }
  })

  test('不存在空文案', async () => {
    for (const locale of ['zh-CN', 'en-US']) {
      const table = await loadSources(locale)
      for (const [key, value] of Object.entries(table)) {
        expect(value.length, `${locale} ${key}`).toBeGreaterThan(0)
      }
    }
  })
})