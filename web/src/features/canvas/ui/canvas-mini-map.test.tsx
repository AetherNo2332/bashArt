import { afterEach, beforeEach, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { CanvasNode } from '../model/types'
import type { Size } from '../model/geometry'
import type { ViewportController } from '../model/viewport-controller'
import {
  activePerfMetrics,
  disablePerfMetrics,
  enablePerfMetrics,
} from '../model/perf-metrics'
import { viewportWorldRect } from '../model/minimap'

/**
 * 小地图分层（设计 §6 / D3 / D8）DOM 级验收：
 *
 * - 平移/缩放 30 帧期间静态底图重画次数为 0（perf-metrics `minimapDraws` 计数）；
 * - 拖动视口框：手势期 live 位姿改变、帧任务写框样式，松手 `endGesture` 提交一次；
 * - 点空白：`onCenterAt` 以命中世界点调用一次；
 * - 主题签名变化触发一次重画；
 * - React 不订阅 live pose：手势期 Profiler 提交 0 次。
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
scope.PointerEvent = (win as unknown as { PointerEvent?: typeof win.MouseEvent }).PointerEvent ?? win.MouseEvent
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.IS_REACT_ACT_ENVIRONMENT = true

// happy-dom 没有 ResizeObserver：小地图不挂观察器，stub 掉保持环境一致。
class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver

// happy-dom 的 canvas 2d context 为 null：夹具补一个最小 no-op context，
// 让重画路径跑通，便于用 perf-metrics 计数真实重画次数。
function fakeCanvasContext(): CanvasRenderingContext2D {
  return {
    setTransform() {},
    clearRect() {},
    strokeRect() {},
    strokeStyle: '',
    fillStyle: '',
    lineWidth: 1,
  } as unknown as CanvasRenderingContext2D
}
;(win.HTMLCanvasElement.prototype as unknown as { getContext: () => CanvasRenderingContext2D }).getContext =
  fakeCanvasContext

interface MinimapConfig {
  nodes: readonly CanvasNode[]
  selection: readonly string[]
  themeSignature: string
  containerSize: Size
}

function makeNode(id: string, x: number, y: number, w = 320, h = 168): CanvasNode {
  return {
    id,
    type: 'text',
    rawType: 'text',
    scopeId: null,
    version: 1,
    fields: { content: '', x, y, width: w, height: h },
    settings: {},
    runtime: {},
    slots: {},
  }
}

function pointerEvent(type: string, init: Record<string, unknown>): Event {
  const Ctor =
    (win as unknown as { PointerEvent?: typeof win.MouseEvent }).PointerEvent ?? win.MouseEvent
  return new Ctor(type, { bubbles: true, cancelable: true, button: 0, ...init }) as unknown as Event
}

interface MountedMinimap {
  act: (fn: () => Promise<void> | void) => Promise<void>
  controller: ViewportController
  frameEl: HTMLElement
  minimapEl: HTMLElement
  onDragCalls: Array<{ dx: number; dy: number }>
  onCenterCalls: Array<{ x: number; y: number }>
  commits: () => number
  rerender: (next: Partial<MinimapConfig>) => Promise<void>
  runFrame: (time: number) => void
  cleanup: () => Promise<void>
}

async function mountMinimap(initial: MinimapConfig): Promise<MountedMinimap> {
  const react = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  const { TooltipProvider } = await import('@/shared/ui/tooltip')
  const { CanvasMiniMap } = await import('./canvas-mini-map')
  const { createViewportController } = await import('../model/viewport-controller')
  const { useFrameScheduler } = await import('../hooks/use-frame-scheduler')

  await initI18n()

  // 可控 rAF 队列（G17：代码内不出现 rAF，只经调度器）。
  const frames: Array<(t: number) => void> = []
  const originalRaf = scope.requestAnimationFrame
  const originalCaf = scope.cancelAnimationFrame
  scope.requestAnimationFrame = (cb: (t: number) => void) => {
    frames.push(cb)
    return frames.length
  }
  scope.cancelAnimationFrame = () => {}

  const cfg = { ...initial }
  const controllerRef: { current: ViewportController | null } = { current: null }
  const onDragCalls: Array<{ dx: number; dy: number }> = []
  const onCenterCalls: Array<{ x: number; y: number }> = []
  let commits = 0

  function Host() {
    const scheduler = useFrameScheduler()
    if (controllerRef.current === null) {
      controllerRef.current = createViewportController({
        initial: { x: 0, y: 0, scale: 1 },
        onDirty: () => scheduler.invalidate(),
      })
    }
    return react.createElement(
      react.Profiler,
      { id: 'minimap', onRender: () => { commits += 1 } },
      react.createElement(
        TooltipProvider,
        null,
        react.createElement(CanvasMiniMap, {
          ...cfg,
          controller: controllerRef.current,
          onDragViewport: (dx, dy) => {
            onDragCalls.push({ dx, dy })
            // 复刻 canvas-page 接线：世界增量 × live scale → 屏幕增量，走 panBy。
            const live = controllerRef.current!.getPose()
            controllerRef.current!.panBy(-dx * live.scale, -dy * live.scale)
          },
          onCenterAt: (world) => onCenterCalls.push(world),
        }),
      ),
    )
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const container = host as unknown as HTMLDivElement
  const root = createRoot(container)

  await react.act(async () => {
    root.render(react.createElement(Host))
  })
  const runFrame = (time: number) => {
    const cbs = frames.splice(0, frames.length)
    for (const cb of cbs) cb(time)
  }
  await react.act(async () => {
    runFrame(0)
  })

  const frameEl = container.querySelector('[data-canvas-minimap-frame]') as HTMLElement
  const minimapEl = container.querySelector('[data-canvas-minimap]') as HTMLElement

  const cleanup = async () => {
    await react.act(async () => {
      root.unmount()
    })
    container.remove()
    host.remove()
    scope.requestAnimationFrame = originalRaf
    scope.cancelAnimationFrame = originalCaf
  }

  const rerender = async (next: Partial<MinimapConfig>) => {
    Object.assign(cfg, next)
    await react.act(async () => {
      root.render(react.createElement(Host))
    })
    await react.act(async () => {
      runFrame(0)
    })
  }

  return {
    act: react.act,
    controller: controllerRef.current!,
    frameEl,
    minimapEl,
    onDragCalls,
    onCenterCalls,
    commits: () => commits,
    rerender,
    runFrame,
    cleanup,
  }
}

beforeEach(() => {
  enablePerfMetrics(240)
})

afterEach(() => {
  disablePerfMetrics()
})

describe('小地图静态底图：平移/缩放期间零重画', () => {
  test('平移 30 帧 + 一次缩放：minimapDraws 不增加，视口框随 live 位姿更新', async () => {
    const page = await mountMinimap({
      nodes: [makeNode('n1', 40, 60)],
      selection: [],
      themeSignature: 'light',
      containerSize: { width: 800, height: 600 },
    })
    try {
      const before = activePerfMetrics().snapshot().minimapDraws
      expect(before).toBeGreaterThanOrEqual(1)

      let time = 0
      for (let i = 1; i <= 30; i += 1) {
        await page.act(async () => {
          page.controller.panBy(12, 8)
          time += 16
          page.runFrame(time)
        })
        expect(page.frameEl.style.left).not.toBe('0px')
      }

      await page.act(async () => {
        const pose = page.controller.getPose()
        page.controller.setPose({ x: pose.x, y: pose.y, scale: 1.5 })
        time += 16
        page.runFrame(time)
      })

      // 30 帧平移 + 缩放：静态底图重画 0 次。
      expect(activePerfMetrics().snapshot().minimapDraws).toBe(before)
      expect(Number.parseFloat(page.frameEl.style.width)).toBeGreaterThan(0)
      expect(Number.parseFloat(page.frameEl.style.height)).toBeGreaterThan(0)
    } finally {
      await page.cleanup()
    }
  })
})

describe('小地图视口框手势：live 通道，松手一次提交', () => {
  test('拖动视口框：手势期 live 改变、帧任务写框；松手 endGesture 提交一次，React 不重渲染', async () => {
    const page = await mountMinimap({
      nodes: [makeNode('n1', 40, 60)],
      selection: [],
      themeSignature: 'light',
      containerSize: { width: 800, height: 600 },
    })
    try {
      const startPose = page.controller.getPose()
      const oldLeft = Number.parseFloat(page.frameEl.style.left)
      const oldTop = Number.parseFloat(page.frameEl.style.top)
      const cx = oldLeft + Number.parseFloat(page.frameEl.style.width) / 2
      const cy = oldTop + Number.parseFloat(page.frameEl.style.height) / 2

      await page.act(async () => {
        page.minimapEl.dispatchEvent(
          pointerEvent('pointerdown', { pointerId: 2, clientX: cx, clientY: cy }),
        )
      })
      expect(page.controller.isInteracting()).toBe(true)

      const afterStart = page.commits()
      await page.act(async () => {
        page.minimapEl.dispatchEvent(
          pointerEvent('pointermove', { pointerId: 2, clientX: cx + 20, clientY: cy + 10 }),
        )
      })
      // 帧任务把 live 位姿写成框样式：框随指针平移（left +20，top +10）。
      await page.act(async () => {
        page.runFrame(16)
      })

      const live = page.controller.getPose()
      expect(live.x).not.toBe(startPose.x)
      expect(live.y).not.toBe(startPose.y)
      expect(Number.parseFloat(page.frameEl.style.left)).toBeCloseTo(oldLeft + 20, 5)
      expect(Number.parseFloat(page.frameEl.style.top)).toBeCloseTo(oldTop + 10, 5)

      // 手势期 React 提交 0 次（不订阅 live pose）。
      expect(page.commits() - afterStart).toBe(0)

      await page.act(async () => {
        page.minimapEl.dispatchEvent(
          pointerEvent('pointerup', { pointerId: 2, clientX: cx + 20, clientY: cy + 10 }),
        )
      })
      expect(page.controller.isInteracting()).toBe(false)
      const committed = page.controller.getCommittedPose()
      expect(committed.x).toBe(live.x)
      expect(committed.y).toBe(live.y)
      // 提交位姿不再经 React state：手势结束只更新 controller，小地图组件不重渲染。
      expect(page.commits() - afterStart).toBe(0)
    } finally {
      await page.cleanup()
    }
  })

  test('pointercancel 同样结束手势并提交', async () => {
    const page = await mountMinimap({
      nodes: [makeNode('n1', 40, 60)],
      selection: [],
      themeSignature: 'light',
      containerSize: { width: 800, height: 600 },
    })
    try {
      const cx = Number.parseFloat(page.frameEl.style.left) + Number.parseFloat(page.frameEl.style.width) / 2
      const cy = Number.parseFloat(page.frameEl.style.top) + Number.parseFloat(page.frameEl.style.height) / 2
      await page.act(async () => {
        page.minimapEl.dispatchEvent(
          pointerEvent('pointerdown', { pointerId: 5, clientX: cx, clientY: cy }),
        )
      })
      expect(page.controller.isInteracting()).toBe(true)
      await page.act(async () => {
        page.minimapEl.dispatchEvent(
          pointerEvent('pointercancel', { pointerId: 5, clientX: cx, clientY: cy }),
        )
      })
      expect(page.controller.isInteracting()).toBe(false)
    } finally {
      await page.cleanup()
    }
  })
})

describe('小地图指针命中：点空白居中', () => {
  test('点击视口框外：onCenterAt 以命中世界点调用一次，且不在视口矩形内', async () => {
    const page = await mountMinimap({
      nodes: [makeNode('n1', 40, 60)],
      selection: [],
      themeSignature: 'light',
      containerSize: { width: 800, height: 600 },
    })
    try {
      await page.act(async () => {
        page.minimapEl.dispatchEvent(
          pointerEvent('pointerdown', { pointerId: 3, clientX: 0, clientY: 0 }),
        )
      })
      expect(page.onCenterCalls).toHaveLength(1)
      const world = page.onCenterCalls[0]!
      const vpRect = viewportWorldRect(page.controller.getPose(), { width: 800, height: 600 })
      expect(vpRect).not.toBeNull()
      const inside =
        world.x >= vpRect!.x &&
        world.x <= vpRect!.x + vpRect!.width &&
        world.y >= vpRect!.y &&
        world.y <= vpRect!.y + vpRect!.height
      expect(inside).toBe(false)
      expect(page.controller.isInteracting()).toBe(false)
    } finally {
      await page.cleanup()
    }
  })
})

describe('小地图主题签名：变化触发一次重画', () => {
  test('themeSignature light → dark：静态底图重画一次', async () => {
    const page = await mountMinimap({
      nodes: [makeNode('n1', 40, 60)],
      selection: [],
      themeSignature: 'light',
      containerSize: { width: 800, height: 600 },
    })
    try {
      const before = activePerfMetrics().snapshot().minimapDraws
      await page.rerender({ themeSignature: 'dark' })
      expect(activePerfMetrics().snapshot().minimapDraws).toBe(before + 1)
    } finally {
      await page.cleanup()
    }
  })
})
