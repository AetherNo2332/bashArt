import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * 头部动作链是"外观占位"：按节点类型派生工具图标，全部 disabled 且不挂功能；
 * 关闭按钮与拖动句柄行为不变。这里在真实 DOM 上验证占位集合 + 交互契约。
 */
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

async function mountHeader(type: 'image' | 'video' | 'text', onClose: () => void, onPointerDown?: () => void) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  const { NodePanelHeader } = await import('./node-panel-header')

  await initI18n()
  const container = win.document.createElement('div')
  win.document.body.appendChild(container)
  const root = createRoot(container as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(NodePanelHeader, { type, onClose, onPointerDown }),
    )
  })
  return {
    header: container.querySelector('header') as unknown as HTMLElement,
    cleanup: async () => {
      await act(async () => root.unmount())
      container.remove()
    },
  }
}

function actionMarkers(header: HTMLElement): string[] {
  return [...header.querySelectorAll('[data-header-action]')].map(
    (node) => (node as HTMLElement).dataset.headerAction ?? '',
  )
}

describe('节点面板头部（动作链外观占位 / 交互契约）', () => {
  test('image：风格 + 九宫格占位，字号/润色/放大常驻；不出现特效/运镜/预设', async () => {
    const { header, cleanup } = await mountHeader('image', () => {})
    try {
      const actions = actionMarkers(header)
      expect(actions).toContain('style')
      expect(actions).toContain('nine-grid')
      expect(actions).toEqual(['font-size', 'style', 'nine-grid', 'polish', 'expand'])
      expect(actions).not.toContain('effect')
      expect(actions).not.toContain('motion')
      expect(actions).not.toContain('preset')
    } finally {
      await cleanup()
    }
  })

  test('video：特效 + 运镜占位，不出现风格/九宫格', async () => {
    const { header, cleanup } = await mountHeader('video', () => {})
    try {
      expect(actionMarkers(header)).toEqual(['font-size', 'effect', 'motion', 'polish', 'expand'])
    } finally {
      await cleanup()
    }
  })

  test('text：老「文本生成」composer 头部，只留提示词模板 + 字号占位', async () => {
    const { header, cleanup } = await mountHeader('text', () => {})
    try {
      expect(actionMarkers(header)).toEqual(['preset', 'font-size'])
      expect(header.textContent).toContain('文本生成')
      const preset = header.querySelector('[data-header-action="preset"]') as HTMLButtonElement
      expect(preset.textContent).toContain('提示词模板')
      expect(preset.disabled).toBe(true)
      expect(header.querySelector('[data-reference-count]')).toBeNull()
    } finally {
      await cleanup()
    }
  })

  test('动作占位全部 disabled；参考计数胶囊空态为 0', async () => {
    const { header, cleanup } = await mountHeader('image', () => {})
    try {
      const actions = [...header.querySelectorAll('[data-header-action]')] as HTMLButtonElement[]
      expect(actions.length).toBeGreaterThan(0)
      expect(actions.every((button) => button.disabled)).toBe(true)
      expect((header.querySelector('[data-reference-count]') as HTMLElement)?.textContent?.trim()).toBe('0')
    } finally {
      await cleanup()
    }
  })

  test('关闭按钮可点：触发 onClose；点按钮不启动节点拖动', async () => {
    let closed = 0
    let dragged = 0
    const { header, cleanup } = await mountHeader('image', () => { closed += 1 }, () => { dragged += 1 })
    try {
      const close = header.querySelector('button[aria-label]') as HTMLButtonElement
      await close.click()
      expect(closed).toBe(1)

      const action = header.querySelector('[data-header-action]') as unknown as HTMLButtonElement
      action.dispatchEvent(new win.MouseEvent('pointerdown', { bubbles: true }) as unknown as Event)
      expect(dragged).toBe(0)
    } finally {
      await cleanup()
    }
  })
})
