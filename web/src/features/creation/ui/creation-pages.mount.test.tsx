import { describe, expect, test } from 'bun:test'
import type { ComponentType } from 'react'
import { Window } from 'happy-dom'

/**
 * creation 页面外壳挂载回归：未接入回退端口下，首页 / 会话页 / 欢迎页
 * 都要能完整渲染空态与外壳；不接真实后端、不造假数据。
 *
 * 注意：i18n 注册表由集成者收尾 `i18n:gen` 生成，本批新 key 尚未注册，
 * 因此这里只断言结构存在，不断言译文文案。
 */

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLDivElement = win.HTMLDivElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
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

async function renderPage(Page: ComponentType) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  await initI18n()

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)

  await act(async () => {
    root.render(createElement(Page))
  })
  return host
}

describe('creation 页面外壳（未接入回退）', () => {
  test('HomePage 渲染主输入区与画廊骨架', async () => {
    const { HomePage } = await import('./home-page')
    const host = await renderPage(HomePage)
    expect(host.querySelector('textarea')).not.toBeNull()
    expect(host.querySelector('button[aria-label]')).not.toBeNull()
    host.remove()
  })

  test('CreatePage 渲染工具条 / 消息空态 / composer', async () => {
    const { CreatePage } = await import('./create-page')
    const host = await renderPage(CreatePage)
    expect(host.querySelector('textarea')).not.toBeNull()
    expect(host.querySelector('button')).not.toBeNull()
    host.remove()
  })

  test('WelcomePage 渲染独立整页与外观切换', async () => {
    const { WelcomePage } = await import('./welcome-page')
    const host = await renderPage(WelcomePage)
    expect(host.querySelector('a[href="/create"]')).not.toBeNull()
    expect(host.querySelector('[role="group"]')).not.toBeNull()
    host.remove()
  })
})
