import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts } from '../../model/ports'
import type { AdminRow, LogicalSimulationResult } from '../../model/types'

/**
 * 逻辑模型列表挂载回归：
 * - 列表摘要由行内 capabilitySpecJson 派生，不逐行读详情、不做缓存 / 降级；
 * - 有 active revision 但规格非法时显式「规格不可用」；
 * - 详情读取失败时点击编辑 / 模拟只落错误 Notice，不打开编辑器 / 模拟框；
 * - 规格无法派生模拟意图时显式 Notice；价格单元由行内单价直接展示。
 * 不接真实后端，端口经注入 fake 覆盖。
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
let createUnavailableAdminPorts: typeof import('../../api/unavailable-ports')['createUnavailableAdminPorts']
let LogicalModelsPane: typeof import('./logical-models-pane')['LogicalModelsPane']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ createUnavailableAdminPorts } = await import('../../api/unavailable-ports'))
  ;({ LogicalModelsPane } = await import('./logical-models-pane'))
})

const SPEC_JSON = JSON.stringify({
  version: 1,
  capability: 'image',
  operations: ['text_to_image'],
  inputs: { image: { min: 0, max: 2 } },
  options: {},
  resolutions: [],
})

const BAD_SPEC_JSON = '{bad json'

function detail(specJson: string = SPEC_JSON) {
  return {
    model: {
      id: 'lm-1',
      code: 'image-hero',
      name: 'Image Hero',
      icon: '',
      description: '',
      capability: 'image',
      enabled: true,
      sortOrder: 0,
      pricePolicy: 'channel',
      billingMode: 'fixed_request',
      unitPriceMicrocredits: 0,
      inputPriceMicrocredits: 0,
      outputPriceMicrocredits: 0,
      cachedPriceMicrocredits: 0,
      cacheWritePriceMicrocredits: 0,
      revisionSequence: 1,
      activeRevisionId: 'rev-1',
      updatedAt: '',
    },
    revision: { id: 'rev-1', version: 1, capabilitySpecJson: specJson, defaultOptionsJson: '{}' },
    routeAvailable: true,
    routeError: '',
    capabilitySourceError: '',
    routes: [
      {
        id: 'route-1',
        revisionId: 'rev-1',
        channelModelId: 'cm-1',
        channelId: 'ch-1',
        enabled: true,
        priority: 0,
        weight: 1,
        channelEnabled: true,
        channelModelEnabled: true,
        capabilityConflict: true,
        reason: 'intent_not_covered',
      },
    ],
    priceSkus: [],
  }
}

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

const ROWS: AdminRow[] = [
  {
    id: 'lm-1',
    name: 'Image Hero',
    code: 'image-hero',
    capability: 'image',
    status: 'enabled',
    icon: 'sparkles',
    description: '封面模型',
    sortOrder: 2,
    pricePolicy: 'channel',
    billingMode: 'fixed_request',
    unitPriceMicrocredits: 120,
    activeRevisionId: 'rev-1',
    capabilitySpecJson: SPEC_JSON,
    capabilitySourceError: 'channel_read_failed',
    routeError: '',
    routeViews: [{
      routeId: 'route-1',
      channelModelId: 'cm-1',
      channelId: 'ch-1',
      enabled: true,
      priority: 0,
      weight: 1,
      channelEnabled: true,
      channelModelEnabled: true,
      capabilityConflict: false,
      reason: '',
    }],
    revision: 1,
  },
  {
    id: 'lm-2',
    name: 'Broken Hero',
    code: 'broken-hero',
    capability: 'image',
    status: 'disabled',
    icon: '',
    description: '',
    sortOrder: 0,
    pricePolicy: 'channel',
    billingMode: 'fixed_request',
    unitPriceMicrocredits: 30,
    activeRevisionId: 'rev-2',
    capabilitySpecJson: BAD_SPEC_JSON,
    capabilitySourceError: '',
    routeError: '',
    routeViews: [],
    revision: 1,
  },
  {
    id: 'lm-3',
    name: 'No Revision',
    code: 'no-revision',
    capability: 'image',
    status: 'disabled',
    icon: '',
    description: '',
    sortOrder: 0,
    pricePolicy: '',
    billingMode: '',
    unitPriceMicrocredits: 0,
    activeRevisionId: '',
    capabilitySpecJson: '',
    capabilitySourceError: '',
    routeError: '',
    routeViews: [],
    revision: 0,
  },
  {
    id: 'lm-4',
    name: 'Bad Intent',
    code: 'bad-intent',
    capability: 'image',
    status: 'disabled',
    icon: '',
    description: '',
    sortOrder: 0,
    pricePolicy: 'channel',
    billingMode: 'fixed_request',
    unitPriceMicrocredits: 50,
    activeRevisionId: 'rev-4',
    capabilitySpecJson: BAD_SPEC_JSON,
    capabilitySourceError: '',
    routeError: '',
    routeViews: [],
    revision: 1,
  },
]

type DetailBehavior = 'ok' | 'throw' | 'null'

interface Mounted {
  host: HTMLDivElement
  root: { unmount: () => void }
  dialog: () => HTMLElement | null
  row: (name: string) => HTMLTableRowElement
  click: (row: HTMLTableRowElement, text: string) => Promise<void>
  detailCalls: string[]
}

async function mount(behaviors: Record<string, DetailBehavior> = {}) {
  const detailCalls: string[] = []
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    listModels: async () => ({ rows: [], total: 0, page: 1 }),
    listLogicalModels: async () => ({ rows: ROWS, total: 4, page: 1 }),
    getLogicalModelDetail: async (id: string) => {
      detailCalls.push(id)
      const mode = behaviors[id] ?? 'null'
      if (mode === 'throw') throw { kind: 'forbidden', status: 403, code: 'logicalmodel.forbidden', message: 'denied' }
      if (mode === 'ok') return detail(id === 'lm-4' ? BAD_SPEC_JSON : SPEC_JSON)
      return null
    },
    simulateLogicalModel: async () => result(),
  }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const element: ReactElement = _createElement(LogicalModelsPane, { ports })
  await _act(async () => {
    root.render(element)
  })
  await _act(async () => {
    for (let i = 0; i < 8; i += 1) await Promise.resolve()
  })
  const dialog = () => win.document.querySelector('[role="dialog"]') as HTMLElement | null
  const row = (name: string) =>
    Array.from(win.document.querySelectorAll('tr')).find((r) => r.textContent?.includes(name)) as unknown as HTMLTableRowElement
  const click = async (targetRow: HTMLTableRowElement, text: string) => {
    const button = Array.from(targetRow.querySelectorAll('button')).find((b) => b.textContent?.includes(text)) as HTMLButtonElement
    await _act(async () => {
      button.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
    await _act(async () => {
      for (let i = 0; i < 8; i += 1) await Promise.resolve()
    })
  }
  return { host, root, dialog, row, click, detailCalls }
}

describe('LogicalModelsPane 挂载', () => {
  test('行内摘要由 capabilitySpecJson 派生，挂载时不读详情；价格直接展示，无降级文案', async () => {
    const view = await mount({ 'lm-1': 'ok' })
    const zh = (await import('../../messages/zh-CN')).default
    try {
      const body = win.document.body.textContent ?? ''
      expect(body).toContain('Image Hero')
      expect(body).toContain('image-hero')
      // 摘要标签来自行内 SPEC_JSON，未二次读详情。
      expect(body).toContain(zh['admin.logicalModel.operation.text_to_image'])
      expect(view.detailCalls).toHaveLength(0)
      // 价格单元直接展示行内单价。
      expect(body).toContain('120')
      expect(body).not.toContain('价格明细见编辑详情')
      // 无 active revision → 基础能力。
      expect(body).toContain(zh['admin.logicalModel.summary.basic'])
      // 有 active revision 但规格非法 → 显式规格不可用。
      expect(body).toContain(zh['admin.logicalModel.summary.invalid'])
    } finally {
      await _act(async () => view.root.unmount())
      view.host.remove()
    }
  })

  test('点击模拟线路：有效规格打开模拟对话框', async () => {
    const view = await mount({ 'lm-1': 'ok' })
    const zh = (await import('../../messages/zh-CN')).default
    try {
      await view.click(view.row('Image Hero'), '模拟')
      const dialog = view.dialog()
      expect(dialog).not.toBeNull()
      expect(dialog?.textContent).toContain(zh['admin.logicalModel.operation'])
      expect(dialog?.textContent).toContain('image')
    } finally {
      await _act(async () => view.root.unmount())
      view.host.remove()
    }
  })

  test('详情读取失败：点击编辑 / 模拟只落错误 Notice，不打开编辑器或模拟框', async () => {
    const view = await mount({ 'lm-2': 'throw' })
    const zh = (await import('../../messages/zh-CN')).default
    try {
      await view.click(view.row('Broken Hero'), '编辑')
      let body = win.document.body.textContent ?? ''
      expect(body).toContain('denied')
      expect(body).not.toContain(zh['admin.logicalModel.edit'])
      expect(view.dialog()).toBeNull()

      await view.click(view.row('Broken Hero'), '模拟')
      body = win.document.body.textContent ?? ''
      expect(view.dialog()).toBeNull()
    } finally {
      await _act(async () => view.root.unmount())
      view.host.remove()
    }
  })

  test('详情返回 null：点击编辑不打开编辑器', async () => {
    const view = await mount({ 'lm-3': 'null' })
    const zh = (await import('../../messages/zh-CN')).default
    try {
      await view.click(view.row('No Revision'), '编辑')
      expect(win.document.body.textContent ?? '').not.toContain(zh['admin.logicalModel.edit'])
      expect(view.dialog()).toBeNull()
    } finally {
      await _act(async () => view.root.unmount())
      view.host.remove()
    }
  })

  test('规格无法派生模拟意图时显示显式 Notice，不打开模拟框', async () => {
    const view = await mount({ 'lm-4': 'ok' })
    const zh = (await import('../../messages/zh-CN')).default
    try {
      await view.click(view.row('Bad Intent'), '模拟')
      expect(win.document.body.textContent ?? '').toContain(zh['admin.logicalModel.simulationUnavailable'])
      expect(view.dialog()).toBeNull()
    } finally {
      await _act(async () => view.root.unmount())
      view.host.remove()
    }
  })

  test('状态列错误 token 显示本地化文案，不裸露机器 token', async () => {
    const view = await mount({ 'lm-1': 'ok' })
    const zh = (await import('../../messages/zh-CN')).default
    try {
      const body = win.document.body.textContent ?? ''
      expect(body).toContain(zh['admin.logicalModel.reason.channelReadFailed'])
      expect(body).not.toContain('channel_read_failed')
    } finally {
      await _act(async () => view.root.unmount())
      view.host.remove()
    }
  })

  test('打开编辑传入后端线路事实，冲突原因显示在供应线路页签', async () => {
    const view = await mount({ 'lm-1': 'ok' })
    const zh = (await import('../../messages/zh-CN')).default
    try {
      await view.click(view.row('Image Hero'), '编辑')
      const dialog = view.dialog()
      expect(dialog).not.toBeNull()
      const tab = Array.from(dialog!.querySelectorAll('button')).find((button) =>
        button.textContent?.includes(zh['admin.logicalModel.tabs.routes']),
      )
      expect(tab).not.toBeUndefined()
      await _act(async () => {
        tab!.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
      })
      await _act(async () => {
        for (let i = 0; i < 8; i += 1) await Promise.resolve()
      })
      expect(view.dialog()?.textContent).toContain(zh['admin.logicalModel.reason.intentNotCovered'])
    } finally {
      await _act(async () => view.root.unmount())
      view.host.remove()
    }
  })
})
