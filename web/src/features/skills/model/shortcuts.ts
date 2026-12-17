/**
 * 工作台 IDE 快捷键映射（纯声明 + 匹配，无 DOM 监听）。
 *
 * 侦察 §2.A：Ctrl/⌘+S 保存、+P 快速打开、+B 资源管理器。
 * 修饰键口径：Ctrl 或 ⌘ 任一命中即算 Mod（Windows / macOS 通用）。
 */

export type ShortcutId = 'save' | 'quickOpen' | 'toggleExplorer'

export interface ShortcutBinding {
  id: ShortcutId
  /** 触发键（小写，与 KeyboardEvent.key 对齐）。 */
  key: string
}

export const SHORTCUTS: readonly ShortcutBinding[] = [
  { id: 'save', key: 's' },
  { id: 'quickOpen', key: 'p' },
  { id: 'toggleExplorer', key: 'b' },
]

export interface ShortcutEvent {
  ctrlKey: boolean
  metaKey: boolean
  key: string
}

/** 匹配快捷键；非 Mod 组合或未登记的键返回 null。 */
export function matchShortcut(event: ShortcutEvent): ShortcutId | null {
  const modifier = event.ctrlKey || event.metaKey
  if (!modifier) return null
  const key = event.key.toLowerCase()
  const binding = SHORTCUTS.find((item) => item.key === key)
  return binding?.id ?? null
}
