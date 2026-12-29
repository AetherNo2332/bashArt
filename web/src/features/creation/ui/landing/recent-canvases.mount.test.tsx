import { describe, expect, test } from 'bun:test'
import type { ReactNode } from 'react'
import { Window } from 'happy-dom'
import type { CanvasLibraryPorts, CanvasSummary } from '@/features/canvas'

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as Record<string, unknown>
Object.assign(scope, {
  window: win,
  document: win.document,
  navigator: win.navigator,
  HTMLElement: win.HTMLElement,
  Element: win.Element,
  Node: win.Node,
  Event: win.Event,
  MouseEvent: win.MouseEvent,
  getComputedStyle: win.getComputedStyle.bind(win),
  IS_REACT_ACT_ENVIRONMENT: true,
})

function summary(id: string, updatedAt: string, title = `Canvas ${id}`, nodeCount = 2): CanvasSummary {
  return { id, title, nodeCount, createdAt: '2026-12-01T00:00:00Z', updatedAt }
}

function libraryPorts(list: CanvasLibraryPorts['read']['list']): CanvasLibraryPorts {
  return {
    status: 'ready',
    accountScope: 'u1',
    read: { list },
    command: {
      create: async () => ({ ok: false, reason: 'unavailable' }),
      rename: async () => ({ ok: false, reason: 'unavailable' }),
      remove: async () => ({ ok: false, reason: 'unavailable' }),
    },
  }
}

async function mount(node: ReactNode) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n, changeLocale } = await import('@/i18n')
  await initI18n()
  await changeLocale('zh-CN')
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(node)
  })
  const flush = async () => {
    await act(async () => {
      await new Promise<void>((resolve) => setTimeout(resolve, 0))
    })
  }
  return {
    host,
    flush,
    act,
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
    },
  }
}

describe('首页最近访问画布区', () => {
  test('端口未接线：显示可理解的不可用空态，不渲染卡片或假项目', async () => {
    const { createElement } = await import('react')
    const { RecentCanvases } = await import('./recent-canvases')
    const zh = (await import('../../messages/zh-CN')).default
    const view = await mount(createElement(RecentCanvases))
    try {
      expect(view.host.querySelector('[data-recent-canvases-unavailable]')?.textContent).toContain(
        zh['creation.recentCanvases.unavailable'],
      )
      expect(view.host.querySelector('[data-recent-canvases-unavailable]')?.textContent).toContain(
        zh['creation.recentCanvases.unavailableHint'],
      )
      expect(view.host.querySelector('[data-recent-canvases-error]')).toBeNull()
      expect(view.host.querySelector('[role="alert"]')).toBeNull()
      expect(view.host.querySelectorAll('[data-recent-canvas-card]').length).toBe(0)
      expect(view.host.textContent).not.toContain('Canvas ')
      expect(view.host.textContent).not.toContain(zh['creation.recentCanvases.errorTitle'])
      expect(view.host.textContent).not.toContain(zh['creation.recentCanvases.retry'])
    } finally {
      await view.cleanup()
    }
  })

  test('加载中：同尺寸骨架 5 张，无假标题/节点/时间；完成后按 updatedAt 降序且可打开与查看全部', async () => {
    const { act, createElement } = await import('react')
    const { RecentCanvases } = await import('./recent-canvases')
    let resolveList!: (value: CanvasSummary[]) => void
    const pending = new Promise<CanvasSummary[]>((resolve) => {
      resolveList = resolve
    })
    const opened: string[] = []
    let browse = 0
    const view = await mount(
      createElement(RecentCanvases, {
        ports: libraryPorts(() => pending),
        onOpenCanvas: (id: string) => opened.push(id),
        onBrowseCanvases: () => {
          browse += 1
        },
      }),
    )
    try {
      const loading = view.host.querySelector('[data-recent-canvases-loading]')
      expect(loading?.getAttribute('aria-busy')).toBe('true')
      expect(loading?.querySelectorAll('.aspect-video').length).toBe(5)
      expect(loading?.textContent?.includes('Canvas ')).toBe(false)

      await act(async () => {
        resolveList([
          summary('old', '2026-12-18T00:00:00Z'),
          summary('newest', '2026-12-20T00:00:00Z', '真实画布', 7),
          summary('middle', '2026-12-19T00:00:00Z'),
        ])
      })
      await view.flush()
      const cards = Array.from(view.host.querySelectorAll('[data-recent-canvas-card]'))
      expect(cards.map((card) => card.getAttribute('data-recent-canvas-card'))).toEqual([
        'newest',
        'middle',
        'old',
      ])
      expect(cards[0]?.textContent).toContain('真实画布')
      expect(cards[0]?.textContent).toContain('7')

      await act(async () => {
        ;(cards[0] as unknown as HTMLElement).click()
      })
      expect(opened).toEqual(['newest'])

      const browseButton = Array.from(view.host.querySelectorAll('button')).find((button) =>
        (button.textContent ?? '').includes('查看全部'),
      )
      await act(async () => {
        ;(browseButton as unknown as HTMLButtonElement).click()
      })
      expect(browse).toBe(1)
    } finally {
      await view.cleanup()
    }
  })

  test('列表失败显示可重试错误态，重试成功后回到真实卡片', async () => {
    const { createElement } = await import('react')
    const { RecentCanvases } = await import('./recent-canvases')
    let calls = 0
    const ports = libraryPorts(async () => {
      calls += 1
      if (calls === 1) throw new Error('network down')
      return [summary('retry', '2026-12-20T00:00:00Z')]
    })
    const view = await mount(createElement(RecentCanvases, { ports }))
    try {
      await view.flush()
      const error = view.host.querySelector('[data-recent-canvases-error]')
      expect(error?.getAttribute('role')).toBe('alert')
      const retry = Array.from(error?.querySelectorAll('button') ?? []).find((button) =>
        (button.textContent ?? '').includes('重试'),
      )
      expect(retry).not.toBeUndefined()
      await view.act(async () => {
        ;(retry as unknown as HTMLButtonElement).click()
      })
      await view.flush()
      expect(view.host.querySelector('[data-recent-canvas-card="retry"]')).not.toBeNull()
      expect(calls).toBe(2)
    } finally {
      await view.cleanup()
    }
  })
})
