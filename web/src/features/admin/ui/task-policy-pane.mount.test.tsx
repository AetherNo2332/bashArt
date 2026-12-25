import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts, AdminWriteResult } from '../model/ports'
import type { AdminTaskPolicy, AdminTaskPolicySnapshot } from '../model/types'

/**
 * 任务运行策略管理面挂载回归：
 * - StrictMode 挂载下读轴仍能落地（存活标记复位）；
 * - 保存携带当前 revision 做 CAS，成功后重读基线；
 * - 409 冲突如实展示冲突 Notice，不伪造成功也不重读；
 * - 恢复默认必须经二次确认才调用端口；
 * - 越界草稿前端拦截，字段错误与输入框建立 aria 关联。
 * 不接真实后端；端口以注入 fake 覆盖。
 */

const win = new Window({ url: 'http://localhost:5274/admin/settings/task-policy' })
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
let _StrictMode: typeof import('react')['StrictMode']
let _createRoot: typeof import('react-dom/client')['createRoot']
let DeviceProvider: typeof import('@/shared/device/device-context')['DeviceProvider']
let createFakeDevicePorts: typeof import('@/foundation/device')['createFakeDevicePorts']
let createUnavailableAdminPorts: typeof import('../api/unavailable-ports')['createUnavailableAdminPorts']
let TaskPolicyPane: typeof import('./task-policy-pane')['TaskPolicyPane']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  _StrictMode = react.StrictMode
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../api/unavailable-ports'))
  ;({ TaskPolicyPane } = await import('./task-policy-pane'))
})

const POLICY: AdminTaskPolicy = {
  workerConcurrency: 8,
  activeTaskLimit: 5,
  imageTimeoutMinutes: 8,
  textTimeoutMinutes: 8,
  audioTimeoutMinutes: 8,
  videoTimeoutMinutes: 60,
  defaultTimeoutMinutes: 10,
}

interface FakeState {
  getCalls: number
  saveCalls: Array<[AdminTaskPolicy, number]>
  resetCalls: number[]
  snapshot: AdminTaskPolicySnapshot
  saveResult: AdminWriteResult
  resetResult: AdminWriteResult
  getShouldReject: boolean
}

