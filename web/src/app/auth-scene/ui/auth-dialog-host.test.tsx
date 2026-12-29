import { describe, expect, mock, test } from 'bun:test'
import { Window } from 'happy-dom'
import { createElement, type ReactElement } from 'react'
import { IDENTITY_PROFILE_QUERY_KEY } from '../../providers/identity-session'
import { useAuthDialogStore } from '../hooks/use-auth-dialog'
import type { AuthView } from '../model/types'

/**
 * 弹窗宿主的「成功之后」闭环：AuthPanel 用桩替换，点一下即触发 onSuccess，
 * 只验证宿主接线——关框 + profile 失效重取 + 不依赖 Router context（原地恢复）。
 */

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.IS_REACT_ACT_ENVIRONMENT = true

type SuccessFn = (session?: unknown) => void

// Radix Portal 在 happy-dom 下需额外宿主环境；这里只测接线，用最小同形桩替代。
mock.module('@radix-ui/react-dialog', () => ({
  Root: ({ open, children }: { open: boolean; children: unknown }) =>
    open ? (children as ReactElement) : null,
  Portal: ({ children }: { children: unknown }) => children as ReactElement,
  Overlay: ({ className }: { className?: string }) =>
    createElement('div', { 'data-dialog-overlay': 'true', className }),
  Content: ({ className, children }: { className?: string; children: unknown }) =>
    createElement('div', { 'data-dialog-content': 'true', className }, children as ReactElement),
  Title: () => null,
}))

let capturedNavigate: ((view: AuthView) => void) | undefined

mock.module('./auth-panel', () => ({
  AuthPanel: ({ onSuccess, onNavigate }: { onSuccess?: SuccessFn; onNavigate?: (view: AuthView) => void }) => {
    capturedNavigate = onNavigate
    return createElement('button', { 'data-success': 'true', onClick: () => onSuccess?.() }, 'SUCCESS')
  },
}))

async function mountDialog() {
  const { act } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { ToastProvider } = await import('@/shared/ui/toast')
  const { AuthDialogHost } = await import('./auth-dialog-host')

  useAuthDialogStore.setState({ open: false, view: 'login', next: null, dismissedNext: null })
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(IDENTITY_PROFILE_QUERY_KEY, null)
  useAuthDialogStore.getState().openDialog('login', '/workspace?from=nav')

  // 没有 RouterProvider：若宿主误用 useNavigate/useLocation，这里就会抛错。
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        ToastProvider,
        null,
        createElement(QueryClientProvider, { client }, createElement(AuthDialogHost)),
      ),
    )
  })

  return {
    clickSuccess: async () => {
      const button = host.querySelector('[data-success]') as HTMLButtonElement | null
      expect(button).not.toBeNull()
      await act(async () => {
        button?.click()
      })
    },
    clickClose: async () => {
      const button = host.querySelector('button[aria-label]') as HTMLButtonElement | null
      expect(button).not.toBeNull()
      await act(async () => {
        button?.click()
      })
    },
    overlayClassName: () => host.querySelector('[data-dialog-overlay]')?.className ?? '',
    contentClassName: () => host.querySelector('[data-dialog-content]')?.className ?? '',
    isInvalidated: () =>
      client.getQueryCache().find({ queryKey: IDENTITY_PROFILE_QUERY_KEY })?.state.isInvalidated === true,
    navigateTo: (view: AuthView) => capturedNavigate?.(view),
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
      client.clear()
      capturedNavigate = undefined
      useAuthDialogStore.setState({ open: false, view: 'login', next: null, dismissedNext: null })
    },
  }
}

describe('AuthDialogHost 登录成功闭环', () => {
  test('关框 + 刷新 profile，不 navigate，用户留在当前业务页', async () => {
    const h = await mountDialog()
    try {
      expect(useAuthDialogStore.getState().open).toBe(true)
      expect(useAuthDialogStore.getState().next).toBe('/workspace?from=nav')
      await h.clickSuccess()
      expect(useAuthDialogStore.getState().open).toBe(false)
      expect(useAuthDialogStore.getState().dismissedNext).toBeNull()
      expect(h.isInvalidated()).toBe(true)
    } finally {
      await h.cleanup()
    }
  })

  test('主动关闭（×）记录 dismissedNext，且挂载过渡动画类名', async () => {
    const h = await mountDialog()
    try {
      expect(h.overlayClassName()).toContain('bc-dialog-overlay')
      expect(h.contentClassName()).toContain('bc-dialog-content')
      await h.clickClose()
      expect(useAuthDialogStore.getState().open).toBe(false)
      expect(useAuthDialogStore.getState().dismissedNext).toBe('/workspace?from=nav')
    } finally {
      await h.cleanup()
    }
  })

  test('弹窗内导航切换视图，不改开合与 next', async () => {
    const h = await mountDialog()
    try {
      h.navigateTo('register')
      expect(useAuthDialogStore.getState().view).toBe('register')
      expect(useAuthDialogStore.getState().open).toBe(true)
      expect(useAuthDialogStore.getState().next).toBe('/workspace?from=nav')

      h.navigateTo('recovery')
      expect(useAuthDialogStore.getState().view).toBe('recovery')
    } finally {
      await h.cleanup()
    }
  })
})
