import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { CapabilitySpec } from '../../model/capability-specs'

/**
 * 列表「创作端能力」摘要挂载回归：
 * - null / 空规格降级为「基础能力」，不伪造标签；
 * - operations、参考素材区间、枚举值域按规格派生为标签，已知名称取译文，未登记回退原始键名。
 */

const win = new Window({ url: 'http://localhost:5274/admin/logical-models' })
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
let CapabilitySummary: typeof import('./capability-summary')['CapabilitySummary']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ CapabilitySummary } = await import('./capability-summary'))
})

function spec(partial: Partial<CapabilitySpec>): CapabilitySpec {
  return { version: 1, capability: 'image', operations: [], inputs: {}, options: {}, resolutions: [], ...partial }
}

async function mount(value: CapabilitySpec | null, invalid = false) {
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const element: ReactElement = _createElement(CapabilitySummary, { spec: value, invalid })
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

describe('CapabilitySummary 创作端能力摘要', () => {
  test('null / 空规格降级为基础能力', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const empty = await mount(null)
    try {
      expect(empty.host.textContent).toContain(zh['admin.logicalModel.summary.basic'])
      expect(empty.host.querySelectorAll('span.inline-flex')).toHaveLength(0)
    } finally {
      await empty.cleanup()
    }

    const blank = await mount(spec({}))
    try {
      expect(blank.host.textContent).toContain(zh['admin.logicalModel.summary.basic'])
    } finally {
      await blank.cleanup()
    }
  })

  test('invalid 显式显示「规格不可用」，即使 spec=null 也不回退基础能力', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const view = await mount(null, true)
    try {
      expect(view.host.textContent).toContain(zh['admin.logicalModel.summary.invalid'])
      expect(view.host.textContent).not.toContain(zh['admin.logicalModel.summary.basic'])
      expect(view.host.querySelectorAll('span.inline-flex')).toHaveLength(0)
    } finally {
      await view.cleanup()
    }
  })

  test('按规格派生 operation、参考素材区间与枚举值域标签', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const view = await mount(spec({
      operations: ['text_to_image'],
      inputs: { image: { min: 1, max: 4 } },
      options: { size: { values: ['1:1', '16:9'] } },
    }))
    try {
      const text = view.host.textContent ?? ''
      expect(text).toContain(zh['admin.logicalModel.operation.text_to_image'])
      expect(text).toContain(zh['admin.logicalModel.label.input.image'])
      expect(text).toContain('1-4')
      expect(text).toContain(zh['admin.logicalModel.unit.image'])
      expect(text).toContain(zh['admin.logicalModel.label.option.size'])
      expect(text).toContain('1:1')
      expect(text).toContain('16:9')
      expect(view.host.querySelectorAll('span.inline-flex')).toHaveLength(3)
    } finally {
      await view.cleanup()
    }
  })

  test('未登记的操作 / 参数名回退原始键名，不抛错', async () => {
    const view = await mount(spec({ operations: ['custom_op'], options: { custom_option: { min: 1, max: 3 } } }))
    try {
      const text = view.host.textContent ?? ''
      expect(text).toContain('custom_op')
      expect(text).toContain('custom_option')
      expect(text).toContain('1-3')
    } finally {
      await view.cleanup()
    }
  })
})
