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
    files: {
      async save() {},
    },
    viewportPreference: {
      load() {
        return null
      },
      save() {},
    },
    accountScope: 'test-account',
    drawingEngine: 'excalidraw',
    modelCatalog: {
      async listModels() {
        return []
      },
      async capability() {
        throw new Error('no capability in mount stub')
      },
    },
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
    const editor = () => container.querySelector('[data-text-node-editor]')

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
    const dblclick = (target: unknown) =>
      fire(target, new win.MouseEvent('dblclick', { bubbles: true }) as unknown as Event)
    const selectToolButton = () => container.querySelector('[aria-label="框选"]') as HTMLElement | null

    const cleanup = async () => {
      await act(async () => {
        root.unmount()
      })
      container.remove()
      host.remove()
    }

    return { node, viewport, panel, editor, press, release, move, pressEscape, click, dblclick, selectToolButton, cleanup }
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

  test('文本节点：单击仍是 data-node-panel 浮动面板；双击打开独立编辑弹窗并取消节点内联编辑', async () => {
    const page = await mountPage()
    try {
      // 单击：老 composer 浮动面板（data-node-panel），不是编辑弹窗。
      await page.press(page.node!, 100, 100)
      await page.release(100, 100)
      expect(page.panel()).not.toBeNull()
      expect(page.editor()).toBeNull()

      // 双击：编辑弹窗出现（独立属性），浮动面板收起；节点本体不再出现内联 textarea。
      await page.dblclick(page.node!)
      expect(page.panel()).toBeNull()
      expect(page.editor()).not.toBeNull()
      expect(page.node!.querySelector('textarea')).toBeNull()

      // ESC：先关编辑弹窗。
      await page.pressEscape()
      expect(page.editor()).toBeNull()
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
      // 节点由场景窗口挂载，LOD 档位落到节点元素 data-lod（happy-dom 容器零尺寸，
      // 解析出的档位可能是 proxy；只要是合法 LOD 即符合装配约定）。
      const nodeEl = container.querySelector('[data-node-id="n1"]')
      expect(nodeEl).not.toBeNull()
      expect(['full', 'compact', 'proxy']).toContain(nodeEl!.getAttribute('data-lod') as string)
      // HUD 仅探针开启（?canvasPerf=1）时挂载；默认不渲染。
      expect(container.querySelector('[data-perf-hud]')).toBeNull()
      // 首屏允许"渲染 + 快照安装后再渲染"，但绝不允许自触发成百上千轮。
      expect(renders).toBeGreaterThan(0)
      expect(renders).toBeLessThanOrEqual(4)

      // 浮层全部挂载：底部 dock、缩放条、小地图。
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

describe('视口帧通道：平移 / 滚轮手势期 React 提交 0 次', () => {
  /** happy-dom 的 PointerEvent 与 MouseEvent 同源；没有 PointerEvent 时用 MouseEvent 兜底。 */
  function pointerEvent(type: string, init: Record<string, unknown>): Event {
    const Ctor =
      (win as unknown as { PointerEvent?: typeof win.MouseEvent }).PointerEvent ?? win.MouseEvent
    return new Ctor(type, { bubbles: true, cancelable: true, button: 0, ...init }) as unknown as Event
  }

  function wheelEvent(deltaY: number, clientX: number, clientY: number): Event {
    const Ctor =
      (win as unknown as { WheelEvent?: typeof win.MouseEvent }).WheelEvent ?? win.MouseEvent
    const event = new Ctor('wheel', { bubbles: true, cancelable: true }) as unknown as Record<string, unknown>
    // happy-dom 的 WheelEvent 不在 init 里落 clientX/clientY，显式定义与 deltaY 同口径。
    Object.defineProperty(event, 'deltaY', { value: deltaY, configurable: true })
    Object.defineProperty(event, 'clientX', { value: clientX, configurable: true })
    Object.defineProperty(event, 'clientY', { value: clientY, configurable: true })
    return event as unknown as Event
  }

  /** 可控 rAF 队列 + Profiler 提交计数（Profiler onRender 覆盖子树内任意一次 React 提交）。 */
  async function mountWithFrames() {
    const scope = globalThis as unknown as Record<string, unknown>
    const originalRaf = scope.requestAnimationFrame
    const originalCaf = scope.cancelAnimationFrame
    const frames: Array<(t: number) => void> = []
    scope.requestAnimationFrame = (cb: (t: number) => void) => {
      frames.push(cb)
      return frames.length
    }
    scope.cancelAnimationFrame = () => {}
    const runFrame = (time: number) => {
      const callbacks = frames.splice(0, frames.length)
      for (const cb of callbacks) cb(time)
    }

    const { act, createElement, Profiler } = await import('react')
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
    let commits = 0

    await act(async () => {
      root.render(
        createElement(
          Profiler,
          {
            id: 'canvas',
            onRender: () => {
              commits += 1
            },
          },
          createElement(TooltipProvider, null, createElement(CanvasPage, { canvasId: 'c1', ports })),
        ),
      )
    })
    await act(async () => {
      runFrame(0)
    })

    const viewportEl = container.querySelector('[role="application"]') as HTMLElement
    const worldEl = container.querySelector('[data-canvas-world]') as HTMLElement
    const gridEl = container.querySelector('[data-canvas-grid]') as HTMLElement

    const fire = async (target: unknown, event: Event) => {
      await act(async () => {
        ;(target as { dispatchEvent(next: Event): boolean }).dispatchEvent(event)
      })
    }

    const cleanup = async () => {
      await act(async () => {
        root.unmount()
      })
      container.remove()
      host.remove()
      scope.requestAnimationFrame = originalRaf
      scope.cancelAnimationFrame = originalCaf
    }

    return { act, commits: () => commits, runFrame, viewportEl, worldEl, gridEl, container, fire, cleanup }
  }

  test('平移 60 帧：每帧世界层 transform 贴合指针，提交 0 次；松手后 1 次', async () => {
    const page = await mountWithFrames()
    try {
      // 默认 hand 工具：空白左键平移。
      await page.fire(page.viewportEl, pointerEvent('pointerdown', { pointerId: 7, clientX: 100, clientY: 100 }))
      const afterStart = page.commits()
      let time = 0
      for (let i = 1; i <= 60; i += 1) {
        await page.act(async () => {
          page.viewportEl.dispatchEvent(
            pointerEvent('pointermove', { pointerId: 7, clientX: 100 + i * 2, clientY: 100 + i }),
          )
          time += 16
          page.runFrame(time)
        })
        expect(page.worldEl.style.transform).toContain(`translate3d(${i * 2}px, ${i}px`)
        expect(page.commits() - afterStart).toBe(0)
      }
      expect(page.worldEl.style.transform).toBe('translate3d(120px, 60px, 0px) scale(1)')
      // 网格：dots 24 基准，step 24，offset = mod(pose, 24)。
      expect(page.gridEl.style.backgroundSize).toBe('24px 24px')
      expect(page.gridEl.style.backgroundPosition).toBe('0px 12px')

      await page.fire(page.viewportEl, pointerEvent('pointerup', { pointerId: 7, clientX: 220, clientY: 160 }))
      expect(page.commits() - afterStart).toBe(1)
    } finally {
      await page.cleanup()
    }
  })

  test('滚轮 60 帧：提交 0 次；静置 120ms 提交到 controller 后仍不触发 React 重渲染', async () => {
    const page = await mountWithFrames()
    try {
      const before = page.commits()
      let time = 0
      for (let i = 1; i <= 60; i += 1) {
        await page.act(async () => {
          page.viewportEl.dispatchEvent(wheelEvent(-40, 200, 200))
          time += 16
          page.runFrame(time)
        })
        expect(page.commits() - before).toBe(0)
      }
      expect(page.worldEl.style.transform).toContain('scale(')
      expect(page.worldEl.style.transform).not.toBe('translate3d(0px, 0px, 0px) scale(1)')

      await page.act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 150))
      })
      // 提交位姿不进页面 React 树：静置提交后内容层 / 页面同样零提交，百分比读数由帧任务直写。
      expect(page.commits() - before).toBe(0)
      const labels = Array.from(page.container.querySelectorAll('[data-viewport-zoom-label]'))
      expect(labels.length).toBeGreaterThan(0)
      expect(labels.every((el) => /^\d+%$/.test(el.textContent ?? ''))).toBe(true)
    } finally {
      await page.cleanup()
    }
  })

  test('滚轮缩放走容器原生 wheel 监听（passive: false）：preventDefault 生效，忽略目标放行', async () => {
    type WheelRegistration = { target: unknown; options: unknown }
    const registrations: WheelRegistration[] = []
    // happy-dom 的 Window.EventTarget 与元素原型链上的 EventTarget 不是同一个类，沿元素原型链定位监听实现。
    const probe = win.document.createElement('div')
    let proto = Object.getPrototypeOf(probe) as object | null
    while (proto && !Object.prototype.hasOwnProperty.call(proto, 'addEventListener')) {
      proto = Object.getPrototypeOf(proto) as object | null
    }
    const targetProto = proto as {
      addEventListener: (type: string, listener: unknown, options?: unknown) => unknown
    }
    const originalAdd = targetProto.addEventListener
    targetProto.addEventListener = function (
      this: unknown,
      type: string,
      listener: unknown,
      options?: unknown,
    ) {
      if (type === 'wheel') registrations.push({ target: this, options })
      return originalAdd.call(this, type, listener, options)
    }
    let page: Awaited<ReturnType<typeof mountWithFrames>> | null = null
    try {
      page = await mountWithFrames()

      // 视口容器上必须注册的是原生非 passive listener（React 根委托的 wheel 是 passive）。
      const containerReg = registrations.find((entry) => entry.target === page!.viewportEl)
      expect(containerReg).toBeDefined()
      const passive =
        typeof containerReg!.options === 'object' && containerReg!.options !== null
          ? (containerReg!.options as AddEventListenerOptions).passive
          : undefined
      expect(passive).toBe(false)

      // 可取消的原生 wheel：preventDefault 生效（dispatchEvent 返回 false 且 defaultPrevented）。
      const zoomEvent = wheelEvent(-40, 200, 200)
      let dispatchResult = true
      await page.act(async () => {
        dispatchResult = page!.viewportEl.dispatchEvent(zoomEvent)
        page!.runFrame(16)
      })
      expect(zoomEvent.defaultPrevented).toBe(true)
      expect(dispatchResult).toBe(false)
      expect(page.worldEl.style.transform).not.toContain('scale(1)')

      // 忽略目标（输入框 / data-canvas-no-zoom / data-canvas-wheel-scroll）：
      // 不缩放也不 preventDefault，保留其原生滚动。
      const transformBefore = page.worldEl.style.transform
      const input = win.document.createElement('input') as unknown as HTMLElement
      const noZoom = win.document.createElement('div') as unknown as HTMLElement
      noZoom.setAttribute('data-canvas-no-zoom', '')
      const wheelScroll = win.document.createElement('div') as unknown as HTMLElement
      wheelScroll.setAttribute('data-canvas-wheel-scroll', '')
      for (const target of [input, noZoom, wheelScroll]) {
        page.viewportEl.appendChild(target as unknown as Node)
        const ignoredEvent = wheelEvent(-40, 200, 200)
        await page.act(async () => {
          ;(target as unknown as { dispatchEvent(next: Event): boolean }).dispatchEvent(ignoredEvent)
          page!.runFrame(32)
        })
        expect(ignoredEvent.defaultPrevented).toBe(false)
        expect(page.worldEl.style.transform).toBe(transformBefore)
        target.remove()
      }
    } finally {
      targetProto.addEventListener = originalAdd
      if (page) await page.cleanup()
    }
  })

  test('离散缩放：快捷键 0 次 React 重渲染、按钮更新读数且不牵动内容层', async () => {
    const page = await mountWithFrames()
    try {
      const before = page.commits()
      const controls = page.container.querySelector('[data-canvas-zoom-controls]') as HTMLElement
      const buttons = Array.from(controls.querySelectorAll('button'))
      const zoomIn = buttons[buttons.length - 1]!
      const labelText = () => page.container.querySelector('[data-viewport-zoom-label]')?.textContent ?? ''
      const scaleFromTransform = () =>
        Number(/scale\(([^)]+)\)/.exec(page.worldEl.style.transform)?.[1] ?? 'NaN')

      // 键盘 Ctrl+= / Ctrl+0：同一 applyCommitted 通道，不进 React。
      await page.fire(
        win as unknown as EventTarget,
        new win.KeyboardEvent('keydown', { key: '=', ctrlKey: true, bubbles: true, cancelable: true }) as unknown as Event,
      )
      await page.act(async () => {
        page.runFrame(8)
      })
      expect(scaleFromTransform()).not.toBe(1)
      expect(labelText()).toBe(`${Math.round(scaleFromTransform() * 100)}%`)
      expect(page.commits() - before).toBe(0)

      await page.fire(
        win as unknown as EventTarget,
        new win.KeyboardEvent('keydown', { key: '0', ctrlKey: true, bubbles: true, cancelable: true }) as unknown as Event,
      )
      await page.act(async () => {
        page.runFrame(16)
      })
      expect(page.worldEl.style.transform).toContain('scale(1)')
      expect(
        Array.from(page.container.querySelectorAll('[data-viewport-zoom-label]')).every(
          (el) => el.textContent === '100%',
        ),
      ).toBe(true)
      expect(page.commits() - before).toBe(0)

      // 按钮：zoom 通道同上；点击只可能触发 Tooltip 自身同值 setOpen 提交，内容层不参与。
      const beforeClick = page.commits()
      await page.fire(zoomIn, new win.MouseEvent('click', { bubbles: true, cancelable: true }) as unknown as Event)
      await page.act(async () => {
        page.runFrame(24)
      })
      expect(scaleFromTransform()).not.toBe(1)
      expect(labelText()).toBe(`${Math.round(scaleFromTransform() * 100)}%`)
      expect(page.commits() - beforeClick).toBeLessThanOrEqual(1)
    } finally {
      await page.cleanup()
    }
  })
})

