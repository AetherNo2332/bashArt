import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminListPage, AdminPaymentProductQuery, AdminRow } from '../../model/types'
import type { AdminPorts, AdminWriteResult } from '../../model/ports'

/**
 * 支付商品目录面板挂载回归：
 * - 读轴按 page / pageSize 调用 listPaymentProducts，列取 name / kind / price / stock / status；
 * - 翻页重新取数并展示真实总数分页摘要；
 * - 行内「编辑」回填草稿，行内「上下架」调用写轴并按当前状态取反后重拉列表；
 * - 读轴未接通（null）或抛错时展示不可用提示，不伪造目录。
 * 不接真实后端；端口以注入 fake 覆盖。
 */

const win = new Window({ url: 'http://localhost:5274/admin/payment-products' })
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
let DeviceProvider: typeof import('@/shared/device/device-context')['DeviceProvider']
let createFakeDevicePorts: typeof import('@/foundation/device')['createFakeDevicePorts']
let createUnavailableAdminPorts: typeof import('../../api/unavailable-ports')['createUnavailableAdminPorts']
let PaymentProductsPane: typeof import('./payment-channels-pane')['PaymentProductsPane']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ DeviceProvider } = await import('@/shared/device/device-context'))
  ;({ createFakeDevicePorts } = await import('@/foundation/device'))
  ;({ createUnavailableAdminPorts } = await import('../../api/unavailable-ports'))
  ;({ PaymentProductsPane } = await import('./payment-channels-pane'))
})

const CREDITS_ROW: AdminRow = {
  id: 'credits-100',
  name: '100 积分',
  kind: 'credits',
  price: '1000 CNY',
  priceCents: 1000,
  currency: 'CNY',
  stock: 100,
  microcredits: 100000000,
  storageBytes: 0,
  storageDays: 0,
  perUserLimit: 0,
  active: true,
  status: 'active',
}

const STORAGE_ROW: AdminRow = {
  ...CREDITS_ROW,
  id: 'storage-10g',
  name: '10GB 存储',
  kind: 'storage',
  price: '500 CNY',
  priceCents: 500,
  stock: 0,
  storageBytes: 10 * 1024 ** 3,
  storageDays: 30,
  perUserLimit: 1,
  active: false,
  status: 'disabled',
}

interface FakeState {
  listCalls: Array<AdminPaymentProductQuery | undefined>
  listPages: AdminListPage<AdminRow> | null
  listShouldReject: boolean
  createCalls: unknown[]
  updateCalls: unknown[]
  activateCalls: Array<[string, boolean]>
  writeResult: AdminWriteResult
}

const OK_WRITE: AdminWriteResult = { ok: true, key: 'credits-100', revision: null }

