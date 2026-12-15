import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react'
import { readStoredTheme, persistTheme, type ThemeMode } from './theme-storage'
import {
  applyResolvedTheme,
  prefersDarkNow,
  resolveTheme,
  subscribeSystemTheme,
  type ResolvedTheme,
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

  const value = useMemo<ThemeContextValue>(
    () => ({ mode, resolved, setTheme }),
    [mode, resolved, setTheme],
  )

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>
}

export function useTheme(): ThemeContextValue {
  const value = useContext(ThemeContext)
  if (!value) throw new Error('ThemeProvider is missing')
  return value
}