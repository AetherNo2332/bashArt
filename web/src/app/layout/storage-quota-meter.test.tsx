import { describe, expect, test } from 'bun:test'
import type { ReactElement } from 'react'
import { createElement } from 'react'
import { Window } from 'happy-dom'
import type { IdentityProfile } from '@/capabilities/identity'
import type { StorageQuotaStatus } from '@/capabilities/storage-quota'
import { initI18n, changeLocale } from '@/i18n'
import type { StorageQuotaMeterPort } from './storage-quota-meter'

/**
 * 壳层容量条回归：
 * - 已登录挂载时读取一次配额状态，展示用量 / 有效容量与超限标签；
 * - 访客与加载期不发请求；读失败安静隐藏，不伪造用量。
 * 无轮询 / 定时器：用例只断言挂载期读轴调用次数。
 */

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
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
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

const TEST_PROFILE: IdentityProfile = {
  user_id: 'u-1',
  username: 'tester',
  email: 'tester@example.com',
  email_verified: true,
  display_name: 'Tester',
  role: 'viewer',
  status: 'active',
  avatar_mode: 'preset',
  avatar_preset: 'default',
  avatar_version: 1,
  created_at: '2026-01-01T00:00:00Z',
}

function quota(partial: Partial<StorageQuotaStatus>): StorageQuotaStatus {
  return {
    userId: 'u-1',
    usedBytes: 512,
    reservedBytes: 0,
    effectiveBytes: 1024,
    baseBytes: 1024,
    dailyUsedBytes: 10,
    dailyBudgetBytes: 100,
    overLimitSince: null,
    overLimit: false,
    graceExpired: false,
    readOnly: false,
    ...partial,
  }
}

interface MeterSpy {
  calls: number
  port: StorageQuotaMeterPort
}

function makePort(result: StorageQuotaStatus | Error): MeterSpy {
  const spy: MeterSpy = { calls: 0, port: { getStatus: async () => {
    spy.calls += 1
    if (result instanceof Error) throw result
    return result
  } } }
  return spy
}

async function renderMeter(options: {
  profile: IdentityProfile | null
  meterPort: StorageQuotaMeterPort
}) {
  const { act } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { IdentitySessionProvider } = await import('../providers/identity-session')
  const { StorageQuotaMeter } = await import('./storage-quota-meter')

  await initI18n()
  await changeLocale('zh-CN')
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })

  const element: ReactElement = createElement(
    QueryClientProvider,
    { client: queryClient },
    createElement(IdentitySessionProvider, {
      loadProfile: async () => options.profile,
      children: createElement(StorageQuotaMeter, { port: options.meterPort }),
    }),
  )

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(element)
  })
  const flush = async () => {
    await act(async () => {
      await Promise.resolve()
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
  }
  await flush()

  const cleanup = async () => {
    await act(async () => {
      root.unmount()
    })
    queryClient.clear()
    host.remove()
    win.document.body.innerHTML = ''
  }

  return { host, flush, cleanup }
}

describe('壳层只读容量条', () => {
  test('已登录：挂载读一次状态，渲染用量条与有效容量', async () => {
    const spy = makePort(quota({}))
    const view = await renderMeter({ profile: TEST_PROFILE, meterPort: spy.port })
    try {
      await view.flush()
      const bar = view.host.querySelector('[role="progressbar"]')
      expect(bar).not.toBeNull()
      expect(bar?.getAttribute('aria-valuenow')).toBe('50')
      expect(bar?.getAttribute('aria-label')).toContain('512 B')
      expect(bar?.getAttribute('aria-label')).toContain('KB')
      expect(spy.calls).toBe(1)
    } finally {
      await view.cleanup()
    }
  })

  test('超限：展示宽限过期 / 超限 / 只读状态标签，不出现购买入口', async () => {
    const spy = makePort(quota({ overLimit: true, graceExpired: true, readOnly: true, usedBytes: 2048 }))
    const view = await renderMeter({ profile: TEST_PROFILE, meterPort: spy.port })
    try {
      await view.flush()
      const text = view.host.textContent ?? ''
      expect(text).toContain('宽限期已结束')
      expect(text).not.toContain('购买')
      expect(view.host.querySelectorAll('a, button').length).toBe(0)
      expect(spy.calls).toBe(1)
    } finally {
      await view.cleanup()
    }
  })

  test('访客：不发配额请求，容量条隐藏', async () => {
    const spy = makePort(quota({}))
    const view = await renderMeter({ profile: null, meterPort: spy.port })
    try {
      await view.flush()
      expect(view.host.querySelector('[role="progressbar"]')).toBeNull()
      expect(spy.calls).toBe(0)
    } finally {
      await view.cleanup()
    }
  })

  test('读失败：安静隐藏，不伪造用量', async () => {
    const spy = makePort(new Error('unavailable'))
    const view = await renderMeter({ profile: TEST_PROFILE, meterPort: spy.port })
    try {
      await view.flush()
      expect(view.host.querySelector('[role="progressbar"]')).toBeNull()
      expect(view.host.textContent ?? '').toBe('')
      expect(spy.calls).toBe(1)
    } finally {
      await view.cleanup()
    }
  })
})
