import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.IS_REACT_ACT_ENVIRONMENT = true

describe('StartupGate 分层启动状态机', () => {
  test('恢复会话 / 准备环境渲染对应文案的全屏 loader，就绪渲染 children', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { StartupGate } = await import('./startup-gate')

    await initI18n()
    await changeLocale('zh-CN')
    const zh = (await import('@/app/messages/zh-CN')).default

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    try {
      await act(async () => {
        root.render(createElement(StartupGate, { stage: 'restoring-session' }))
      })
      expect(host.querySelector('[data-loading-phase="session"]')).not.toBeNull()
      expect(host.textContent).toContain(zh['app.loading.session.label'])
      expect(host.textContent).toContain(zh['app.loading.session.detail'])

      await act(async () => {
        root.render(createElement(StartupGate, { stage: 'preparing-workspace' }))
      })
      expect(host.querySelector('[data-loading-phase="workspace"]')).not.toBeNull()
      expect(host.textContent).toContain(zh['app.loading.workspace.label'])
      expect(host.textContent).toContain(zh['app.loading.workspace.detail'])

      await act(async () => {
        root.render(createElement(StartupGate, { stage: 'ready' }, createElement('p', null, 'ready-body')))
      })
      expect(host.querySelector('[data-full-screen-loader]')).toBeNull()
      expect(host.textContent).toBe('ready-body')
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })

  test('失败态显示分类标题与重试按钮，点击触发 onRetry', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { StartupGate } = await import('./startup-gate')
    const zh = (await import('@/app/messages/zh-CN')).default

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    let retries = 0

    try {
      await act(async () => {
        root.render(
          createElement(StartupGate, { stage: 'session-error', onRetry: () => { retries += 1 } }),
        )
      })
      expect(host.textContent).toContain(zh['app.loading.sessionErrorTitle'])
      expect(host.textContent).toContain(zh['app.loading.gateErrorBody'])
      const button = host.querySelector('button')
      expect(button?.textContent).toBe(zh['app.error.retry'])
      await act(async () => {
        button?.click()
      })
      expect(retries).toBe(1)

      await act(async () => {
        root.render(createElement(StartupGate, { stage: 'workspace-error' }))
      })
      expect(host.textContent).toContain(zh['app.loading.workspaceErrorTitle'])
      expect(host.querySelector('button')).toBeNull()
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })
})