import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import { createUnavailableAccountPorts } from '../api/unavailable'
import type { AccountPorts } from '../model/ports'
import type { AccountFeedbackDraft, FeedbackItem } from '../model/types'
import { formatRecordTime } from '../model/format'
import zh from '../messages/zh-CN'
import en from '../messages/en-US'

const win = new Window({ url: 'http://localhost:5274/account?section=feedbacks' })
const scope = globalThis as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.DocumentFragment = win.DocumentFragment
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.PointerEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLTextAreaElement = win.HTMLTextAreaElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

const SAMPLE_ITEMS: FeedbackItem[] = [
  {
    id: 'fb-1',
    contact: '',
    attachmentIds: [],
    kind: 'bug',
    title: 'Export freezes on large canvas',
    content: 'Clicking export stalls at 90%.',
    status: 'processing',
    reply: 'Reproduced and working on a fix.',
    repliedAt: Date.parse('2026-12-22T10:30:00Z'),
    createdAt: Date.parse('2026-12-22T09:00:00Z'),
  },
  {
    id: 'fb-2',
    contact: '',
    attachmentIds: [],
    kind: 'feature',
    title: 'Batch rename nodes',
    content: 'Please allow renaming selected nodes together.',
    status: 'resolved',
    reply: '',
    repliedAt: 0,
    createdAt: Date.parse('2026-12-21T08:00:00Z'),
  },
]

function makePorts(overrides: {
  getFeedbacks?: AccountPorts['getFeedbacks']
  submitFeedback?: AccountPorts['submitFeedback']
}): AccountPorts {
  const base = createUnavailableAccountPorts()
  return {
    ...base,
    getFeedbacks: overrides.getFeedbacks ?? base.getFeedbacks,
    submitFeedback: overrides.submitFeedback ?? base.submitFeedback,
  }
}

function setFieldValue(el: HTMLInputElement | HTMLTextAreaElement, value: string) {
  const proto =
    el.tagName === 'TEXTAREA'
      ? win.HTMLTextAreaElement.prototype
      : win.HTMLInputElement.prototype
  const setter = Object.getOwnPropertyDescriptor(proto, 'value')?.set
  setter?.call(el, value)
  el.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
  el.dispatchEvent(new win.Event('change', { bubbles: true }) as unknown as Event)
}

beforeAll(async () => {
  const { initI18n, changeLocale } = await import('@/i18n')
  await initI18n()
  await changeLocale('zh-CN')
})

