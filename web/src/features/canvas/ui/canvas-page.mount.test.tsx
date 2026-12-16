import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * 首屏挂载回归：selector 返回新引用时，zustand v5（useSyncExternalStore）
 * 会在一次渲染里不断自触发，最终抛 `Maximum update depth exceeded`。
 * 修复前本用例直接抛错（红）；修复后只渲染有限轮次并渲染出画布壳。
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

// happy-dom 没有 ResizeObserver：`useElementSize` 只用它跟随尺寸（面板靠它拿实测高度），stub 掉即可。
class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver

function stubPorts() {
  return {
    transport: {
      async read() {
        return {
          canvasId: 'c1',
          revision: 1,
          nodes: [
            {
              id: 'n1',
              type: 'text' as const,
              rawType: 'text',
              scopeId: null,
              version: 1,
              fields: { content: 'hello', x: 40, y: 60, width: 320, height: 168 },
              settings: {},
              runtime: {},
              slots: {},
            },
          ],
          // 带一条派生边：`selectEdges` 会构造新元素对象，
          // useShallow 对此无能为力 —— 这正是第二处无限重渲染的来源。
          edges: [{ from: 'n1', to: 'n1', labels: ['ref1'] }],
        }
      },
      async apply() {
        return { revision: 2, changes: [], conflicts: [] }
      },
      async head() {
        return { revision: 1 }
      },
      async *changes(_canvasId: string, _cursor: unknown, signal: AbortSignal) {
        while (!signal.aborted) await new Promise((resolve) => setTimeout(resolve, 5))
      },
    },
    clock: { now: () => Date.now(), newOpId: () => 'op-test' },
    projection: {
      async load() {
        return []
      },
      async save() {},
    },
    files: {
      async save() {},
    },
    accountScope: 'test-account',
  }
}

describe('画布节点手势 → 浮动面板（对齐老项目：单击唤出）', () => {
  /** happy-dom 的 PointerEvent 与 MouseEvent 同源；没有 PointerEvent 时用 MouseEvent 兜底。 */
  function pointerEvent(type: string, init: Record<string, unknown>): Event {
    const Ctor =
      (win as unknown as { PointerEvent?: typeof win.MouseEvent }).PointerEvent ?? win.MouseEvent
    return new Ctor(type, { bubbles: true, cancelable: true, button: 0, ...init }) as unknown as Event
  }

  async function mountPage() {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { CanvasPage } = await import('./canvas-page')

    await initI18n()
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)
    const ports = stubPorts() as unknown as Parameters<typeof CanvasPage>[0]['ports']

    await act(async () => {
      root.render(createElement(TooltipProvider, null, createElement(CanvasPage, { canvasId: 'c1', ports })))
    })

    const node = container.querySelector('[data-node-id="n1"]') as HTMLElement | null
    const viewport = container.querySelector('[role="application"]') as HTMLElement | null
    const panel = () => container.querySelector('[data-node-panel]')

    // 事件源是 happy-dom 的 Event，派发目标是 DOM lib 的类型：边界处统一走一层窄签名转换。
    const fire = async (target: unknown, event: Event) => {
      const sink = target as { dispatchEvent(next: Event): boolean }
      await act(async () => {
        sink.dispatchEvent(event)
      })
    }
    const press = (
      target: unknown,
      clientX: number,
      clientY: number,
      extra: Record<string, unknown> = {},
    ) => fire(target, pointerEvent('pointerdown', { clientX, clientY, ...extra }))
    const release = (clientX: number, clientY: number) =>
      fire(win, pointerEvent('pointerup', { clientX, clientY }))
    const move = (clientX: number, clientY: number) =>
      fire(win, pointerEvent('pointermove', { clientX, clientY }))
    const pressEscape = () =>
      fire(win, new win.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }) as unknown as Event)
    const click = (target: unknown) =>
      fire(target, new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    const selectToolButton = () => container.querySelector('[aria-label="框选"]') as HTMLElement | null

    const cleanup = async () => {
      await act(async () => {
        root.unmount()
      })
      container.remove()
      host.remove()
    }

    return { node, viewport, panel, press, release, move, pressEscape, click, selectToolButton, cleanup }
  }

  test('单击（未越过拖动阈值）即唤出面板；ESC 关闭；再点同一节点仍保持打开', async () => {
    const page = await mountPage()
    try {
      expect(page.node).not.toBeNull()
      await page.press(page.node!, 100, 100)
      await page.release(100, 100)
      expect(page.panel()).not.toBeNull()

      // 再次单击同一节点：保持打开（老项目不切换成关闭）。
      await page.press(page.node!, 100, 100)
      await page.release(100, 100)
      expect(page.panel()).not.toBeNull()

      await page.pressEscape()
      expect(page.panel()).toBeNull()
    } finally {
      await page.cleanup()
    }
  })

  test('拖动松手同样把面板绑到该节点（老 handleNodeDragEnd 口径）', async () => {
    const page = await mountPage()
    try {
      await page.press(page.node!, 100, 100)
      await page.move(160, 150)
      await page.release(160, 150)
      expect(page.panel()).not.toBeNull()
    } finally {
      await page.cleanup()
    }
  })

  test('多选修饰键单击不唤出面板', async () => {
    const page = await mountPage()
    try {
      await page.press(page.node!, 100, 100, { shiftKey: true })
      await page.release(100, 100)
      expect(page.panel()).toBeNull()
    } finally {
      await page.cleanup()
    }
  })

  test('点面板与所属节点之外即收起；点所属节点保持打开', async () => {
    const page = await mountPage()
    try {
      await page.press(page.node!, 100, 100)
      await page.release(100, 100)
      expect(page.panel()).not.toBeNull()

      // 点回所属节点：算「内部」，不收起（老项目同节点单击保持打开）。
      await page.press(page.node!, 100, 100)
      await page.release(100, 100)
      expect(page.panel()).not.toBeNull()

      // 点空白视口：在面板与节点之外 → 立即收起（hand 工具的平移手势照旧，面板单独关）。
      await page.press(page.viewport!, 900, 700)
      await page.release(900, 700)
      expect(page.panel()).toBeNull()
    } finally {
      await page.cleanup()
    }
  })

  test('select 工具：空白单击关面板（取消选择同一条路径）', async () => {
    const page = await mountPage()
    try {
      // 切到框选工具后，空白单击走 select 意图且未越阈值 → 取消选中 + 关面板。
      expect(page.selectToolButton()).not.toBeNull()
      await page.click(page.selectToolButton()!)

      await page.press(page.node!, 100, 100)
      await page.release(100, 100)
      expect(page.panel()).not.toBeNull()

      await page.press(page.viewport!, 900, 700)
      await page.release(900, 700)
      expect(page.panel()).toBeNull()
    } finally {
      await page.cleanup()
    }
  })
})

