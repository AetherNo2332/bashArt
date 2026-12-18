/**
 * 主题的 DOM 落点与系统偏好订阅（唯一落点）。
 *
 * 纪律：落点是 `<html>` 上的 `dark` class + `color-scheme`，不引入 `data-theme`；
 * 非 React 读取器（首屏脚本、画布层）只读 `documentElement.classList`，不另建 store。
 * 这里不持有状态、不碰 storage——`ThemeMode` 的读写归 `theme-storage.ts`。
 */
import type { ThemeMode } from './theme-storage'

export const THEME_DARK_CLASS = 'dark'

export type ResolvedTheme = 'light' | 'dark'

/** 系统是否偏好深色。无 matchMedia 的环境（测试、老浏览器）按浅色处理。 */
export function prefersDarkNow(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return false
  try {
    return window.matchMedia('(prefers-color-scheme: dark)').matches
  } catch {
    return false
  }
}

export function resolveTheme(mode: ThemeMode, prefersDark: boolean): ResolvedTheme {
  if (mode === 'system') return prefersDark ? 'dark' : 'light'
  return mode
}

/** 唯一主题落点：`<html class="dark">` + `color-scheme`。 */
export function applyResolvedTheme(resolved: ResolvedTheme, root?: HTMLElement): void {
  const target = root ?? (typeof document === 'undefined' ? null : document.documentElement)
  if (!target) return
  target.classList.toggle(THEME_DARK_CLASS, resolved === 'dark')
  target.style.colorScheme = resolved
}

/** 订阅系统配色变更；`system` 档靠它跟随，其他档不受影响。 */
export function subscribeSystemTheme(listener: () => void): () => void {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return () => {}
  const query = window.matchMedia('(prefers-color-scheme: dark)')
  if (typeof query.addEventListener !== 'function') {
    // 老 Safari 只有 addListener；保持同一语义，不引入第二套监听路径。
    query.addListener(listener)
    return () => query.removeListener(listener)
  }
  query.addEventListener('change', listener)
  return () => query.removeEventListener('change', listener)
}