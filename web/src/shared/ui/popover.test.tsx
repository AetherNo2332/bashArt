import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactNode } from 'react'

/**
 * Popover 薄封装的开合 / 接线契约：初始不渲染、点 trigger 出现、width 拍到内容容器、
 * 卸载后 DOM 清理干净。happy-dom 里 Radix Popper 依赖 ResizeObserver，stub 掉即可，
 * 生产代码不因测试环境做任何让步。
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

class StubResizeObserver {
  observe(): void {}
  unobserve(): void {}
  disconnect(): void {}
}
scope.ResizeObserver = StubResizeObserver

const CONTENT_LABEL = '生成设置'
const CONTENT_SELECTOR = `[aria-label="${CONTENT_LABEL}"]`
const TRIGGER_SELECTOR = '[data-testid="popover-trigger"]'

async function render(node: ReactNode) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(node)
  })
  return {
    host,
    clickTrigger: async () => {
      const trigger = host.querySelector(TRIGGER_SELECTOR) as unknown as HTMLElement
      await act(async () => {
        trigger.dispatchEvent(
          new win.MouseEvent('click', { bubbles: true, cancelable: true }) as unknown as Event,
        )
      })
    },
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
    },
  }
}

async function mountPopover(extra: { width?: number; className?: string } = {}) {
  const { createElement } = await import('react')
  const { Popover } = await import('./popover')
  return render(
    createElement(Popover, {
      ...extra,
      trigger: createElement('button', { 'data-testid': 'popover-trigger' }, '打开'),
      ariaLabel: CONTENT_LABEL,
      children: createElement('div', { 'data-testid': 'popover-body' }, '浮层内容'),
    }),
  )
}

describe('Popover 薄封装', () => {
  test('初始不渲染内容；点 trigger 后浮层出现，且 Portal 内容带 popper wrapper 标记', async () => {
    const view = await mountPopover()
    try {
      expect(win.document.querySelector(CONTENT_SELECTOR)).toBeNull()
      await view.clickTrigger()
      const content = win.document.querySelector(CONTENT_SELECTOR)
      expect(content).not.toBeNull()
      expect(content?.querySelector('[data-testid="popover-body"]')?.textContent).toBe('浮层内容')
      expect(content?.closest('[data-radix-popper-content-wrapper]')).not.toBeNull()
    } finally {
      await view.cleanup()
    }
  })

  test('width prop 拍到内容容器 style.width；maxHeight 默认 560 且内容可滚动', async () => {
    const view = await mountPopover({ width: 320, className: 'space-y-3' })
    try {
      await view.clickTrigger()
      const content = win.document.querySelector(CONTENT_SELECTOR) as unknown as HTMLElement
      expect(content.style.width).toBe('320px')
      expect(content.style.maxHeight).toBe('560px')
      expect(content.style.overflowY).toBe('auto')
      expect(content.className).toContain('space-y-3')
      expect(content.className).toContain('bg-raised')
      expect(content.className).toContain('p-3')
      expect(content.className).toContain('bc-quiet')
      expect(content.className).toContain('rounded-2xl')
      expect(content.className).not.toContain('border-line')
    } finally {
      await view.cleanup()
    }
  })

  test('卸载后浮层从 document 清理干净', async () => {
    const view = await mountPopover()
    await view.clickTrigger()
    expect(win.document.querySelector(CONTENT_SELECTOR)).not.toBeNull()
    await view.cleanup()
    expect(win.document.querySelector(CONTENT_SELECTOR)).toBeNull()
    expect(win.document.body.contains(view.host)).toBe(false)
  })
})
