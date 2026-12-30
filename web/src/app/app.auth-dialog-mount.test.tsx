import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

const win = new Window({ url: 'http://localhost/agent/s-cold' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.IS_REACT_ACT_ENVIRONMENT = true

describe('AuthDialogMount', () => {
  test('首屏信号未到时：未弹窗保持延后；openDialog 后立即挂载且关闭后短暂保持 latched', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { AuthDialogMount } = await import('./app')
    const { useAuthDialogStore } = await import('@/app/auth-scene')

    useAuthDialogStore.setState({ open: false, view: 'login', next: null, dismissedNext: null })

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(createElement(AuthDialogMount, null, createElement('span', null, 'auth-host')))
      })
      // 常规未登录首页：未触发弹窗前保持延后挂载。
      expect(host.textContent).toBe('')

      // 未登录冷开受保护路由：RequireAuth 调用 openDialog('login', next) 后立刻解除死锁挂载宿主。
      await act(async () => {
        useAuthDialogStore.getState().openDialog('login', '/agent/s-cold')
      })
      expect(host.textContent).toBe('auth-host')

      // 登录成功触发 closeDialog 后在首屏信号到来前仍保持 latched，避免打断刷新流程。
      await act(async () => {
        useAuthDialogStore.getState().closeDialog('success')
      })
      expect(host.textContent).toBe('auth-host')
    } finally {
      await act(async () => root.unmount())
      host.remove()
      useAuthDialogStore.setState({ open: false, view: 'login', next: null, dismissedNext: null })
    }
  })
})
