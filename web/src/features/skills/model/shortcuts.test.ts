import { describe, expect, test } from 'bun:test'
import { matchShortcut } from './shortcuts'

describe('快捷键匹配', () => {
  test('Mod+S / Mod+P / Mod+B 分别命中保存 / 快速打开 / 资源管理器', () => {
    expect(matchShortcut({ ctrlKey: true, metaKey: false, key: 's' })).toBe('save')
    expect(matchShortcut({ ctrlKey: false, metaKey: true, key: 'P' })).toBe('quickOpen')
    expect(matchShortcut({ ctrlKey: true, metaKey: true, key: 'b' })).toBe('toggleExplorer')
  })

  test('无修饰键或未登记按键返回 null', () => {
    expect(matchShortcut({ ctrlKey: false, metaKey: false, key: 's' })).toBeNull()
    expect(matchShortcut({ ctrlKey: true, metaKey: false, key: 'x' })).toBeNull()
  })
})
