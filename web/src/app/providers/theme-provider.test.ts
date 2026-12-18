import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import {
  isThemeMode,
  persistTheme,
  readStoredTheme,
  THEME_STORAGE_KEY,
} from './theme-storage'
import {
  applyResolvedTheme,
  prefersDarkNow,
  resolveTheme,
  subscribeSystemTheme,
} from './theme-runtime'

/**
 * 主题内核的窄测：纯函数 + DOM 落点。
 * 不测渲染时序（那是 React 的事），但必须证明"两套 token 只有一个开关"这条不变量：
 * 解析档位 → 改 `<html>` class + color-scheme，没有第二条写路径。
 */

const win = new Window({ url: 'http://localhost/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.localStorage = win.localStorage

describe('主题档位解析', () => {
  test('三档解析：light / dark 固定，system 跟随系统', () => {
    expect(resolveTheme('light', true)).toBe('light')
    expect(resolveTheme('dark', false)).toBe('dark')
    expect(resolveTheme('system', true)).toBe('dark')
    expect(resolveTheme('system', false)).toBe('light')
  })

  test('非法持久化值退回 system（不写死深色，也不写死浅色）', () => {
    win.localStorage.clear()
    expect(readStoredTheme()).toBe('system')

    win.localStorage.setItem(THEME_STORAGE_KEY, 'sepia')
    expect(readStoredTheme()).toBe('system')
    expect(isThemeMode('sepia')).toBe(false)

    win.localStorage.setItem(THEME_STORAGE_KEY, 'light')
    expect(readStoredTheme()).toBe('light')
    win.localStorage.clear()
  })

  test('落盘只写档位，不写解析结果（切回 system 才能继续跟随）', () => {
    win.localStorage.clear()
    persistTheme('system')
    expect(win.localStorage.getItem(THEME_STORAGE_KEY)).toBe('system')
    win.localStorage.clear()
  })

  test('落点是 <html> 的 dark class + color-scheme，没有 data-theme', () => {
    const root = win.document.documentElement
    applyResolvedTheme('dark', root as unknown as HTMLElement)
    expect(root.classList.contains('dark')).toBe(true)
    expect(root.style.colorScheme).toBe('dark')
    expect(root.getAttribute('data-theme')).toBeNull()

    applyResolvedTheme('light', root as unknown as HTMLElement)
    expect(root.classList.contains('dark')).toBe(false)
    expect(root.style.colorScheme).toBe('light')
  })

  test('没有 matchMedia 时按浅色处理，不抛错', () => {
    const original = win.matchMedia
    scope.window = undefined
    expect(prefersDarkNow()).toBe(false)
    const unsubscribe = subscribeSystemTheme(() => {})
    unsubscribe()
    scope.window = win
    void original
  })
})