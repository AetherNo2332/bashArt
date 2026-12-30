import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { CapabilitySpec } from '../../model/capability-specs'
import { CapabilityScopeEditor } from './capability-scope-editor'

/**
 * 能力范围编辑器挂载回归：
 * - 布尔型 option 用 Select 单选（不用 chips）；枚举字符串 option 仍用 chips；
 * - operations / resolutions 仍保持 chips；
 * - Select 改选后写回单个 boolean。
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
// Radix 内部经 EventTarget.prototype 取原生监听；happy-dom 元素不在 bun EventTarget 原型链上，
// 把全局 EventTarget 对齐到 happy-dom，避免 Select 弹层 aria-hidden 注册监听时报 ERR_INVALID_THIS。
scope.EventTarget = win.EventTarget
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) => setTimeout(() => callback(Date.now()), 0)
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

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
})

const fullSpec = (): CapabilitySpec => ({
  version: 1,
  capability: 'image',
  operations: ['text_to_image'],
  inputs: {},
  options: {
    transparentBackground: { values: [false, true] },
    size: { values: ['1K', '2K'] },
  },
  resolutions: [{ name: 'square', width: 1024, height: 1024 }],
})

interface Mounted {
  host: unknown
  root: { unmount: () => void }
  calls: CapabilitySpec[]
}

async function mount(value: CapabilitySpec): Promise<Mounted> {
  const calls: CapabilitySpec[] = []
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const element: ReactElement = _createElement(CapabilityScopeEditor, {
    capability: 'image',
    sourceSpecs: [fullSpec()],
    value,
    onChange: (next) => calls.push(next),
  })
  await _act(async () => {
    root.render(element)
  })
  await _act(async () => {
    for (let i = 0; i < 6; i += 1) await Promise.resolve()
  })
  return { host, root, calls }
}

async function click(target: HTMLElement) {
  await _act(async () => {
    target.dispatchEvent(new win.MouseEvent('pointerdown', { bubbles: true, button: 0 }) as unknown as Event)
    target.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
  })
  await _act(async () => {
    for (let i = 0; i < 6; i += 1) await Promise.resolve()
  })
}

describe('CapabilityScopeEditor 挂载', () => {
  test('布尔 option 渲染 Select 单选；枚举 option / operations / resolutions 仍渲染 chips', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const value: CapabilitySpec = {
      ...fullSpec(),
      options: { transparentBackground: { values: [false] }, size: { values: ['1K'] } },
    }
    const view = await mount(value)
    try {
      // 布尔 option 唯一的 Select 触发器（未展开时 Radix Value 不解析已选标签，断言触发器存在即可）。
      const comboboxes = (view.host as HTMLElement).querySelectorAll('button[role="combobox"]')
      expect(comboboxes.length).toBe(1)

      // chips 仅出现在枚举 option / operations / resolutions。
      const chips = Array.from((view.host as HTMLElement).querySelectorAll('button[aria-pressed]'))
      const chipTexts = chips.map((chip) => chip.textContent?.trim())
      expect(chipTexts).toContain('1K')
      expect(chipTexts).toContain('2K')
      expect(chipTexts).toContain(zh['admin.logicalModel.operation.text_to_image'])
      expect(chipTexts.some((text) => text?.includes('square'))).toBe(true)
    } finally {
      await _act(async () => view.root.unmount())
      ;(view.host as HTMLElement).remove()
    }
  })

  test('Switch 打开布尔 option 时初始化为首个具体值（单个值写回路径）', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const value: CapabilitySpec = {
      ...fullSpec(),
      options: { size: { values: ['1K'] } },
    }
    const view = await mount(value)
    try {
      const switchButton = Array.from((view.host as HTMLElement).querySelectorAll('button')).find(
        (button) => button.getAttribute('aria-label') === zh['admin.logicalModel.label.option.transparentBackground'],
      )
      expect(switchButton).not.toBeUndefined()
      await click(switchButton!)
      const last = view.calls.at(-1)
      expect(last?.options?.transparentBackground?.values).toEqual([false])
    } finally {
      await _act(async () => view.root.unmount())
      ;(view.host as HTMLElement).remove()
    }
  })
})
