import { describe, expect, test } from 'bun:test'
import type { ReactNode } from 'react'
import { Window } from 'happy-dom'

/**
 * RouteError 分类与兜底 UI 契约：
 * - classifyRouteError 三分类（离线 / 资源加载失败 / 通用）；
 * - 离线、资源分支显示对应标题正文 + 重试按钮；通用分支显示 reload 与返回首页链接。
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

describe('classifyRouteError', () => {
  test('离线优先判为 offline', async () => {
    const { classifyRouteError } = await import('./errors')
    expect(classifyRouteError(new Error('Failed to fetch'), false)).toBe('offline')
    expect(classifyRouteError({ status: 500 }, false)).toBe('offline')
  })

  test('chunk/module/script/CSS 失败与 404/410 判为 resource', async () => {
    const { classifyRouteError } = await import('./errors')
    expect(classifyRouteError(new Error('Failed to fetch dynamically imported module: /x.js'), true)).toBe(
      'resource',
    )
    expect(classifyRouteError(new Error('Importing a module script failed.'), true)).toBe('resource')
    expect(classifyRouteError(new Error('error loading dynamically imported module'), true)).toBe('resource')
    expect(classifyRouteError(new Error('Loading chunk chunk-abc failed'), true)).toBe('resource')
    expect(classifyRouteError(new Error('ChunkLoadError: Loading CSS chunk x failed'), true)).toBe('resource')
    expect(classifyRouteError(new Error('Unable to preload CSS for /x.css'), true)).toBe('resource')
    expect(classifyRouteError(new Error('Loading CSS chunk x failed'), true)).toBe('resource')
    expect(classifyRouteError(new Error('Failed to fetch'), true)).toBe('resource')
    expect(classifyRouteError(new Response('', { status: 404 }), true)).toBe('resource')
    expect(classifyRouteError({ status: 410 }, true)).toBe('resource')
    expect(classifyRouteError({ statusCode: 404 }, true)).toBe('resource')
  })

  test('其他错误判为 generic', async () => {
    const { classifyRouteError } = await import('./errors')
    expect(classifyRouteError(new Error('boom'), true)).toBe('generic')
    expect(classifyRouteError({ status: 500, message: 'boom' }, true)).toBe('generic')
  })
})

async function renderRouteError(thrown: unknown) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { createMemoryRouter, RouterProvider } = await import('react-router-dom')
  const { RouteError } = await import('./errors')

  function Thrower(): ReactNode {
    throw thrown
  }

  const router = createMemoryRouter(
    [{ path: '/', element: createElement(Thrower), errorElement: createElement(RouteError) }],
    { initialEntries: ['/'] },
  )
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(createElement(RouterProvider, { router }))
  })
  return { host, root }
}

describe('RouteError 兜底 UI', () => {
  test('离线分支显示离线标题正文与重试按钮', async () => {
    const { act } = await import('react')
    const { initI18n, changeLocale } = await import('@/i18n')
    const zh = (await import('@/app/messages/zh-CN')).default
    await initI18n()
    await changeLocale('zh-CN')

    Object.defineProperty(win.navigator, 'onLine', { value: false, configurable: true })
    const { host, root } = await renderRouteError(new Error('Failed to fetch'))
    try {
      expect(host.textContent).toContain(zh['app.error.offlineTitle'])
      expect(host.textContent).toContain(zh['app.error.offlineBody'])
      const retry = host.querySelector('button')
      expect(retry?.textContent).toBe(zh['app.error.retry'])
    } finally {
      await act(async () => root.unmount())
      host.remove()
      Object.defineProperty(win.navigator, 'onLine', { value: true, configurable: true })
    }
  })

  test('资源失败分支显示资源标题正文与重试按钮', async () => {
    const { act } = await import('react')
    const { initI18n, changeLocale } = await import('@/i18n')
    const zh = (await import('@/app/messages/zh-CN')).default
    await initI18n()
    await changeLocale('zh-CN')

    const { host, root } = await renderRouteError(new Error('Loading chunk chunk-abc failed'))
    try {
      expect(host.textContent).toContain(zh['app.error.resourceTitle'])
      expect(host.textContent).toContain(zh['app.error.resourceBody'])
      const retry = host.querySelector('button')
      expect(retry?.textContent).toBe(zh['app.error.retry'])
    } finally {
      await act(async () => root.unmount())
      host.remove()
    }
  })

  test('通用分支显示消息、reload 按钮与返回首页链接', async () => {
    const { act } = await import('react')
    const { initI18n, changeLocale } = await import('@/i18n')
    const zh = (await import('@/app/messages/zh-CN')).default
    await initI18n()
    await changeLocale('zh-CN')

    const { host, root } = await renderRouteError(new Error('boom-generic'))
    try {
      expect(host.textContent).toContain(zh['app.error.routeTitle'])
      expect(host.textContent).toContain(zh['app.error.routeBody'])
      expect(host.textContent).toContain('boom-generic')
      const buttons = host.querySelectorAll('button')
      expect(buttons[0]?.textContent).toBe(zh['app.error.reload'])
      const home = host.querySelector('a[href="/"]')
      expect(home?.textContent).toBe(zh['app.error.backHome'])
    } finally {
      await act(async () => root.unmount())
      host.remove()
    }
  })
})
