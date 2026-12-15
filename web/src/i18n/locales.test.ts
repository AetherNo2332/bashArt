import { describe, expect, test } from 'bun:test'
import { isLocale, resolveLocale, SOURCE_LOCALE, SUPPORTED_LOCALES } from './locales'

describe('语言解析唯一口径', () => {
  test('优先级：URL > 存储 > 浏览器 > 源语言', () => {
    expect(
      resolveLocale({ search: '?lang=en-US', stored: 'zh-CN', navigatorLanguages: ['zh-CN'] }),
    ).toBe('en-US')
    expect(resolveLocale({ search: '', stored: 'en-US', navigatorLanguages: ['zh-CN'] })).toBe(
      'en-US',
    )
    expect(resolveLocale({ search: '', stored: null, navigatorLanguages: ['en-GB'] })).toBe('en-US')
    expect(resolveLocale({ search: '', stored: null, navigatorLanguages: ['fr-FR'] })).toBe(
      SOURCE_LOCALE,
    )
  })

  test('非法值一律忽略，不猜测', () => {
    expect(resolveLocale({ search: '?lang=hi-IN', stored: 'klingon', navigatorLanguages: [] })).toBe(
      'zh-CN',
    )
    expect(isLocale('en-US')).toBe(true)
    expect(isLocale('en')).toBe(false)
  })

  test('源语言在支持列表内（非 fallback）', () => {
    expect(SUPPORTED_LOCALES).toContain(SOURCE_LOCALE)
  })
})