import { describe, expect, test } from 'bun:test'
import appZhCN from '../src/app/messages/zh-CN'
import appEnUS from '../src/app/messages/en-US'
import zhCN from '../src/features/canvas/messages/zh-CN'
import enUS from '../src/features/canvas/messages/en-US'
import { MESSAGE_KEYS, localeChunks } from '../src/i18n/generated/registry'

/** 源：业务域 messages + 装配层 app/messages，注册表必须正好等于两者并集。 */
const sources = {
  'zh-CN': { ...zhCN, ...appZhCN },
  'en-US': { ...enUS, ...appEnUS },
} as const

describe('文案注册表', () => {
  test('两个 locale key 集合完全对齐（缺 key 由 codegen 拦）', () => {
    expect(Object.keys(sources['en-US']).sort()).toEqual(Object.keys(sources['zh-CN']).sort())
  })

  test('生成 key 清单与实际文案一一对应，无幽灵 key', () => {
    expect([...MESSAGE_KEYS].sort()).toEqual(Object.keys(sources['zh-CN']).sort())
  })

  test('每个 locale 的域 chunk 都能加载出全量 key', async () => {
    for (const locale of Object.keys(localeChunks) as Array<keyof typeof localeChunks>) {
      const merged: Record<string, string> = {}
      for (const load of localeChunks[locale]) {
        const chunk = await load()
        Object.assign(merged, chunk.default)
      }
      expect(Object.keys(merged).sort(), locale).toEqual([...MESSAGE_KEYS].sort())
    }
  })

  test('不存在空文案', () => {
    for (const [locale, table] of Object.entries(sources)) {
      for (const [key, value] of Object.entries(table)) {
        expect(value.length, `${locale} ${key}`).toBeGreaterThan(0)
      }
    }
  })
})