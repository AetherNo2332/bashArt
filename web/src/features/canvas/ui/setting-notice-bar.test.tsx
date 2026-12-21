import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/** 切模型归一提示条：notes → 可见文案（字段名走 canvas.field.<key>），可关闭。 */
const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.IS_REACT_ACT_ENVIRONMENT = true

describe('SettingNoticeBar', () => {
  test('渲染归一标注与缺必填提示；点关闭后条目移除', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { useCanvasStore } = await import('../model/store')
    const { SettingNoticeBar } = await import('./setting-notice-bar')

    await initI18n()
    useCanvasStore.getState().resetSession('c1')
    useCanvasStore.getState().pushSettingNotices([
      {
        nodeId: 'n1',
        note: { reason: 'capability_reconcile', field: 'ratio', from: '16:9', to: '1:1' },
      },
      {
        nodeId: 'n1',
        note: { reason: 'missing_required', field: 'resolution', from: '4k' },
      },
    ])

    const container = win.document.createElement('div')
    win.document.body.appendChild(container)
    const root = createRoot(container as unknown as HTMLDivElement)
    await act(async () => {
      root.render(createElement(SettingNoticeBar))
    })
    try {
      expect(container.textContent).toContain('已按当前模型能力调整「比例」：16:9 → 1:1')
      expect(container.textContent).toContain('当前模型不支持「分辨率」的原值 4k，请重新选择')

      const close = container.querySelector('button[aria-label="关闭设定提示"]') as HTMLButtonElement | null
      if (!close) throw new Error('missing dismiss button')
      await act(async () => {
        close.click()
      })
      expect(container.textContent).not.toContain('已按当前模型能力调整「比例」')
      expect(container.textContent).toContain('当前模型不支持「分辨率」')
    } finally {
      await act(async () => root.unmount())
      container.remove()
    }
  })

  test('没有标注时不渲染任何节点', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { useCanvasStore } = await import('../model/store')
    const { SettingNoticeBar } = await import('./setting-notice-bar')

    await initI18n()
    useCanvasStore.getState().resetSession('c1')
    const container = win.document.createElement('div')
    win.document.body.appendChild(container)
    const root = createRoot(container as unknown as HTMLDivElement)
    await act(async () => {
      root.render(createElement(SettingNoticeBar))
    })
    try {
      expect(container.querySelector('section')).toBeNull()
    } finally {
      await act(async () => root.unmount())
      container.remove()
    }
  })
})