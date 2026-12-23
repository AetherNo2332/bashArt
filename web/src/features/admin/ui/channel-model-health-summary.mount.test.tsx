import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts } from '../model/ports'
import type { AdminChannelModelHealth } from '../model/types'

/**
 * 模型级健康摘要挂载回归：进入页面只读一次 `listChannelModelHealth`，
 * 真实展示后端读时聚合数字；null / 抛错时如实显示不可用，空列表显示空态。
 */

const win = new Window({ url: 'http://localhost:5274/admin/channels' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.HTMLInputElement = win.HTMLInputElement
scope.SVGElement = win.SVGElement
scope.DocumentFragment = win.DocumentFragment
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.CustomEvent = win.CustomEvent
scope.NodeFilter = win.NodeFilter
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

class StubMutationObserver {
  observe() {}
  disconnect() {}
  unobserve() {}
}
scope.MutationObserver = (win.MutationObserver ?? StubMutationObserver) as unknown as typeof MutationObserver

beforeAll(async () => {
  const { initI18n, changeLocale } = await import('@/i18n')
  await initI18n()
  await changeLocale('zh-CN')
})

let _act: typeof import('react')['act']
let _createElement: typeof import('react')['createElement']
let _createRoot: typeof import('react-dom/client')['createRoot']
let createUnavailableAdminPorts: typeof import('../api/unavailable-ports')['createUnavailableAdminPorts']
let ChannelModelHealthSummary: typeof import('./channel-model-health-summary')['ChannelModelHealthSummary']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ createUnavailableAdminPorts } = await import('../api/unavailable-ports'))
  ;({ ChannelModelHealthSummary } = await import('./channel-model-health-summary'))
})

const HEALTH: AdminChannelModelHealth[] = [
  {
    channelId: 'c1',
    channelName: 'Primary',
    modelKey: 'gpt-x',
    requests24h: 100,
    succeeded24h: 97,
    failed24h: 3,
    successRate24h: 0.97,
    requests7d: 700,
    succeeded7d: 680,
    failed7d: 20,
    successRate7d: 0.9714,
    p95LatencyMs24h: 1234,
    recentResults: [true, true, false],
    lastErrorCode: 'timeout',
    lastFailedAt: '2026-12-20T10:00:00Z',
    lastCalledAt: '2026-12-21T10:00:00Z',
  },
  {
    channelId: 'c2',
    channelName: 'Idle',
    modelKey: 'idle-model',
    requests24h: 0,
    succeeded24h: 0,
    failed24h: 0,
    successRate24h: null,
    requests7d: 0,
    succeeded7d: 0,
    failed7d: 0,
    successRate7d: null,
    p95LatencyMs24h: 0,
    recentResults: [],
    lastErrorCode: '',
    lastFailedAt: '',
    lastCalledAt: '',
  },
]

async function mount(overrides: Partial<AdminPorts>) {
  const ports: AdminPorts = { ...createUnavailableAdminPorts(), ...overrides }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const element: ReactElement = _createElement(ChannelModelHealthSummary, { ports })
  await _act(async () => {
    root.render(element)
  })
  await _act(async () => {
    await Promise.resolve()
    await Promise.resolve()
  })
  return {
    host,
    cleanup: async () => {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

async function loadMessages() {
  return (await import('../messages/zh-CN')).default
}

describe('ChannelModelHealthSummary 模型级健康摘要', () => {
  test('进入页面只读一次健康端口，按真实聚合数字渲染成功率 / 请求 / P95 / 近期结果', async () => {
    const zh = await loadMessages()
    let calls = 0
    let seenArg: unknown = 'not-called'
    const view = await mount({
      listChannelModelHealth: async (channelId?: string) => {
        calls += 1
        seenArg = channelId
        return HEALTH
      },
    })
    try {
      expect(calls).toBe(1)
      expect(seenArg).toBeUndefined()
      const text = view.host.textContent ?? ''
      expect(text).toContain(zh['admin.modelHealth.title'])
      expect(text).toContain('Primary · gpt-x')
      expect(text).toContain('Idle · idle-model')
      expect(text).toContain('97.0%')
      expect(text).toContain('1234ms')

      const rows = Array.from(view.host.querySelectorAll('tbody tr'))
      expect(rows).toHaveLength(2)
      const firstCells = Array.from(rows[0]!.querySelectorAll('td'))
      expect(firstCells).toHaveLength(6)
      // 24h 请求列：请求数 + 成功 / 失败小计
      expect(firstCells[2]!.textContent).toContain('100')
      expect(firstCells[2]!.textContent).toContain(zh['admin.modelHealth.succeeded24h'])
      expect(firstCells[2]!.textContent).toContain('97')
      expect(firstCells[2]!.textContent).toContain(zh['admin.modelHealth.failed24h'])
      expect(firstCells[2]!.textContent).toContain('3')
      // 近期结果：3 个语义色小圆点（true=success / false=danger）
      const dots = Array.from(firstCells[4]!.querySelectorAll('span[class*="rounded-full"]'))
      expect(dots).toHaveLength(3)
      expect(dots[0]!.className).toContain('bg-success')
      expect(dots[2]!.className).toContain('bg-danger')
      // 最后失败如实展示
      expect(firstCells[5]!.textContent).toContain('2026-12-20T10:00:00Z')

      // 无请求行：成功率 / 近期结果 / 最后失败均显示占位
      const secondCells = Array.from(rows[1]!.querySelectorAll('td'))
      expect(secondCells[1]!.textContent?.trim()).toBe(zh['admin.modelHealth.none'])
      expect(secondCells[4]!.textContent?.trim()).toBe(zh['admin.modelHealth.none'])
      expect(secondCells[5]!.textContent?.trim()).toBe(zh['admin.modelHealth.none'])
    } finally {
      await view.cleanup()
    }
  })

  test('端口返回 null 或抛错时如实提示不可用，不渲染假数字', async () => {
    const zh = await loadMessages()
    const unavailable = await mount({ listChannelModelHealth: async () => null })
    try {
      expect(unavailable.host.textContent).toContain(zh['admin.modelHealth.unavailable'])
      expect(unavailable.host.querySelectorAll('tbody tr')).toHaveLength(0)
    } finally {
      await unavailable.cleanup()
    }

    const failed = await mount({
      listChannelModelHealth: async () => {
        throw new Error('network down')
      },
    })
    try {
      expect(failed.host.textContent).toContain(zh['admin.modelHealth.unavailable'])
      expect(failed.host.querySelectorAll('tbody tr')).toHaveLength(0)
    } finally {
      await failed.cleanup()
    }
  })

  test('空健康列表显示空态，不显示表头占位', async () => {
    const zh = await loadMessages()
    const view = await mount({ listChannelModelHealth: async () => [] })
    try {
      expect(view.host.textContent).toContain(zh['admin.modelHealth.empty'])
      expect(view.host.querySelectorAll('tbody tr')).toHaveLength(0)
    } finally {
      await view.cleanup()
    }
  })
})
