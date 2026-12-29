import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { SettingsStatus } from '../hooks/use-auth-settings'
import type { AuthSettings } from '../model/types'

const win = new Window({ url: 'http://localhost/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.localStorage = win.localStorage
scope.HTMLElement = win.HTMLElement
scope.SVGElement = win.SVGElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.IS_REACT_ACT_ENVIRONMENT = true

function makeSettings(overrides: Partial<AuthSettings> = {}): AuthSettings {
  return {
    available: true,
    firstUser: false,
    allowRegister: true,
    requireEmailOnRegister: false,
    requireVerificationOnRegister: false,
    emailRecoveryEnabled: true,
    loginMode: 'modal',
    loginMethods: [],
    agreementTitle: 'Terms',
    agreementContent: 'Body',
    oidcProviders: [],
    linuxDoEnabled: false,
    ...overrides,
  }
}

async function mountNotices(props: {
  status: SettingsStatus
  settings: AuthSettings
  reload?: () => void
}) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  const { ToastProvider } = await import('@/shared/ui/toast')
  const { SettingsNotices } = await import('./settings-notices')
  await initI18n()

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        ToastProvider,
        null,
        createElement(SettingsNotices, {
          status: props.status,
          settings: props.settings,
          error: null,
          reload: props.reload ?? (() => undefined),
        }),
      ),
    )
  })
  return {
    host,
    click: async (selector: string) => {
      const el = host.querySelector(selector) as HTMLButtonElement | null
      expect(el).not.toBeNull()
      await act(async () => {
        el?.click()
      })
    },
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
    },
  }
}

describe('SettingsNotices Toast 警告等级', () => {
  test('首用户渲染 info 蓝色 Toast，仅密码登录渲染 warning 琥珀 Toast，可独立关闭', async () => {
    const view = await mountNotices({
      status: 'ready',
      settings: makeSettings({ firstUser: true, loginMethods: [] }),
    })
    try {
      const firstUser = view.host.querySelector('[data-toast-id="auth:firstUser"]')
      const noMethod = view.host.querySelector('[data-toast-id="auth:noMethod"]')
      expect(firstUser?.getAttribute('data-tone')).toBe('info')
      expect(firstUser?.className).toContain('border-l-info')
      expect(noMethod?.getAttribute('data-tone')).toBe('warning')
      expect(noMethod?.className).toContain('border-l-warning')

      await view.click('[data-toast-id="auth:noMethod"] button[aria-label]')
      expect(view.host.querySelector('[data-toast-id="auth:noMethod"]')).toBeNull()
      expect(view.host.querySelector('[data-toast-id="auth:firstUser"]')).not.toBeNull()
    } finally {
      await view.cleanup()
    }
  })

  test('配置读取失败渲染 warning Toast 且点击重新读取触发 reload', async () => {
    let reloads = 0
    const view = await mountNotices({
      status: 'error',
      settings: makeSettings({ available: false }),
      reload: () => {
        reloads += 1
      },
    })
    try {
      const errToast = view.host.querySelector('[data-toast-id="auth:configError"]')
      expect(errToast?.getAttribute('data-tone')).toBe('warning')
      const buttons = errToast?.querySelectorAll('button')
      expect(buttons && buttons.length >= 2).toBe(true)
      const retryBtn = buttons?.[0]
      expect(retryBtn).toBeDefined()
      const { act } = await import('react')
      await act(async () => {
        retryBtn?.click()
      })
      expect(reloads).toBe(1)
    } finally {
      await view.cleanup()
    }
  })
})