async function mount(fake: Partial<FakeState> = {}) {
  const device = createFakeDevicePorts()
  const state: FakeState = {
    listCalls: [],
    listPages: { rows: [CREDITS_ROW, STORAGE_ROW], total: 45, page: 1 },
    listShouldReject: false,
    createCalls: [],
    updateCalls: [],
    activateCalls: [],
    writeResult: OK_WRITE,
    ...fake,
  }
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    listPaymentProducts: async (query?: AdminPaymentProductQuery) => {
      state.listCalls.push(query)
      if (state.listShouldReject) throw new Error('payment.unavailable')
      return state.listPages
    },
    createPaymentProduct: async (product) => {
      state.createCalls.push(product)
      return state.writeResult
    },
    updatePaymentProduct: async (id, product) => {
      state.updateCalls.push([id, product])
      return state.writeResult
    },
    activatePaymentProduct: async (id, active) => {
      state.activateCalls.push([id, active])
      return state.writeResult
    },
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const pane: ReactElement = _createElement(PaymentProductsPane, { ports })
  await _act(async () => {
    root.render(_createElement(DeviceProvider, { ports: device }, pane))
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
  const buttonByText = (text: string) =>
    Array.from(win.document.querySelectorAll('button')).find((button) =>
      button.textContent?.includes(text),
    ) as HTMLButtonElement | undefined
  const tableButtons = (text: string) =>
    Array.from(win.document.querySelectorAll('table button')).filter((button) =>
      button.textContent?.includes(text),
    ) as unknown as HTMLButtonElement[]
  const inputValue = (id: string) =>
    (win.document.querySelector(`#${id}`) as HTMLInputElement | null)?.value

  return {
    state,
    click,
    buttonByText,
    tableButtons,
    inputValue,
    cleanup: async () => {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

async function loadMessages() {
  return (await import('../../messages/zh-CN')).default
}

describe('PaymentProductsPane 商品目录', () => {
  test('按 page/pageSize 读商品目录并按列渲染价格 / 库存 / 状态', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      expect(view.state.listCalls).toEqual([{ page: 1, pageSize: 20 }])
      const text = win.document.body.textContent ?? ''
      expect(text).toContain(zh['admin.column.price'])
      expect(text).toContain(zh['admin.column.stock'])
      expect(text).toContain('100 积分')
      expect(text).toContain('1000 CNY')
      expect(text).toContain('10GB 存储')
      expect(text).toContain('disabled')
      // 后端无时间字段：页面不得出现时间列表头。
      expect(text).not.toContain(zh['admin.column.time'])
      expect(text).not.toContain(zh['admin.gap.B-06'])
    } finally {
      await view.cleanup()
    }
  })

  test('翻页按真实总数重新取数并展示分页摘要', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      expect(win.document.body.textContent).toContain(
        zh['admin.pagination.summary']
          .replace('{page}', '1')
          .replace('{pages}', '3')
          .replace('{total}', '45'),
      )

      await view.click(view.buttonByText(zh['admin.pagination.next'])!)
      expect(view.state.listCalls).toEqual([
        { page: 1, pageSize: 20 },
        { page: 2, pageSize: 20 },
      ])
      expect(win.document.body.textContent).toContain(
        zh['admin.pagination.summary']
          .replace('{page}', '2')
          .replace('{pages}', '3')
          .replace('{total}', '45'),
      )
    } finally {
      await view.cleanup()
    }
  })

  test('行内编辑回填草稿，行内上下架按当前状态取反并重拉列表', async () => {
    const zh = await loadMessages()
    const view = await mount()
    try {
      const [editButton] = view.tableButtons(zh['admin.common.edit'])
      expect(editButton).toBeDefined()
      await view.click(editButton!)
      expect(view.inputValue('payment-product-id')).toBe('credits-100')
      expect(view.inputValue('payment-product-name')).toBe('100 积分')

      const [activateButton] = view.tableButtons(zh['admin.action.activate'])
      expect(activateButton).toBeDefined()
      await view.click(activateButton!)
      expect(view.state.activateCalls).toEqual([['credits-100', false]])
      expect(view.state.listCalls).toHaveLength(2)
      expect(win.document.body.textContent).toContain(zh['admin.dialog.paymentProduct.activated'])
    } finally {
      await view.cleanup()
    }
  })

  test('写轴失败如实展示失败回执，不刷新列表也不伪造成功', async () => {
    const zh = await loadMessages()
    const view = await mount({
      writeResult: { ok: false, kind: 'forbidden', message: 'payment.forbidden' },
    })
    try {
      const [activateButton] = view.tableButtons(zh['admin.action.activate'])
      await view.click(activateButton!)
      expect(view.state.activateCalls).toEqual([['credits-100', false]])
      expect(view.state.listCalls).toHaveLength(1)
      const text = win.document.body.textContent ?? ''
      expect(text).toContain(zh['admin.dialog.paymentProduct.failed'].replace('{detail}', 'payment.forbidden'))
      expect(text).not.toContain(zh['admin.dialog.paymentProduct.activated'])
    } finally {
      await view.cleanup()
    }
  })

  test('读轴未接通（null）或抛错时展示不可用提示，不伪造目录', async () => {
    const zh = await loadMessages()
    const unavailable = await mount({ listPages: null })
    try {
      const text = win.document.body.textContent ?? ''
      expect(text).toContain(zh['admin.dialog.paymentChannel.unavailable'])
      expect(text).toContain(zh['admin.common.emptyTitle'])
      expect(text).not.toContain('100 积分')
    } finally {
      await unavailable.cleanup()
    }

    const failing = await mount({ listShouldReject: true })
    try {
      const text = win.document.body.textContent ?? ''
      expect(text).toContain(zh['admin.dialog.paymentChannel.unavailable'])
      expect(text).not.toContain('100 积分')
    } finally {
      await failing.cleanup()
    }
  })
})