async function mount(fake: Partial<FakeState> = {}, strict = false) {
  const device = createFakeDevicePorts()
  const state: FakeState = {
    getCalls: 0,
    saveCalls: [],
    resetCalls: [],
    snapshot: { policy: POLICY, revision: 4 },
    saveResult: { ok: true, key: 'policy', revision: 5 },
    resetResult: { ok: true, key: 'policy', revision: 6 },
    getShouldReject: false,
    ...fake,
  }
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    getTaskPolicy: async () => {
      state.getCalls += 1
      if (state.getShouldReject) throw new Error('task.unavailable')
      return state.snapshot
    },
    saveTaskPolicy: async (policy: AdminTaskPolicy, expectedRevision: number) => {
      state.saveCalls.push([policy, expectedRevision])
      return state.saveResult
    },
    resetTaskPolicy: async (expectedRevision: number) => {
      state.resetCalls.push(expectedRevision)
      return state.resetResult
    },
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const pane: ReactElement = _createElement(TaskPolicyPane, { ports })
  await _act(async () => {
    root.render(
      _createElement(
        DeviceProvider,
        { ports: device },
        strict ? _createElement(_StrictMode, null, pane) : pane,
      ),
    )
  })
  const flush = async () => {
    await _act(async () => {
      for (let i = 0; i < 8; i += 1) await Promise.resolve()
    })
  }
  await flush()

  const click = async (target: unknown) => {
    await _act(async () => {
      ;(target as HTMLElement).dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
    await flush()
  }
  const setInputValue = async (input: HTMLInputElement, value: string) => {
    const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')!.set!
    await _act(async () => {
      setter.call(input, value)
      input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
    })
  }
  const buttonByText = (text: string) =>
    Array.from(win.document.querySelectorAll('button')).find((button) =>
      button.textContent?.includes(text),
    ) as HTMLButtonElement | undefined
  const dialog = () => win.document.querySelector('[role="dialog"]') as HTMLElement | null

  return {
    state,
    click,
    setInputValue,
    buttonByText,
    dialog,
    workerInput: () => win.document.querySelector('#tp-workerConcurrency') as HTMLInputElement | null,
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

describe('TaskPolicyPane 交互', () => {
  test('StrictMode 挂载下读轴落地，渲染策略快照与修订号', async () => {
    const zh = await loadMessages()
    const view = await mount({}, true)
    try {
      const text = win.document.body.textContent ?? ''
      expect(text).toContain(zh['admin.taskPolicy.revision'].replace('{revision}', '4'))
      expect(text).toContain(zh['admin.taskPolicy.section.scalars'])
      expect(text).toContain(zh['admin.taskPolicy.field.workerConcurrency'])
      expect(text).toContain(zh['admin.taskPolicy.field.videoTimeoutMinutes'])
      expect(view.workerInput()?.value).toBe('8')
      expect(view.state.getCalls).toBeGreaterThanOrEqual(1)
    } finally {
      await view.cleanup()
    }
  })

  test('修改后保存携带当前 revision 做 CAS，成功后重读基线并展示成功回执', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      const initialSave = view.buttonByText(zh['admin.taskPolicy.save'])!
      expect(initialSave.disabled).toBe(true)

      await view.setInputValue(view.workerInput()!, '12')
      const enabledSave = view.buttonByText(zh['admin.taskPolicy.save'])!
      expect(enabledSave.disabled).toBe(false)

      // 更新后续读基线为新修订，验证保存成功后重读
      view.state.snapshot = { policy: { ...POLICY, workerConcurrency: 12 }, revision: 5 }
      await view.click(enabledSave)

      expect(view.state.saveCalls).toHaveLength(1)
      const [policy, expectedRevision] = view.state.saveCalls[0]!
      expect(expectedRevision).toBe(4)
      expect(policy).toEqual({ ...POLICY, workerConcurrency: 12 })
      expect(win.document.body.textContent).toContain(zh['admin.taskPolicy.notice.saveSuccess'])
      expect(view.state.getCalls).toBeGreaterThanOrEqual(2)
      expect(win.document.body.textContent).toContain(
        zh['admin.taskPolicy.revision'].replace('{revision}', '5'),
      )
    } finally {
      await view.cleanup()
    }
  })

  test('保存返回 409 冲突时展示冲突 Notice 并附后端原因，不伪造成功也不重读', async () => {
    const zh = await loadMessages()
    const view = await mount({
      saveResult: { ok: false, kind: 'conflict', message: 'task.revision_conflict' },
    })
    try {
      await view.setInputValue(view.workerInput()!, '12')
      await view.click(view.buttonByText(zh['admin.taskPolicy.save'])!)

      expect(view.state.saveCalls).toHaveLength(1)
      expect(view.state.saveCalls[0]?.[1]).toBe(4)
      const text = win.document.body.textContent ?? ''
      expect(text).toContain(zh['admin.taskPolicy.notice.conflict'])
      expect(text).toContain('task.revision_conflict')
      expect(text).not.toContain(zh['admin.taskPolicy.notice.saveSuccess'])
      const conflictNotice = Array.from(win.document.querySelectorAll('[role="status"]')).find((node) =>
        node.textContent?.includes(zh['admin.taskPolicy.notice.conflict']),
      )
      expect(conflictNotice?.className).toContain('text-warning')
      expect(view.state.getCalls).toBe(1)
    } finally {
      await view.cleanup()
    }
  })

  test('恢复默认需二次确认：打开对话框未调用端口，取消不调用，确认才携带 revision 调用', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      await view.click(view.buttonByText(zh['admin.taskPolicy.reset'])!)
      expect(view.state.resetCalls).toHaveLength(0)
      const dialog = view.dialog()
      expect(dialog).not.toBeNull()
      expect(dialog!.textContent).toContain(zh['admin.taskPolicy.resetTitle'])

      const cancel = Array.from(dialog!.querySelectorAll('button')).find((button) =>
        button.textContent?.includes(zh['admin.common.cancel']),
      ) as HTMLButtonElement | undefined
      expect(cancel).toBeDefined()
      await view.click(cancel!)
      expect(view.state.resetCalls).toHaveLength(0)
      expect(view.dialog()).toBeNull()

      await view.click(view.buttonByText(zh['admin.taskPolicy.reset'])!)
      const dialog2 = view.dialog()
      expect(dialog2).not.toBeNull()
      const confirm = Array.from(dialog2!.querySelectorAll('button')).find((button) =>
        button.textContent?.includes(zh['admin.taskPolicy.resetConfirm']),
      ) as HTMLButtonElement | undefined
      expect(confirm).toBeDefined()
      await view.click(confirm!)
      expect(view.state.resetCalls).toEqual([4])
      expect(win.document.body.textContent).toContain(zh['admin.taskPolicy.notice.resetSuccess'])
      expect(view.state.getCalls).toBeGreaterThanOrEqual(2)
    } finally {
      await view.cleanup()
    }
  })

  test('越界草稿（视频超时低于 5 分钟）前端拦截并建立 aria 错误关联，不调用保存端口', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      const videoInput = win.document.querySelector('#tp-videoTimeoutMinutes') as unknown as HTMLInputElement
      await view.setInputValue(videoInput, '4')

      expect(win.document.body.textContent).toContain(zh['admin.taskPolicy.error.range'])
      expect(videoInput.getAttribute('aria-invalid')).toBe('true')
      expect(videoInput.getAttribute('aria-describedby')).toBe('tp-videoTimeoutMinutes-error')
      const errorNode = win.document.querySelector('#tp-videoTimeoutMinutes-error')
      expect(errorNode?.textContent).toContain(zh['admin.taskPolicy.error.range'])

      await view.click(view.buttonByText(zh['admin.taskPolicy.save'])!)
      expect(view.state.saveCalls).toHaveLength(0)
      expect(win.document.body.textContent).toContain(zh['admin.taskPolicy.notice.invalid'])
    } finally {
      await view.cleanup()
    }
  })
})
