import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts } from '../model/ports'
import type { AdminChannelHealth } from '../model/types'

/**
 * 渠道健康摘要挂载回归：进入页面只读一次 `listChannelHealth`，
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
let ChannelHealthSummary: typeof import('./channel-health-summary')['ChannelHealthSummary']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ createUnavailableAdminPorts } = await import('../api/unavailable-ports'))
  ;({ ChannelHealthSummary } = await import('./channel-health-summary'))
})

const HEALTH: AdminChannelHealth[] = [
  {
    channelId: 'c1',
    channelName: 'Primary',
    enabled: true,
    calls24h: 5,
    success24h: 4,
    failure24h: 1,
    calls7d: 20,
    success7d: 18,
    failure7d: 2,
    lastFailureAt: '2026-12-20T10:00:00Z',
    recentFailures: [
      {
        modelKey: 'm1',
        failureCode: 'timeout',
        summary: 'upstream timeout',
        createdAt: '2026-12-20T10:00:00Z',
      },
    ],
  },
  {
    channelId: 'c2',
    channelName: 'Idle',
    enabled: false,
    calls24h: 0,
    success24h: 0,
    failure24h: 0,
    calls7d: 0,
    success7d: 0,
    failure7d: 0,
    lastFailureAt: '',
    recentFailures: [],
  },
]

async function mount(overrides: Partial<AdminPorts>) {
  const ports: AdminPorts = { ...createUnavailableAdminPorts(), ...overrides }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const element: ReactElement = _createElement(ChannelHealthSummary, { ports })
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

describe('ChannelHealthSummary 渠道健康摘要', () => {
  test('进入页面只读一次健康端口，按真实聚合数字渲染 24h / 7d 与最近失败', async () => {
    const zh = await loadMessages()
    let calls = 0
    const view = await mount({
      listChannelHealth: async () => {
        calls += 1
        return HEALTH
      },
    })
    try {
      expect(calls).toBe(1)
      const text = view.host.textContent ?? ''
      expect(text).toContain(zh['admin.channelHealth.title'])
      expect(text).toContain('Primary')
      expect(text).toContain('Idle')
      const rows = Array.from(view.host.querySelectorAll('tbody tr')).map((row) =>
        Array.from(row.querySelectorAll('td')).map((cell) => cell.textContent?.trim()),
      )
      expect(rows).toEqual([
        [
          'Primary',
          zh['admin.channelHealth.enabled'],
          '5',
          '4',
          '1',
          '20',
          '2',
          '2026-12-20T10:00:00Z',
        ],
        [
          'Idle',
          zh['admin.channelHealth.disabled'],
          '0',
          '0',
          '0',
          '0',
          '0',
          zh['admin.channelHealth.none'],
        ],
      ])
    } finally {
      await view.cleanup()
    }
  })

  test('端口返回 null 或抛错时如实提示不可用，不渲染假数字', async () => {
    const zh = await loadMessages()
    const unavailable = await mount({ listChannelHealth: async () => null })
    try {
      expect(unavailable.host.textContent).toContain(zh['admin.channelHealth.unavailable'])
      expect(unavailable.host.querySelectorAll('tbody tr')).toHaveLength(0)
    } finally {
      await unavailable.cleanup()
    }

    const failed = await mount({
      listChannelHealth: async () => {
        throw new Error('network down')
      },
    })
    try {
      expect(failed.host.textContent).toContain(zh['admin.channelHealth.unavailable'])
      expect(failed.host.querySelectorAll('tbody tr')).toHaveLength(0)
    } finally {
      await failed.cleanup()
    }
  })

  test('空健康列表显示空态，不显示表头占位', async () => {
    const zh = await loadMessages()
    const view = await mount({ listChannelHealth: async () => [] })
    try {
      expect(view.host.textContent).toContain(zh['admin.channelHealth.empty'])
      expect(view.host.querySelectorAll('tbody tr')).toHaveLength(0)
    } finally {
      await view.cleanup()
    }
  })
})
