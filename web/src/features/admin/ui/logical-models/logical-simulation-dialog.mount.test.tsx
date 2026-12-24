import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { LogicalSimulationIntent, LogicalSimulationResult } from '../../model/types'

/**
 * 线路模拟对话框挂载回归：
 * - 输入控件从规格 `spec.inputs` 声明派生（数量 / 上下限 / 默认 min），不渲染 options 输入；
 * - 越界 / 非整数意图禁用运行按钮并展示分类提示；合法意图点击运行后按 `{capability, operation, input}` 回传；
 * - 不接真实后端，端口经注入 fake 覆盖。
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
let LogicalSimulationDialog: typeof import('./logical-simulation-dialog')['LogicalSimulationDialog']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ LogicalSimulationDialog } = await import('./logical-simulation-dialog'))
})

const SPEC_JSON = JSON.stringify({
  version: 1,
  capability: 'image',
  operations: ['text_to_image'],
  inputs: { image: { min: 0, max: 2 } },
  options: {},
  resolutions: [],
})

function result(): LogicalSimulationResult {
  return {
    modelId: 'lm-1',
    capability: 'image',
    operation: 'text_to_image',
    productMatch: false,
    productMatchReasons: [],
    selectedRouteId: '',
    candidates: [],
    errorCategory: '',
  }
}

interface Mounted {
  host: HTMLDivElement
  root: { unmount: () => void }
  simulateCalls: LogicalSimulationIntent[]
  dialog: () => HTMLElement | null
  runButton: () => HTMLButtonElement | undefined
  input: () => HTMLInputElement | null
}

async function mount(initialIntentOverride?: LogicalSimulationIntent) {
  const simulateCalls: LogicalSimulationIntent[] = []
  const onSimulate = async (intent: LogicalSimulationIntent): Promise<LogicalSimulationResult> => {
    simulateCalls.push(intent)
    return result()
  }
  const initialIntent = initialIntentOverride ?? { capability: 'image', operation: 'text_to_image', input: { image: 1 } }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const element: ReactElement = _createElement(LogicalSimulationDialog, {
    modelId: 'lm-1',
    initialIntent,
    specJson: SPEC_JSON,
    busy: false,
    onClose: () => undefined,
    onSimulate,
  })
  await _act(async () => {
    root.render(element)
  })
  await _act(async () => {
    for (let i = 0; i < 6; i += 1) await Promise.resolve()
  })
  const dialog = () => win.document.querySelector('[role="dialog"]') as HTMLElement | null
  const runButton = () =>
    Array.from(dialog()?.querySelectorAll('button') ?? []).find((button) =>
      button.textContent?.includes('运行模拟'),
    ) as HTMLButtonElement | undefined
  const input = () => dialog()?.querySelector('input[type="number"]') as HTMLInputElement | null
  return {
    host,
    root,
    simulateCalls,
    dialog,
    runButton,
    input,
  }
}

async function setInputValue(input: HTMLInputElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')!.set!
  await _act(async () => {
    setter.call(input, value)
    input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
  })
}

async function click(target: HTMLElement) {
  await _act(async () => {
    target.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
  })
  await _act(async () => {
    for (let i = 0; i < 6; i += 1) await Promise.resolve()
  })
}

describe('LogicalSimulationDialog 挂载', () => {
  test('从规格声明派生计数输入行：展示名称 / 上下限范围提示，默认取 min', async () => {
    const zh = (await import('../../messages/zh-CN')).default
    const view = await mount()
    try {
      const text = view.dialog()?.textContent ?? ''
      expect(text).toContain('image')
      expect(text).toContain(zh['admin.logicalModel.inputRange'].replace('{min}', '0').replace('{max}', '2'))
      expect(view.input()?.value).toBe('1')
      expect(view.runButton()?.disabled).toBe(false)
    } finally {
      await _act(async () => view.root.unmount())
      view.host.remove()
    }
  })

  test('越界输入禁用运行并展示分类提示，不调用 onSimulate', async () => {
    const view = await mount()
    try {
      await setInputValue(view.input()!, '3')
      expect(view.runButton()?.disabled).toBe(true)
      const zh = (await import('../../messages/zh-CN')).default
      expect(view.dialog()?.textContent).toContain(zh['admin.logicalModel.simulationInvalid'])
      expect(view.simulateCalls).toHaveLength(0)
    } finally {
      await _act(async () => view.root.unmount())
      view.host.remove()
    }
  })

  test('越界输入映射为本地化说明，不裸露 input.<name> 机器码', async () => {
    const view = await mount()
    try {
      await setInputValue(view.input()!, '3')
      const zh = (await import('../../messages/zh-CN')).default
      const text = view.dialog()?.textContent ?? ''
      expect(text).toContain(zh['admin.logicalModel.validation.invalidInput'].replace('{name}', zh['admin.logicalModel.label.input.image']))
      expect(text).not.toContain('input.image')
    } finally {
      await _act(async () => view.root.unmount())
      view.host.remove()
    }
  })

  test('非法生成方式映射为本地化说明，不裸露 operation 机器码', async () => {
    const view = await mount({ capability: 'image', operation: 'unknown_op', input: { image: 1 } })
    try {
      const zh = (await import('../../messages/zh-CN')).default
      const text = view.dialog()?.textContent ?? ''
      expect(text).toContain(zh['admin.logicalModel.validation.invalidOperation'])
      expect(text).not.toContain('operation:')
    } finally {
      await _act(async () => view.root.unmount())
      view.host.remove()
    }
  })

  test('非整数输入禁用运行，不调用 onSimulate', async () => {
    const view = await mount()
    try {
      await setInputValue(view.input()!, '1.5')
      expect(view.runButton()?.disabled).toBe(true)
      expect(view.simulateCalls).toHaveLength(0)
    } finally {
      await _act(async () => view.root.unmount())
      view.host.remove()
    }
  })

  test('合法意图点击运行后按 {capability, operation, input} 回传', async () => {
    const view = await mount()
    try {
      await click(view.runButton()!)
      expect(view.simulateCalls).toEqual([
        { capability: 'image', operation: 'text_to_image', input: { image: 1 } },
      ])
    } finally {
      await _act(async () => view.root.unmount())
      view.host.remove()
    }
  })
})
