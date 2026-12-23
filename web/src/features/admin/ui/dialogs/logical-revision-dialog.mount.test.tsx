import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { ProtocolCapabilitySpecDTO } from '@/capabilities/protocol'

/**
 * 逻辑模型发布弹窗挂载回归：能力编辑器接线。
 * - 有 capabilitySpec（渠道 capabilities 声明）时渲染由声明派生的控件，不出现降级 Textarea；
 * - 无声明时保留 Textarea，用户仍能编辑未声明协议的 spec。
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
  unobserve() {}
  disconnect() {}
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
let LogicalRevisionDialog: typeof import('./logical-revision-dialog')['LogicalRevisionDialog']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ LogicalRevisionDialog } = await import('./logical-revision-dialog'))
})

const SPEC: ProtocolCapabilitySpecDTO = {
  quality: { control: 'select', kind: 'quality', values: ['high', 'low'] },
  maxOutputs: { control: 'number', kind: 'count', min: 1, max: 4 },
}

async function mount(capabilitySpec?: ProtocolCapabilitySpecDTO) {
  const submits: Array<{ capabilitySpecJson: string; defaultOptionsJson: string }> = []
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const render = async () => {
    const element: ReactElement = _createElement(LogicalRevisionDialog, {
      open: true,
      modelId: 'lm-1',
      code: 'GPT X',
      capabilitySpec,
      submitting: false,
      onSubmit: (input) => submits.push(input),
      onCancel: () => undefined,
    })
    await _act(async () => {
      root.render(element)
    })
    await _act(async () => undefined)
  }
  await render()

  return {
    submits,
    fallbackTextarea: () =>
      win.document.querySelector('#logical-revision-spec') as unknown as HTMLTextAreaElement | null,
    dialogText: () => win.document.querySelector('[role="dialog"]')?.textContent ?? '',
    comboboxCount: () =>
      Array.from(win.document.querySelectorAll('[role="dialog"] [role="combobox"]')).length,
    numberInputCount: () =>
      Array.from(win.document.querySelectorAll('[role="dialog"] input[inputmode="decimal"]')).length,
    cleanup: async () => {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

describe('LogicalRevisionDialog：能力编辑器接线', () => {
  test('有 capabilitySpec 时渲染声明派生的控件，不出现降级 Textarea', async () => {
    const view = await mount(SPEC)
    try {
      expect(view.fallbackTextarea()).toBeNull()
      expect(view.dialogText()).toContain('画质')
      expect(view.comboboxCount()).toBe(1)
      expect(view.numberInputCount()).toBe(1)
    } finally {
      await view.cleanup()
    }
  })

  test('无 capabilitySpec 时保留 Textarea，用户仍能编辑未声明协议的 spec', async () => {
    const view = await mount(undefined)
    try {
      expect(view.fallbackTextarea()).not.toBeNull()
      expect(view.comboboxCount()).toBe(0)
    } finally {
      await view.cleanup()
    }
  })
})
