import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts, AdminWriteResult } from '../../model/ports'
import type { AdminAffiliateBonusPolicySnapshot } from '../../model/types'

/**
 * 赠送策略管理面挂载回归：
 * - StrictMode 挂载下读轴仍能落地（存活标记复位）；
 * - 保存携带当前 revision 做 CAS，成功后重读基线；
 * - 409 冲突如实展示冲突 Notice，不伪造成功也不重读；
 * - 恢复默认必须经二次确认才调用端口；
 * - 非法草稿前端拦截，字段错误与输入框建立 aria 关联。
 * 不接真实后端；端口以注入 fake 覆盖。
 */

const win = new Window({ url: 'http://localhost:5274/admin/settings/affiliate-policy' })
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
let createUnavailableAdminPorts: typeof import('../../api/unavailable-ports')['createUnavailableAdminPorts']
let AffiliatePolicyPane: typeof import('./affiliate-policy-pane')['AffiliatePolicyPane']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  _StrictMode = react.StrictMode
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../../api/unavailable-ports'))
  ;({ AffiliatePolicyPane } = await import('./affiliate-policy-pane'))
})

const SNAPSHOT: AdminAffiliateBonusPolicySnapshot = {
  policy: { signupBonusMicrocredits: 2_500_000, checkinBonusMicrocredits: 0 },
  revision: 3,
}

interface FakeState {
  getCalls: number
  saveCalls: Array<[AdminAffiliateBonusPolicySnapshot['policy'], number]>
  resetCalls: number[]
  snapshot: AdminAffiliateBonusPolicySnapshot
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
    snapshot: SNAPSHOT,
    saveResult: { ok: true, key: 'affiliate-policy', revision: 4 },
    resetResult: { ok: true, key: 'affiliate-policy', revision: 5 },
    getShouldReject: false,
    ...fake,
  }
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    getAffiliateBonusPolicy: async () => {
      state.getCalls += 1
      if (state.getShouldReject) throw new Error('affiliate.policy.unavailable')
      return state.snapshot
    },
    saveAffiliateBonusPolicy: async (policy, expectedRevision) => {
      state.saveCalls.push([policy, expectedRevision])
      return state.saveResult
    },
    resetAffiliateBonusPolicy: async (expectedRevision) => {
      state.resetCalls.push(expectedRevision)
      return state.resetResult
    },
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const pane: ReactElement = _createElement(AffiliatePolicyPane, { ports })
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
  const allButtons = () => Array.from(win.document.querySelectorAll('button')) as unknown as HTMLButtonElement[]
  // 动作行顺序：保存 / 重置 / 重新加载；对话框顺序：取消 / 确认。
  const actionButton = (index: number) => allButtons()[index]
  const dialogButton = (index: number) => {
    const dialog = win.document.querySelector('[role="dialog"]') as HTMLElement | null
    return dialog ? (Array.from(dialog.querySelectorAll('button')) as unknown as HTMLButtonElement[])[index] : undefined
  }
  const dialog = () => win.document.querySelector('[role="dialog"]') as HTMLElement | null

  return {
    state,
    click,
    setInputValue,
    actionButton,
    dialogButton,
    dialog,
    signupInput: () =>
      win.document.querySelector('#aff-signup-bonus') as HTMLInputElement | null,
    checkinInput: () =>
      win.document.querySelector('#aff-checkin-bonus') as HTMLInputElement | null,
    cleanup: async () => {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

describe('AffiliatePolicyPane 交互', () => {
  test('StrictMode 挂载下读轴落地，渲染策略快照', async () => {
    const view = await mount({}, true)
    try {
      expect(view.signupInput()?.value).toBe('2.5')
      expect(view.checkinInput()?.value).toBe('')
      expect(view.state.getCalls).toBeGreaterThanOrEqual(1)
    } finally {
      await view.cleanup()
    }
  })

  test('修改后保存携带当前 revision 做 CAS，成功后重读基线', async () => {
    const view = await mount()
    try {
      const initialSave = view.actionButton(0)
      expect(initialSave?.disabled).toBe(true)

      await view.setInputValue(view.signupInput()!, '3')
      const enabledSave = view.actionButton(0)
      expect(enabledSave?.disabled).toBe(false)

      view.state.snapshot = {
        policy: { signupBonusMicrocredits: 3_000_000, checkinBonusMicrocredits: 0 },
        revision: 4,
      }
      await view.click(enabledSave!)

      expect(view.state.saveCalls).toHaveLength(1)
      const [policy, expectedRevision] = view.state.saveCalls[0]!
      expect(expectedRevision).toBe(3)
      expect(policy.signupBonusMicrocredits).toBe(3_000_000)
      expect(view.state.getCalls).toBeGreaterThanOrEqual(2)
    } finally {
      await view.cleanup()
    }
  })

  test('保存返回 409 冲突时展示冲突 Notice，不伪造成功也不重读', async () => {
    const view = await mount({
      saveResult: { ok: false, kind: 'conflict', message: 'affiliate.revision_conflict' },
    })
    try {
      await view.setInputValue(view.signupInput()!, '3')
      await view.click(view.actionButton(0)!)

      expect(view.state.saveCalls).toHaveLength(1)
      expect(view.state.saveCalls[0]?.[1]).toBe(3)
      const text = win.document.body.textContent ?? ''
      expect(text).toContain('affiliate.revision_conflict')
      expect(view.state.getCalls).toBe(1)
    } finally {
      await view.cleanup()
    }
  })

  test('恢复默认需二次确认：取消不调用，确认才携带 revision 调用', async () => {
    const view = await mount()
    try {
      await view.click(view.actionButton(1)!)
      expect(view.state.resetCalls).toHaveLength(0)
      expect(view.dialog()).not.toBeNull()

      await view.click(view.dialogButton(0)!)
      expect(view.state.resetCalls).toHaveLength(0)
      expect(view.dialog()).toBeNull()

      await view.click(view.actionButton(1)!)
      await view.click(view.dialogButton(1)!)
      expect(view.state.resetCalls).toEqual([3])
      expect(view.state.getCalls).toBeGreaterThanOrEqual(2)
    } finally {
      await view.cleanup()
    }
  })

  test('非法草稿前端拦截并建立 aria 错误关联，不调用保存端口', async () => {
    const view = await mount()
    try {
      await view.setInputValue(view.signupInput()!, 'abc')
      const input = view.signupInput()!
      expect(input.getAttribute('aria-invalid')).toBe('true')
      expect(input.getAttribute('aria-describedby')).toBe('aff-signup-bonus-error')
      const errorNode = win.document.querySelector('#aff-signup-bonus-error')
      expect(errorNode).not.toBeNull()

      await view.click(view.actionButton(0)!)
      expect(view.state.saveCalls).toHaveLength(0)
    } finally {
      await view.cleanup()
    }
  })
})