describe('手势帧通道：拖动 / 缩放 / 框选期 React 提交 0 次', () => {
  function pointerEvent(type: string, init: Record<string, unknown>): Event {
    const Ctor =
      (win as unknown as { PointerEvent?: typeof win.MouseEvent }).PointerEvent ?? win.MouseEvent
    return new Ctor(type, { bubbles: true, cancelable: true, button: 0, ...init }) as unknown as Event
  }

  /** 可控 rAF 队列 + Profiler 提交计数；暴露节点 / 框选元素与 store 供断言。 */
  async function mountGesturePage() {
    const scope = globalThis as unknown as Record<string, unknown>
    const originalRaf = scope.requestAnimationFrame
    const originalCaf = scope.cancelAnimationFrame
    const frames: Array<(t: number) => void> = []
    scope.requestAnimationFrame = (cb: (t: number) => void) => {
      frames.push(cb)
      return frames.length
    }
    scope.cancelAnimationFrame = () => {}
    const runFrame = (time: number) => {
      const callbacks = frames.splice(0, frames.length)
      for (const cb of callbacks) cb(time)
    }

    const { act, createElement, Profiler } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { CanvasPage } = await import('./canvas-page')
    const { useCanvasStore } = await import('../model/store')

    await initI18n()
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)
    const ports = stubPorts() as unknown as Parameters<typeof CanvasPage>[0]['ports']
    let commits = 0

    await act(async () => {
      root.render(
        createElement(
          Profiler,
          { id: 'canvas-gesture', onRender: () => { commits += 1 } },
          createElement(TooltipProvider, null, createElement(CanvasPage, { canvasId: 'c1', ports })),
        ),
      )
    })
    await act(async () => {
      runFrame(0)
    })

    const viewportEl = container.querySelector('[role="application"]') as HTMLElement
    const nodeEl = container.querySelector('[data-node-id="n1"]') as HTMLElement
    const marqueeEl = container.querySelector('[data-canvas-marquee]') as HTMLElement

    const fire = async (target: unknown, event: Event) => {
      await act(async () => {
        ;(target as { dispatchEvent(next: Event): boolean }).dispatchEvent(event)
      })
    }
    const clickSelectTool = async () => {
      const button = container.querySelector('[aria-label="框选"]') as HTMLElement | null
      if (button) await fire(button, new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    }
    const cleanup = async () => {
      await act(async () => {
        root.unmount()
      })
      container.remove()
      host.remove()
      scope.requestAnimationFrame = originalRaf
      scope.cancelAnimationFrame = originalCaf
    }

    return {
      act,
      commits: () => commits,
      runFrame,
      fire,
      viewportEl,
      nodeEl,
      marqueeEl,
      clickSelectTool,
      cleanup,
      useCanvasStore,
    }
  }

  test('拖动 60 帧：节点元素 transform 由帧任务直写、提交 0 次；松手后 1 次并落库世界坐标', async () => {
    const page = await mountGesturePage()
    try {
      await page.fire(page.nodeEl, pointerEvent('pointerdown', { pointerId: 3, clientX: 100, clientY: 100 }))
      const afterStart = page.commits()

      let time = 0
      for (let i = 1; i <= 60; i += 1) {
        await page.act(async () => {
          page.viewportEl.dispatchEvent(
            pointerEvent('pointermove', { pointerId: 3, clientX: 100 + i * 2, clientY: 100 + i }),
          )
          time += 16
          page.runFrame(time)
        })
        expect(page.commits() - afterStart).toBe(0)
      }
      // 60 帧累计：dx=120，dy=60（scale=1，世界 = 屏幕偏移）。
      expect(page.nodeEl.style.transform).toContain('translate3d(120px, 60px')

      await page.fire(win, pointerEvent('pointerup', { pointerId: 3, clientX: 220, clientY: 160 }))
      // 松手后由数据通道落库触发提交（草稿写入 + 回执 + 面板绑定）；命令次数 / 负载与现状一致。
      expect(page.commits() - afterStart).toBeGreaterThanOrEqual(1)

      const state = page.useCanvasStore.getState()
      // 展示值 = 草稿优先；回执未安装前读 drafts（与 selectFieldValue 同口径）。
      expect(state.drafts['n1:x']?.value).toBe(160)
      expect(state.drafts['n1:y']?.value).toBe(120)
    } finally {
      await page.cleanup()
    }
  })

  test('缩放 60 帧：目标节点几何由帧任务直写、提交 0 次；松手后 1 次并落库尺寸', async () => {
    const page = await mountGesturePage()
    try {
      await page.act(async () => {
        page.useCanvasStore.getState().setSelection(['n1'])
      })
      const handle = page.viewportEl.querySelector(
        '[data-resize-handle][data-corner="se"]',
      ) as HTMLElement | null
      expect(handle).not.toBeNull()

      await page.fire(handle!, pointerEvent('pointerdown', { pointerId: 4, clientX: 100, clientY: 100 }))
      const afterStart = page.commits()

      let time = 0
      for (let i = 1; i <= 60; i += 1) {
        await page.act(async () => {
          page.viewportEl.dispatchEvent(
            pointerEvent('pointermove', { pointerId: 4, clientX: 100 + i, clientY: 100 + i }),
          )
          time += 16
          page.runFrame(time)
        })
        expect(page.commits() - afterStart).toBe(0)
      }
      // 累计 dx=60、dy=60：320+60=380，168+60=228。
      expect(page.nodeEl.style.width).toBe('380px')
      expect(page.nodeEl.style.height).toBe('228px')

      await page.fire(win, pointerEvent('pointerup', { pointerId: 4, clientX: 160, clientY: 160 }))
      expect(page.commits() - afterStart).toBeGreaterThanOrEqual(1)

      const state = page.useCanvasStore.getState()
      expect(state.drafts['n1:width']?.value).toBe(380)
      expect(state.drafts['n1:height']?.value).toBe(228)
    } finally {
      await page.cleanup()
    }
  })

  test('框选 60 帧：常驻框选元素由帧任务直写、提交 0 次；松手后 1 次并落库选区', async () => {
    const page = await mountGesturePage()
    try {
      await page.clickSelectTool()
      await page.fire(page.viewportEl, pointerEvent('pointerdown', { pointerId: 5, clientX: 400, clientY: 300 }))
      const afterStart = page.commits()

      let time = 0
      for (let i = 1; i <= 60; i += 1) {
        await page.act(async () => {
          page.viewportEl.dispatchEvent(
            pointerEvent('pointermove', { pointerId: 5, clientX: 400 - i * 5, clientY: 300 - i * 3 }),
          )
          time += 16
          page.runFrame(time)
        })
        expect(page.commits() - afterStart).toBe(0)
      }
      expect(page.marqueeEl.style.display).not.toBe('none')
      expect(Number.parseFloat(page.marqueeEl.style.width)).toBeGreaterThan(0)
      expect(Number.parseFloat(page.marqueeEl.style.height)).toBeGreaterThan(0)

      await page.fire(win, pointerEvent('pointerup', { pointerId: 5, clientX: 100, clientY: 120 }))
      expect(page.commits() - afterStart).toBeGreaterThanOrEqual(1)

      const state = page.useCanvasStore.getState()
      expect(state.selection).toContain('n1')
    } finally {
      await page.cleanup()
    }
  })
})