describe('CanvasPage 首屏挂载', () => {
  test('渲染出画布外壳（顶栏 + 视口 + dock），且不进入无限重渲染', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { CanvasPage } = await import('./canvas-page')

    await initI18n()

    // happy-dom 的元素类型与 TS 的 DOM lib 不同源：宿主用 happy-dom 类型，
// 交给 react-dom 的容器用 DOM lib 类型，边界处显式转换一次。
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)
    const ports = stubPorts() as unknown as Parameters<typeof CanvasPage>[0]['ports']

    let renders = 0
    function Probe() {
      renders += 1
      // Tooltip 上下文由 app 根 providers 提供（唯一装配点）；单独渲染画布时在此补一层。
      return createElement(TooltipProvider, null, createElement(CanvasPage, { canvasId: 'c1', ports }))
    }

    try {
      await act(async () => {
        root.render(createElement(Probe))
      })

      expect(container.querySelector('[role="application"]')).not.toBeNull()
      expect(container.querySelector('[role="toolbar"]')).not.toBeNull()
      expect(container.textContent).toContain('画布')
      expect(container.textContent).toContain('hello')
      // 首屏允许"渲染 + 快照安装后再渲染"，但绝不允许自触发成百上千轮。
      expect(renders).toBeGreaterThan(0)
      expect(renders).toBeLessThanOrEqual(4)

      // 浮层全部挂载：底部 dock、缩放条、小地图、右上下拉任务面板。
      const { useCanvasStore } = await import('../model/store')
      expect(container.querySelector('[data-canvas-minimap]')).not.toBeNull()
      expect(container.querySelector('[data-canvas-zoom-controls]')).not.toBeNull()

      // 选中节点后本地投影（选择层）会重渲染，仍须有限轮次。
      await act(async () => {
        useCanvasStore.getState().setSelection(['n1'])
      })
      expect(container.querySelector('[data-canvas-selection-layer]')).not.toBeNull()
      expect(renders).toBeLessThanOrEqual(6)

      // 远端事件改动节点（权威安装）同样不得引起自触发重渲染。
      await act(async () => {
        useCanvasStore.getState().installChanges({
          cursor: 'r2' as never,
          revision: 2,
          final: true,
          surface: 'user',
          ops: [{ type: 'node.upsert', nodeId: 'n1', fields: { content: 'remote' } }],
        })
      })
      expect(container.textContent).toContain('remote')
      expect(renders).toBeLessThanOrEqual(8)
    } finally {
      await act(async () => {
        root.unmount()
      })
      container.remove()
      host.remove()
    }
  })
})