import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { AdminPorts } from '../model/ports'
import type { AdminFeedbackItem } from '../model/types'

const win = new Window({ url: 'http://localhost:5274/admin/feedbacks' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLTextAreaElement = win.HTMLTextAreaElement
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
scope.requestAnimationFrame = (cb: (time: number) => void) => setTimeout(() => cb(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true
scope.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.MutationObserver = (win.MutationObserver ??
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  }) as unknown as typeof MutationObserver

let _act: typeof import('react')['act']
let _createElement: typeof import('react')['createElement']
let _createRoot: typeof import('react-dom/client')['createRoot']
let createUnavailableAdminPorts: typeof import('../api/unavailable-ports')['createUnavailableAdminPorts']
let FeedbacksPanel: typeof import('./feedbacks-panel')['FeedbacksPanel']
let zh: typeof import('../messages/zh-CN')['default']

beforeAll(async () => {
  const { initI18n, changeLocale } = await import('@/i18n')
  await initI18n()
  await changeLocale('zh-CN')
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ createUnavailableAdminPorts } = await import('../api/unavailable-ports'))
  ;({ FeedbacksPanel } = await import('./feedbacks-panel'))
  zh = (await import('../messages/zh-CN')).default
})

const ITEM: AdminFeedbackItem = {
  id: 'fb-1',
  userId: 'u-1',
  category: 'bug',
  title: '导出报错',
  content: '点击导出提示 500',
  status: 'open',
  adminReply: '',
  repliedBy: '',
  repliedAt: null,
  archivedAt: null,
  revision: 3,
  createdAt: '2026-12-20T00:00:00Z',
  updatedAt: '2026-12-20T00:00:00Z',
}

describe('FeedbacksPanel', () => {
  test('点击行打开详情并保存回复，409 冲突展示明确提示', async () => {
    const updateCalls: unknown[] = []
    let archived = false
    let deleted = false
    let conflictNext = true
    const ports: AdminPorts = {
      ...createUnavailableAdminPorts(),
      listFeedbacks: async () => ({
        rows: [{ id: ITEM.id, title: ITEM.title, kind: ITEM.category, status: ITEM.status, time: ITEM.createdAt, userId: ITEM.userId, revision: ITEM.revision }],
        total: 1,
        page: 1,
      }),
      getFeedback: async () => ITEM,
      updateFeedback: async (id, draft, expectedRevision) => {
        updateCalls.push({ id, draft, expectedRevision })
        if (conflictNext) {
          conflictNext = false
          return { ok: false, kind: 'conflict', status: 409, code: 'feedback.conflict', message: 'stale' }
        }
        return { ok: true, item: { ...ITEM, status: draft.status ?? 'resolved', adminReply: draft.adminReply ?? '', revision: 4 } }
      },
      archiveFeedback: async () => {
        archived = true
        return { ok: true, item: { ...ITEM, status: 'archived', revision: 5 } }
      },
      deleteFeedback: async () => {
        deleted = true
        return { ok: true }
      },
    }

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = _createRoot(host as unknown as HTMLDivElement)
    await _act(async () => {
      root.render(_createElement(FeedbacksPanel, { ports }))
    })
    await _act(async () => undefined)

    const row = host.querySelector('tbody tr') as unknown as HTMLElement
    await _act(async () => {
      row.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
    await _act(async () => undefined)

    const dialog = win.document.querySelector('[role="dialog"]') as unknown as HTMLElement
    expect(dialog.textContent).toContain('点击导出提示 500')

    const textarea = dialog.querySelector('textarea') as HTMLTextAreaElement
    const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
    await _act(async () => {
      setter.call(textarea, '已修复')
      textarea.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
    })

    const saveBtn = Array.from(dialog.querySelectorAll('button')).find(
      (b) => b.textContent?.trim() === zh['admin.common.save'],
    ) as HTMLButtonElement
    await _act(async () => {
      saveBtn.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
    await _act(async () => undefined)
    expect(dialog.textContent).toContain(zh['admin.feedbacks.notice.conflict'])

    await _act(async () => {
      saveBtn.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
    await _act(async () => undefined)
    expect(updateCalls).toEqual([
      { id: 'fb-1', draft: { status: 'open', adminReply: '已修复' }, expectedRevision: 3 },
      { id: 'fb-1', draft: { status: 'open', adminReply: '已修复' }, expectedRevision: 3 },
    ])
    expect(dialog.textContent).toContain(zh['admin.feedbacks.notice.saved'])
    expect(archived).toBe(false)
    expect(deleted).toBe(false)

    await _act(async () => {
      root.unmount()
    })
    host.remove()
  })
})
