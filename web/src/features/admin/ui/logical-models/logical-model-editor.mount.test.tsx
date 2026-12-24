import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import { newLogicalModelDraft } from '../../model/logical-model-form'

/**
 * 逻辑模型编辑器挂载回归：
 * - 基本 / 供应线路 / 能力与参数 / 定价四个页签切换渲染；
 * - 能力与参数页签渲染切片二能力范围编辑器与默认参数编辑器（scope / default options 关键字段出现）；
 * - 不接真实后端，保存回调由注入 fake 覆盖。
 */

const win = new Window({ url: 'http://localhost:5274/admin/logical-models' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLFormElement = win.HTMLFormElement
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
let LogicalModelEditor: typeof import('./logical-model-editor')['LogicalModelEditor']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ LogicalModelEditor } = await import('./logical-model-editor'))
})

interface Mounted {
  host: HTMLDivElement
  root: { unmount: () => void }
  dialog: () => HTMLElement | null
  tabButton: (label: string) => HTMLButtonElement | undefined
}

async function mount() {
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const element: ReactElement = _createElement(LogicalModelEditor, {
    id: null,
    initial: newLogicalModelDraft(),
    channelModels: [],
    busy: false,
    onClose: () => undefined,
    onSubmit: async () => ({
      ok: false,
      kind: 'unavailable',
      message: '',
      completed: [],
      failedStep: '',
      modelId: '',
    }),
  })
  await _act(async () => {
    root.render(element)
  })
  await _act(async () => {
    for (let i = 0; i < 6; i += 1) await Promise.resolve()
  })
  const dialog = () => win.document.querySelector('[role="dialog"]') as HTMLElement | null
  const tabButton = (label: string) =>
    Array.from(dialog()?.querySelectorAll('button') ?? []).find((button) =>
      button.textContent?.includes(label),
    ) as HTMLButtonElement | undefined
  return { host, root, dialog, tabButton }
}

async function click(target: HTMLElement) {
  await _act(async () => {
    target.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
  })
  await _act(async () => {
    for (let i = 0; i < 6; i += 1) await Promise.resolve()
  })
}

describe('LogicalModelEditor 挂载', () => {
  test('四个页签渲染；切到能力与参数页出现范围编辑器与默认参数编辑器', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const view = await mount()
    try {
      const dialog = view.dialog()
      expect(dialog?.textContent).toContain(zh['admin.logicalModel.tabs.basic'])
      expect(dialog?.textContent).toContain(zh['admin.logicalModel.tabs.routes'])
      expect(dialog?.textContent).toContain(zh['admin.logicalModel.tabs.capability'])
      expect(dialog?.textContent).toContain(zh['admin.logicalModel.tabs.pricing'])

      await click(view.tabButton(zh['admin.logicalModel.tabs.capability'])!)
      const body = view.dialog()?.textContent ?? ''
      // 无渠道模型来源时，范围编辑器与默认参数编辑器各自落地空态提示，确认两块组件已挂载。
      expect(body).toContain(zh['admin.logicalModel.scope.noSource'])
      expect(body).toContain(zh['admin.logicalModel.defaultOptions.empty'])
    } finally {
      await _act(async () => view.root.unmount())
      view.host.remove()
    }
  })
})
