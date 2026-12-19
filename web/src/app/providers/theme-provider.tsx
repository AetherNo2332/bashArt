import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { readStoredTheme, persistTheme, type ThemeMode } from './theme-storage'
import {
  applyResolvedTheme,
  prefersDarkNow,
  resolveTheme,
  runAnimatedThemeReveal,
  subscribeSystemTheme,
  type ResolvedTheme,
  type ThemeTransitionOptions,
} from './theme-runtime'

/**
 * 全应用唯一的主题状态（docs §2 双主题）。
 *
 * 三层各守一件事：
 * - `theme-storage.ts`：三档档位的读写（`bashcanvas:theme`）；
 * - `theme-runtime.ts`：解析、`<html>` 落点、系统偏好订阅；
 * - 本文件：React 状态与 `useTheme`，不做 IO、不直接摸 storage / matchMedia。
 *
 * 切主题只改 class，不 reload、不重建组件树——画布草稿、视口、选中集合全部保留。
 */

export type { ThemeMode } from './theme-storage'
export type { ResolvedTheme } from './theme-runtime'

export interface ThemeContextValue {
  mode: ThemeMode
  resolved: ResolvedTheme
  setTheme: (mode: ThemeMode) => void
  /** Toggle resolved light/dark through the legacy View Transition reveal. */
  toggleTheme: (options?: ThemeTransitionOptions) => void
}

const ThemeContext = createContext<ThemeContextValue | null>(null)

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [mode, setMode] = useState<ThemeMode>(() => readStoredTheme())
  const [prefersDark, setPrefersDark] = useState<boolean>(() => prefersDarkNow())

  const resolved = resolveTheme(mode, prefersDark)

  useEffect(() => subscribeSystemTheme(() => setPrefersDark(prefersDarkNow())), [])

  useEffect(() => {
    applyResolvedTheme(resolved)
  }, [resolved])

  const setTheme = useCallback((next: ThemeMode) => {
    persistTheme(next)
    setMode(next)
  }, [])

  const toggleTheme = useCallback(
    (options?: ThemeTransitionOptions) => {
      const next = resolved === 'dark' ? 'light' : 'dark'
      runAnimatedThemeReveal(
        next,
        () => {
          persistTheme(next)
          flushSync(() => setMode(next))
          applyResolvedTheme(next)
        },
        options,
      )
    },
    [resolved],
  )

  const value = useMemo<ThemeContextValue>(
    () => ({ mode, resolved, setTheme, toggleTheme }),
    [mode, resolved, setTheme, toggleTheme],
  )

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>
}

export function useTheme(): ThemeContextValue {
  const value = useContext(ThemeContext)
  if (!value) throw new Error('ThemeProvider is missing')
  return value
}
