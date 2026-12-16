/**
 * 主题档位的持久化（storage 唯一读写点）。
 *
 * 只做一件事：把 `light` / `dark` / `system` 三档读出来、写回去。
 * 不碰 DOM、不碰 React——落点与订阅在 `theme-runtime.ts`，状态在 `theme-provider.tsx`。
 * 持久化键与 `index.html` 的 paint 前脚本同一份口径，改这里必须同批改那里。
 */

export const THEME_STORAGE_KEY = 'bashcanvas:theme'

export type ThemeMode = 'light' | 'dark' | 'system'

const THEME_MODES: readonly ThemeMode[] = ['light', 'dark', 'system']

export function isThemeMode(value: unknown): value is ThemeMode {
  return typeof value === 'string' && (THEME_MODES as readonly string[]).includes(value)
}

function storage(): Storage | null {
  try {
    return typeof window === 'undefined' ? null : window.localStorage
  } catch {
    return null
  }
}

/** 读持久化档位；从未设置即 `system`（跟随系统，不写死深色）。 */
export function readStoredTheme(): ThemeMode {
  const store = storage()
  if (!store) return 'system'
  try {
    const raw = store.getItem(THEME_STORAGE_KEY)
    return isThemeMode(raw) ? raw : 'system'
  } catch {
    return 'system'
  }
}

/** 落盘：只写档位，不写解析结果，切回 `system` 时才能继续跟随系统。 */
export function persistTheme(mode: ThemeMode): void {
  const store = storage()
  if (!store) return
  try {
    store.setItem(THEME_STORAGE_KEY, mode)
  } catch {
    // 存储不可用时保持内存态；主题切换本身不受阻。
  }
}