describe('FeedbacksPane 反馈提交与自助列表', () => {
  test('zh-CN 与 en-US 的 feedback key 与占位符集合严格一致', () => {
    const zhKeys = Object.keys(zh).filter((k) => k.startsWith('account.feedback.')).sort()
    const enKeys = Object.keys(en).filter((k) => k.startsWith('account.feedback.')).sort()
    expect(zhKeys).toEqual(enKeys)

    const placeholders = (text: string) =>
      [...text.matchAll(/\{([a-zA-Z0-9_]+)\}/g)].map((m) => m[1]).sort()
    for (const key of zhKeys as Array<keyof typeof zh>) {
      expect(placeholders(zh[key])).toEqual(placeholders(en[key]))
    }
  })

  test('加载态 → 列表渲染（含状态、管理员回复、创建时间）与状态筛选', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { SettingsPage } = await import('./settings-page')

    let resolveList!: (value: FeedbackItem[]) => void
    const ports = makePorts({
      getFeedbacks: () => new Promise<FeedbackItem[]>((resolve) => {
        resolveList = resolve
      }),
    })

    const host = win.document.createElement('div')
    win.document.body.innerHTML = ''
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    await act(async () => {
      root.render(
        createElement(
          MemoryRouter,
          { initialEntries: ['/account?section=feedbacks'] },
          createElement(SettingsPage, { ports }),
        ),
      )
    })

    expect(host.textContent).toContain(zh['account.feedback.loading'])

    await act(async () => {
      resolveList(SAMPLE_ITEMS)
    })

    expect(host.textContent).toContain('Export freezes on large canvas')
    expect(host.textContent).toContain(zh['account.feedback.status.processing'])
    expect(host.textContent).toContain(zh['account.feedback.reply'])
    expect(host.textContent).toContain('Reproduced and working on a fix.')
    expect(host.textContent).toContain(formatRecordTime(SAMPLE_ITEMS[0]!.createdAt))
    expect(host.textContent).toContain(zh['account.feedback.status.resolved'])

    const resolvedButton = [...host.querySelectorAll('button')].find(
      (btn) => btn.textContent?.trim() === zh['account.feedback.status.resolved'],
    )
    expect(resolvedButton).toBeDefined()

    await act(async () => {
      resolvedButton?.click()
    })

    expect(host.textContent).toContain('Batch rename nodes')
    expect(host.textContent).not.toContain('Export freezes on large canvas')

    await act(async () => {
      root.unmount()
    })
  })

  test('空态：接口返回空数组时展示空态而非错误', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { SettingsPage } = await import('./settings-page')

    const ports = makePorts({
      async getFeedbacks() {
        return []
      },
    })

    const host = win.document.createElement('div')
    win.document.body.innerHTML = ''
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    await act(async () => {
      root.render(
        createElement(
          MemoryRouter,
          { initialEntries: ['/account?section=feedbacks'] },
          createElement(SettingsPage, { ports }),
        ),
      )
    })

    expect(host.textContent).toContain(zh['account.feedback.empty'])
    expect(host.textContent).toContain(zh['account.feedback.emptyHint'])
    expect(host.textContent).not.toContain(zh['account.feedback.loadFailed'])

    await act(async () => {
      root.unmount()
    })
  })

  test('列表失败态与重试：不伪装成空态，重试成功后展示真实数据', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { SettingsPage } = await import('./settings-page')

    let attempt = 0
    const ports = makePorts({
      async getFeedbacks() {
        attempt += 1
        if (attempt === 1) {
          throw new Error('connection reset')
        }
        return [SAMPLE_ITEMS[0]!]
      },
    })

    const host = win.document.createElement('div')
    win.document.body.innerHTML = ''
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    await act(async () => {
      root.render(
        createElement(
          MemoryRouter,
          { initialEntries: ['/account?section=feedbacks'] },
          createElement(SettingsPage, { ports }),
        ),
      )
    })

    expect(host.textContent).toContain(zh['account.feedback.loadFailed'])
    expect(host.textContent).toContain('connection reset')
    expect(host.textContent).not.toContain(zh['account.feedback.empty'])

    const retryButton = [...host.querySelectorAll('button')].find(
      (btn) => btn.textContent?.trim() === zh['account.feedback.retry'],
    )
    expect(retryButton).toBeDefined()

    await act(async () => {
      retryButton?.click()
    })

    expect(host.textContent).toContain('Export freezes on large canvas')
    expect(attempt).toBe(2)

    await act(async () => {
      root.unmount()
    })
  })

  test('提交成功：空校验拦截、提交裁剪后清空表单并刷新列表', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { SettingsPage } = await import('./settings-page')

    const items: FeedbackItem[] = []
    const submitted: AccountFeedbackDraft[] = []

    const ports = makePorts({
      async getFeedbacks() {
        return [...items]
      },
      async submitFeedback(draft) {
        submitted.push(draft)
        const created: FeedbackItem = {
          id: 'fb-new',
          contact: '',
          attachmentIds: [],
          kind: draft.kind,
          title: draft.title,
          content: draft.content,
          status: 'pending',
          reply: '',
          repliedAt: 0,
          createdAt: Date.parse('2026-12-23T01:00:00Z'),
        }
        items.unshift(created)
        return { ok: true }
      },
    })

    const host = win.document.createElement('div')
    win.document.body.innerHTML = ''
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    await act(async () => {
      root.render(
        createElement(
          MemoryRouter,
          { initialEntries: ['/account?section=feedbacks'] },
          createElement(SettingsPage, { ports }),
        ),
      )
    })

    const form = host.querySelector('form') as unknown as HTMLFormElement
    expect(form).not.toBeNull()

    await act(async () => {
      form.dispatchEvent(new win.Event('submit', { bubbles: true, cancelable: true }) as unknown as Event)
    })
    expect(submitted.length).toBe(0)
    expect(host.textContent).toContain(zh['account.feedback.error.title.empty'])

    const titleInput = host.querySelector('#feedback-title') as unknown as HTMLInputElement
    const contentInput = host.querySelector(
      '#feedback-content',
    ) as unknown as HTMLTextAreaElement

    await act(async () => {
      setFieldValue(titleInput, '  Canvas zoom jitter  ')
      setFieldValue(contentInput, '  Happens on trackpad pinch.  ')
    })

    await act(async () => {
      form.dispatchEvent(new win.Event('submit', { bubbles: true, cancelable: true }) as unknown as Event)
    })

    expect(submitted).toEqual([
      {
        contact: '',
        attachmentIds: [],
        kind: 'bug',
        title: 'Canvas zoom jitter',
        content: 'Happens on trackpad pinch.',
      },
    ])
    expect(host.textContent).toContain(zh['account.feedback.submitSuccess'])
    expect(titleInput.value).toBe('')
    expect(contentInput.value).toBe('')
    expect(host.textContent).toContain('Canvas zoom jitter')
    expect(host.textContent).toContain('Happens on trackpad pinch.')

    await act(async () => {
      root.unmount()
    })
  })

  test('提交失败：不伪造成功、保留用户输入并展示后端错误', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { SettingsPage } = await import('./settings-page')

    const ports = makePorts({
      async getFeedbacks() {
        return []
      },
      async submitFeedback() {
        return { ok: false, kind: 'unavailable', message: 'feedback backend down' }
      },
    })

    const host = win.document.createElement('div')
    win.document.body.innerHTML = ''
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    await act(async () => {
      root.render(
        createElement(
          MemoryRouter,
          { initialEntries: ['/account?section=feedbacks'] },
          createElement(SettingsPage, { ports }),
        ),
      )
    })

    const titleInput = host.querySelector('#feedback-title') as unknown as HTMLInputElement
    const contentInput = host.querySelector(
      '#feedback-content',
    ) as unknown as HTMLTextAreaElement
    const form = host.querySelector('form') as unknown as HTMLFormElement

    await act(async () => {
      setFieldValue(titleInput, 'Billing discrepancy')
      setFieldValue(contentInput, 'Charged twice for order #42.')
    })

    await act(async () => {
      form.dispatchEvent(new win.Event('submit', { bubbles: true, cancelable: true }) as unknown as Event)
    })

    expect(host.textContent).toContain('feedback backend down')
    expect(host.textContent).not.toContain(zh['account.feedback.submitSuccess'])
    expect(titleInput.value).toBe('Billing discrepancy')
    expect(contentInput.value).toBe('Charged twice for order #42.')

    await act(async () => {
      root.unmount()
    })
  })
})
