import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AffiliateSettingsView } from '../../model/types'

/**
 * 返佣资格联动提示挂载回归：语义只来自端口快照。
 * 刻意断言中文文案（而非 key），保证 assigned / all / disabled 三种语义不串台。
 */

const win = new Window({ url: 'http://localhost:5274/admin/users' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.SVGElement = win.SVGElement
scope.DocumentFragment = win.DocumentFragment
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.CustomEvent = win.CustomEvent
scope.NodeFilter = win.NodeFilter
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver
scope.MutationObserver = (win.MutationObserver ?? StubResizeObserver) as unknown as typeof MutationObserver

beforeAll(async () => {
  const { initI18n, changeLocale } = await import('@/i18n')
  await initI18n()
  await changeLocale('zh-CN')
})

let _act: typeof import('react')['act']
let _createElement: typeof import('react')['createElement']
let _createRoot: typeof import('react-dom/client')['createRoot']
let PromoterHint: typeof import('./promoter-hint')['PromoterHint']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ PromoterHint } = await import('./promoter-hint'))
})

async function mountHint(settings: AffiliateSettingsView | null) {
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const element: ReactElement = _createElement(PromoterHint, { settings })
  await _act(async () => {
    root.render(element)
  })
  await _act(async () => undefined)
  return {
    text: () => host.textContent ?? '',
    cleanup: async () => {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

describe('PromoterHint：语义来自端口快照', () => {
  test('mode=assigned 说明仅被标记为推广人的账号可获得返佣', async () => {
    const view = await mountHint({ enabled: true, mode: 'assigned', rateBps: 1200 })
    try {
      expect(view.text()).toContain('仅被标记为推广人的账号可获得返佣')
    } finally {
      await view.cleanup()
    }
  })

  test('mode=all 说明所有账号均可推广', async () => {
    const view = await mountHint({ enabled: true, mode: 'all', rateBps: 1200 })
    try {
      expect(view.text()).toContain('所有账号均可推广')
    } finally {
      await view.cleanup()
    }
  })

  test('enabled=false 说明返佣未启用，即便 mode=all 也不误导', async () => {
    const view = await mountHint({ enabled: false, mode: 'all', rateBps: 1200 })
    try {
      expect(view.text()).toContain('返佣未启用')
      expect(view.text()).not.toContain('所有账号均可推广')
    } finally {
      await view.cleanup()
    }
  })

  test('未知 mode 如实展示策略值，settings 为 null 不渲染', async () => {
    const known = await mountHint({ enabled: true, mode: 'custom-mode', rateBps: 1200 })
    try {
      expect(known.text()).toContain('custom-mode')
    } finally {
      await known.cleanup()
    }
    const empty = await mountHint(null)
    try {
      expect(empty.text()).toBe('')
    } finally {
      await empty.cleanup()
    }
  })
})
