import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts } from '../../model/ports'
import type { AdminPromoterView, AffiliateSettingsView } from '../../model/types'
import type { UserPromoterState } from './use-user-promoter'

/**
 * 推广人详情区挂载回归：
 * - 端口真实数值原样展示，bps/100 换算为百分比；
 * - null / 抛错态显示明确空态，不造任何假数字；
 * - useUserPromoter 经 AdminPorts 取两条轴，userId 为 null 不发起请求。
 */

const win = new Window({ url: 'http://localhost:5274/admin/users' })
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
scope.MutationObserver = (win.MutationObserver ?? StubResizeObserver) as unknown as typeof MutationObserver

beforeAll(async () => {
  const { initI18n, changeLocale } = await import('@/i18n')
  await initI18n()
  await changeLocale('zh-CN')
})

let _act: typeof import('react')['act']
let _createElement: typeof import('react')['createElement']
let _createRoot: typeof import('react-dom/client')['createRoot']
let createUnavailableAdminPorts: typeof import('../../api/unavailable-ports')['createUnavailableAdminPorts']
let UserPromoterTab: typeof import('./user-promoter-tab')['UserPromoterTab']
let useUserPromoter: typeof import('./use-user-promoter')['useUserPromoter']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ createUnavailableAdminPorts } = await import('../../api/unavailable-ports'))
  ;({ UserPromoterTab } = await import('./user-promoter-tab'))
  ;({ useUserPromoter } = await import('./use-user-promoter'))
})

const PROMOTER: AdminPromoterView = {
  code: 'PROMO-42',
  rateBps: 1250,
  enabled: true,
  mode: 'assigned',
  referredCount: 7,
  paidInviteeCount: 3,
  commissionCount: 5,
  totalCommissionMicrocredits: 123456,
  rechargeAmountCents: 0,
}
const SETTINGS: AffiliateSettingsView = { enabled: true, mode: 'assigned', rateBps: 1250 }

async function mountElement(element: ReactElement) {
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  await _act(async () => {
    root.render(element)
  })
  await _act(async () => undefined)
  return {
    text: () => host.textContent ?? '',
    cleanup: async () => {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

const stateOf = (
  status: UserPromoterState['status'],
  promoter: AdminPromoterView | null,
  settings: AffiliateSettingsView | null,
): UserPromoterState => ({ status, promoter, settings })

describe('UserPromoterTab：端口数值原样展示', () => {
  test('.ready 展示推广码、bps/100 比例与四项统计，不伪造数字', async () => {
    const view = await mountElement(
      _createElement(UserPromoterTab, {
        state: stateOf('ready', PROMOTER, SETTINGS),
      }),
    )
    try {
      const text = view.text()
      expect(text).toContain('PROMO-42')
      expect(text).toContain('12.5%')
      expect(text).toContain('7')
      expect(text).toContain('3')
      expect(text).toContain('5')
      expect(text).toContain('123456')
      expect(text).toContain('assigned')
    } finally {
      await view.cleanup()
    }
  })

  test('null 空态只给明确提示，不展示任何统计数字', async () => {
    const view = await mountElement(
      _createElement(UserPromoterTab, {
        state: stateOf('unavailable', null, null),
      }),
    )
    try {
      const text = view.text()
      expect(text).toContain('暂无推广数据')
      expect(text).not.toContain('PROMO-42')
      expect(text).not.toContain('123456')
      expect(text).not.toContain('12.5%')
    } finally {
      await view.cleanup()
    }
  })

  test('失败态展示加载失败提示', async () => {
    const view = await mountElement(
      _createElement(UserPromoterTab, {
        state: stateOf('failed', null, null),
      }),
    )
    try {
      expect(view.text()).toContain('推广数据加载失败')
    } finally {
      await view.cleanup()
    }
  })
})

describe('useUserPromoter：按 userId 经注入端口取两条轴', () => {
  test('端口返回 null 落 unavailable，不发起第二次请求', async () => {
    const promoterCalls: string[] = []
    const settingsCalls: number[] = []
    const ports: AdminPorts = {
      ...createUnavailableAdminPorts(),
      getAdminPromoter: async (userId: string) => {
        promoterCalls.push(userId)
        return null
      },
      getAffiliateSettings: async () => {
        settingsCalls.push(1)
        return null
      },
    }
    const Probe = () => {
      const state = useUserPromoter(ports, 'u9')
      return _createElement('span', { 'data-status': state.status })
    }
    const view = await mountElement(_createElement(Probe))
    try {
      expect(view.text()).toBe('')
      expect(promoterCalls).toEqual(['u9'])
      expect(settingsCalls).toEqual([1])
      expect(win.document.querySelector('[data-status="unavailable"]')).not.toBeNull()
    } finally {
      await view.cleanup()
    }
  })

  test('userId 为 null 时不调用端口', async () => {
    let called = 0
    const ports: AdminPorts = {
      ...createUnavailableAdminPorts(),
      getAdminPromoter: async () => {
        called += 1
        return PROMOTER
      },
      getAffiliateSettings: async () => {
        called += 1
        return SETTINGS
      },
    }
    const Probe = () => {
      const state = useUserPromoter(ports, null)
      return _createElement('span', { 'data-status': state.status })
    }
    const view = await mountElement(_createElement(Probe))
    try {
      expect(called).toBe(0)
      expect(win.document.querySelector('[data-status="unavailable"]')).not.toBeNull()
    } finally {
      await view.cleanup()
    }
  })

  test('端口抛错落 failed，不泄漏上一次数据', async () => {
    const ports: AdminPorts = {
      ...createUnavailableAdminPorts(),
      getAdminPromoter: async () => {
        throw new Error('network down')
      },
      getAffiliateSettings: async () => SETTINGS,
    }
    const Probe = () => {
      const state = useUserPromoter(ports, 'u1')
      return _createElement('span', { 'data-status': state.status })
    }
    const view = await mountElement(_createElement(Probe))
    try {
      expect(win.document.querySelector('[data-status="failed"]')).not.toBeNull()
    } finally {
      await view.cleanup()
    }
  })
})
