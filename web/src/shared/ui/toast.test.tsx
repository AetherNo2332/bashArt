import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ToastController } from './toast'

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.SVGElement = win.SVGElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.IS_REACT_ACT_ENVIRONMENT = true

async function mountToastHost() {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { ToastProvider, useToast } = await import('./toast')

  let ctrl: ToastController | null = null
  function Probe() {
    ctrl = useToast()
    return null
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(ToastProvider, {
        defaultCloseLabel: 'Close',
        children: createElement(Probe),
      }),
    )
  })
  return {
    host,
    toast: () => {
      if (!ctrl) throw new Error('toast controller missing')
      return ctrl
    },
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
    },
  }
}

describe('ToastProvider 全局提示栈', () => {
  test('支持四种语义等级颜色，相同 id 原地更新不重复堆积', async () => {
    const { act } = await import('react')
    const h = await mountToastHost()
    try {
      await act(async () => {
        h.toast().show({ id: 't1', tone: 'info', title: 'Info' })
        h.toast().show({ id: 't2', tone: 'danger', title: 'Danger' })
        h.toast().show({ id: 't3', tone: 'success', title: 'Success' })
        h.toast().show({ id: 't1', tone: 'warning', title: 'Updated Warning' })
      })

      const t1 = h.host.querySelectorAll('[data-toast-id="t1"]')
      expect(t1.length).toBe(1)
      expect(t1[0]?.getAttribute('data-tone')).toBe('warning')
      expect(t1[0]?.getAttribute('role')).toBe('status')
      expect(h.host.querySelector('[data-toast-id="t2"]')?.getAttribute('role')).toBe('alert')
      expect(h.host.querySelector('[data-toast-id="t3"]')?.className).toContain('border-l-success')
    } finally {
      await h.cleanup()
    }
  })

  test('点击关闭按钮移除对应 Toast 并触发 onDismiss', async () => {
    const { act } = await import('react')
    const h = await mountToastHost()
    let dismissed = 0
    try {
      await act(async () => {
        h.toast().show({
          id: 'closable',
          tone: 'info',
          title: 'Notice',
          onDismiss: () => {
            dismissed += 1
          },
        })
      })
      const btn = h.host.querySelector('[data-toast-id="closable"] button[aria-label="Close"]') as
        | { click: () => void }
        | null
      expect(btn).not.toBeNull()
      await act(async () => {
        btn?.click()
      })
      expect(h.host.querySelector('[data-toast-id="closable"]')).toBeNull()
      expect(dismissed).toBe(1)
    } finally {
      await h.cleanup()
    }
  })
})
