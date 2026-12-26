import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { AccountFeedbackDraft } from '../../model/types'
import type { AccountPorts } from '../../model/ports'
import type { AccountData } from '../../hooks/use-account-data'

/**
 * 反馈面板挂载回归：附件上传入口已接通——按钮可用、文件选择器只接受图片 / 视频；
 * 上传成功后资源 id 进入提交草稿，非法类型在面板先拦一道。不接真实后端。
 */

const win = new Window({ url: 'http://localhost:5274/account?section=feedbacks' })
const scope = globalThis as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.Node = win.Node
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.DocumentFragment = win.DocumentFragment
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

interface RenderedPane {
  host: Element
  submitted: () => AccountFeedbackDraft | null
  pickFile: (file: File) => Promise<void>
}

async function renderPane(): Promise<RenderedPane> {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { FeedbacksPane } = await import('./feedbacks-pane')
  const { createUnavailableAccountPorts } = await import('../../api/unavailable')
  const { UNAVAILABLE_FEATURE_FLAGS } = await import('../../model/types')

  let submitted: AccountFeedbackDraft | null = null
  const base = createUnavailableAccountPorts()
  const ports: AccountPorts = {
    ...base,
    getFeedbacks: async () => [],
    uploadFeedbackAttachment: async () => ({ ok: true, resourceId: 'res-7' }),
    submitFeedback: async (draft) => {
      submitted = draft
      return { ok: true }
    },
  }

  const data: AccountData = {
    status: 'ready',
    flags: UNAVAILABLE_FEATURE_FLAGS,
    profile: null,
    preferences: null,
    models: [],
    prompts: [],
    memory: [],
    feedbacks: [],
    wallet: null,
    walletEntries: [],
    storageUsage: null,
    storageGrants: [],
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as Parameters<typeof createRoot>[0])
  await act(async () => {
    root.render(createElement(FeedbacksPane, { ports, data }))
  })

  const pickFile = async (file: File) => {
    await act(async () => {
      const input = host.querySelector('input[type="file"]') as unknown as HTMLInputElement
      Object.defineProperty(input, 'files', { value: { 0: file, length: 1 }, configurable: true })
      input.dispatchEvent(new win.Event('change', { bubbles: true }) as unknown as Event)
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
  }

  return { host: host as unknown as Element, submitted: () => submitted, pickFile }
}

describe('反馈面板附件入口', () => {
  test('上传按钮可用，文件选择器只接受图片 / 视频', async () => {
    const { initI18n, changeLocale } = await import('@/i18n')
    await initI18n()
    await changeLocale('zh-CN')
    const zh = (await import('../../messages/zh-CN')).default

    const { host } = await renderPane()
    const input = host.querySelector('input[type="file"]') as unknown as HTMLInputElement
    expect(input).not.toBeNull()
    expect(input.accept).toContain('image/*')
    expect(input.accept).toContain('video/*')

    const buttons = [...host.querySelectorAll('button')]
    const upload = buttons.find((b) => b.textContent === zh['account.feedback.form.uploadAttachment'])
    expect(upload).not.toBeUndefined()
    expect(upload?.disabled).toBe(false)
  })

  test('图片上传成功后资源 id 进入提交草稿', async () => {
    const { initI18n, changeLocale } = await import('@/i18n')
    await initI18n()
    await changeLocale('zh-CN')

    const { host, submitted, pickFile } = await renderPane()
    await pickFile(new File([new Uint8Array([1])], 'shot.png', { type: 'image/png' }))

    expect(host.textContent).toContain('res-7')

    const title = host.querySelector('#feedback-title') as unknown as HTMLInputElement
    const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')?.set
    setter?.call(title, '导出失败')
    title.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)

    const react = await import('react')
    const submit = [...host.querySelectorAll('button')].find((b) =>
      b.textContent?.includes('提交反馈'),
    )
    await react.act(async () => {
      submit?.click()
    })
    expect(submitted()).toMatchObject({ title: '导出失败', attachmentIds: ['res-7'] })
  })

  test('非图片 / 视频附件在面板先拦一道，不产生资源 id', async () => {
    const { initI18n, changeLocale } = await import('@/i18n')
    await initI18n()
    await changeLocale('zh-CN')
    const zh = (await import('../../messages/zh-CN')).default

    const { host, pickFile } = await renderPane()
    await pickFile(new File(['note'], 'note.txt', { type: 'text/plain' }))

    expect(host.textContent).toContain(zh['account.feedback.form.attachmentTypeInvalid'])
    expect(host.textContent).not.toContain('res-7')
  })
})
