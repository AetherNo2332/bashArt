import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * 切主题不 reload、不丢状态：
 * 用"挂载计数 + 组件内 state"证明切换只改 `<html>` class，不重建子树。
 */

const win = new Window({ url: 'http://localhost/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.localStorage = win.localStorage
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.IS_REACT_ACT_ENVIRONMENT = true

describe('ThemeProvider', () => {
  test('切主题只改 <html> class：组件不重挂载、本地 state 不丢', async () => {
    const { act, createElement, useEffect, useState } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { ThemeProvider, useTheme } = await import('./theme-provider')
    const { THEME_STORAGE_KEY } = await import('./theme-storage')

    win.localStorage.clear()

    let mounts = 0
    let setDark: (() => void) | null = null

    function Probe() {
      const { mode, resolved, setTheme } = useTheme()
      const [count, setCount] = useState(0)
      useEffect(() => {
        mounts += 1
      }, [])
      setDark = () => setTheme('dark')
      return createElement(
        'div',
        { 'data-testid': 'probe' },
        createElement('span', { 'data-mode': mode, 'data-resolved': resolved }),
        createElement(
          'button',
          { type: 'button', onClick: () => setCount((value) => value + 1) },
          String(count),
        ),
      )
    }

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)

    try {
      await act(async () => {
        root.render(createElement(ThemeProvider, null, createElement(Probe)))
      })
      expect(mounts).toBe(1)
      expect(win.document.documentElement.classList.contains('dark')).toBe(false)

      // 先制造"未提交的本地状态"，再切主题：状态必须还在。
      const button = container.querySelector('button')
      await act(async () => {
        button?.dispatchEvent(new win.MouseEvent('click', { bubbles: true }))
      })
      expect(container.textContent).toContain('1')

      await act(async () => {
        setDark?.()
      })

      expect(win.document.documentElement.classList.contains('dark')).toBe(true)
      expect(win.document.documentElement.style.colorScheme).toBe('dark')
      expect(win.localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark')
      // 没有重挂载、没有重建子树：本地 state 仍是 1。
      expect(mounts).toBe(1)
      expect(container.textContent).toContain('1')
      expect(container.querySelector('span')?.getAttribute('data-resolved')).toBe('dark')
    } finally {
      await act(async () => {
        root.unmount()
      })
      container.remove()
      host.remove()
      win.document.documentElement.classList.remove('dark')
    }
  })
})