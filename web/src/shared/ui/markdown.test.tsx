import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactNode } from 'react'

/**
 * 受控 GFM Markdown 渲染器安全契约：
 * - 纯文本落 `<p>`；
 * - http(s) / 站内相对链接渲染为外链，带 `target=_blank` 与 `rel=noopener noreferrer`；
 * - `javascript:` 等不安全协议降级为纯文本，不落 `<a>`；
 * - GFM 加粗等基础语法生效。
 */
const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.NodeFilter = win.NodeFilter
scope.DocumentFragment = win.DocumentFragment
scope.Event = win.Event
scope.CustomEvent = win.CustomEvent
scope.EventTarget = win.EventTarget
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) => setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

async function render(node: ReactNode) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(node)
  })
  await act(async () => {
    await Promise.resolve()
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
  return {
    root,
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
      win.document.body.innerHTML = ''
    },
  }
}

describe('Markdown 受控渲染器', () => {
  test('纯文本落段落并保留原文', async () => {
    const { Markdown } = await import('./markdown')
    const { cleanup } = await render(<Markdown content="今晚进行例行维护" />)
    try {
      expect(win.document.body.textContent).toContain('今晚进行例行维护')
      expect(win.document.body.querySelector('p')).not.toBeNull()
    } finally {
      await cleanup()
    }
  })

  test('http(s) 链接渲染为外链并带安全 rel', async () => {
    const { Markdown } = await import('./markdown')
    const { cleanup } = await render(<Markdown content="[活动](https://example.com/promo)" />)
    try {
      const link = win.document.body.querySelector('a') as HTMLAnchorElement | null
      expect(link?.getAttribute('href')).toBe('https://example.com/promo')
      expect(link?.getAttribute('target')).toBe('_blank')
      expect(link?.getAttribute('rel')).toBe('noopener noreferrer')
    } finally {
      await cleanup()
    }
  })

  test('javascript: 链接降级为纯文本，不落锚点', async () => {
    const { Markdown } = await import('./markdown')
    const { cleanup } = await render(<Markdown content="[恶意](javascript:alert(1))" />)
    try {
      expect(win.document.body.querySelector('a')).toBeNull()
      expect(win.document.body.textContent).toContain('恶意')
    } finally {
      await cleanup()
    }
  })

  test('站内相对链接可渲染', async () => {
    const { Markdown } = await import('./markdown')
    const { cleanup } = await render(<Markdown content="[站内](/docs/help)" />)
    try {
      const link = win.document.body.querySelector('a') as HTMLAnchorElement | null
      expect(link?.getAttribute('href')).toBe('/docs/help')
      expect(link?.getAttribute('target')).toBe('_blank')
    } finally {
      await cleanup()
    }
  })

  test('GFM 加粗语法生效', async () => {
    const { Markdown } = await import('./markdown')
    const { cleanup } = await render(<Markdown content="**重点**通知" />)
    try {
      expect(win.document.body.querySelector('strong')).not.toBeNull()
      expect(win.document.body.textContent).toContain('重点')
    } finally {
      await cleanup()
    }
  })
})
