import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * 面板几何的 DOM 级证据：
 * - 宽度只有 `panelWidthFor` 一个来源，组件把返回值直接拍进 `style.width`（CSS 里没有第二份 clamp）；
 * - 落位只有 `placePanel` 一个来源：节点**下方居中**、水平按视口夹取。
 * 这里渲染真实组件、换缩放 / 视口宽度重渲染，断言"跟着节点屏宽联动、窄视口不越界、挂在节点下方"。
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
scope.requestAnimationFrame = (callback: (time: number) => void) => setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

// happy-dom 没有 ResizeObserver：`useElementSize` 只用它跟随尺寸，stub 掉即可（首帧已手工量）。
class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver

const NODE_WIDTH = 480
const NODE_HEIGHT = 168
const NODE_LEFT = 600
const NODE_TOP = 80

const node = {
  id: 'n1',
  type: 'text' as const,
  rawType: 'text',
  scopeId: null,
  version: 1,
  fields: { content: 'hello', x: 40, y: 60, width: NODE_WIDTH, height: NODE_HEIGHT },
  settings: {},
  runtime: {},
  slots: {},
}

/** 节点屏幕矩形 = 世界宽高 × 缩放（页面就是这么算的）。 */
function anchorFor(scale: number) {
  return {
    x: NODE_LEFT,
    y: NODE_TOP,
    width: NODE_WIDTH * scale,
    height: NODE_HEIGHT * scale,
  }
}

async function mountPanel(props: { scale: number; viewportWidth: number }) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  const { useCanvasStore } = await import('../model/store')
  const { NodePanelOverlay } = await import('./node-panel-overlay')

  await initI18n()
  useCanvasStore.setState({
    document: { canvasId: 'c1', revision: 1, nodes: { n1: node } },
    selection: ['n1'],
  })

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const container = host as unknown as HTMLDivElement
  const root = createRoot(container)

  const render = async (next: { scale: number; viewportWidth: number }) => {
    await act(async () => {
      root.render(
        createElement(NodePanelOverlay, {
          nodeId: 'n1',
          anchor: anchorFor(next.scale),
          viewportSize: { width: next.viewportWidth, height: 900 },
          onClose: () => {},
          onCommitField: () => {},
          onClearField: () => {},
        }),
      )
    })
    const panel = container.querySelector('[data-node-panel]') as HTMLElement | null
    return panel
  }

  const panel = await render(props)
  const cleanup = async () => {
    await act(async () => {
      root.unmount()
    })
    container.remove()
    host.remove()
  }
  return { panel, render, cleanup }
}

describe('节点面板几何（DOM 级）', () => {
  test('宽视口：节点屏宽 480 × 1.5 = 720，落在 680–920 内', async () => {
    const { panel, cleanup } = await mountPanel({ scale: 1, viewportWidth: 1440 })
    try {
      expect(panel).not.toBeNull()
      expect(panel!.style.width).toBe('720px')
    } finally {
      await cleanup()
    }
  })

  test('缩放变化时跟随：同节点 k2 → 夹到上限 920，k0.5 → 夹到下限 680', async () => {
    const { render, cleanup } = await mountPanel({ scale: 1, viewportWidth: 1440 })
    try {
      const zoomed = await render({ scale: 2, viewportWidth: 1440 })
      expect(zoomed!.style.width).toBe('920px')
      const back = await render({ scale: 0.5, viewportWidth: 1440 })
      expect(back!.style.width).toBe('680px')
    } finally {
      await cleanup()
    }
  })

  test('落位：挂在节点下方居中（水平中心对节点中心，垂直留 10px）', async () => {
    const { panel, cleanup } = await mountPanel({ scale: 1, viewportWidth: 1440 })
    try {
      const width = 720
      const center = NODE_LEFT + (NODE_WIDTH * 1) / 2
      expect(Number.parseFloat(panel!.style.left)).toBe(center - width / 2)
      // 面板实测高度在 happy-dom 里为 0：top = 节点底边 + 10。
      expect(Number.parseFloat(panel!.style.top)).toBe(NODE_TOP + NODE_HEIGHT + 10)
    } finally {
      await cleanup()
    }
  })

  test('窄视口：退化为 视口宽 − 2×16，且水平不越界', async () => {
    const { panel, cleanup } = await mountPanel({ scale: 1, viewportWidth: 640 })
    try {
      expect(panel!.style.width).toBe('608px')
      // 位置也夹在容器内：left + width 不超过容器宽 − 间距。
      expect(Number.parseFloat(panel!.style.left)).toBeLessThanOrEqual(640 - 608 - 16)
    } finally {
      await cleanup()
    }
  })
})