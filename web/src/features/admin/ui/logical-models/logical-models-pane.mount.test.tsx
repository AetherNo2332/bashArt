import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts } from '../../model/ports'
import type { LogicalSimulationResult } from '../../model/types'

/**
 * 逻辑模型列表挂载回归：
 * - 列表渲染行（名称 / code / 能力标签 / 启用状态）；
 * - 点击「模拟线路」打开模拟对话框，操作与派生输入控件随详情规格出现；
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

function detail() {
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
    revision: { id: 'rev-1', version: 1, capabilitySpecJson: SPEC_JSON, defaultOptionsJson: '{}' },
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
        capabilityConflict: false,
        reason: '',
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

interface Mounted {
  host: HTMLDivElement
  root: { unmount: () => void }
  dialog: () => HTMLElement | null
  simulateButton: () => HTMLButtonElement | undefined
}

async function mount() {
  const detailView = detail()
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    listModels: async () => ({ rows: [], total: 0, page: 1 }),
    listLogicalModels: async () => ({ rows: [
      {
        id: 'lm-1',
        name: 'Image Hero',
        code: 'image-hero',
        capability: 'image',
        status: 'enabled',
        activeRevisionId: 'rev-1',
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
      },
    ], total: 1, page: 1 }),
    getLogicalModelDetail: async () => detailView,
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
  const simulateButton = () =>
    Array.from(win.document.querySelectorAll('button')).find((button) =>
      button.textContent?.includes('模拟线路'),
    ) as HTMLButtonElement | undefined
  return { host, root, dialog, simulateButton }
}

async function click(target: HTMLElement) {
  await _act(async () => {
    target.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
  })
  await _act(async () => {
    for (let i = 0; i < 8; i += 1) await Promise.resolve()
  })
}

describe('LogicalModelsPane 挂载', () => {
  test('列表渲染行名称 / code / 能力与启用状态，点击模拟线路打开对话框', async () => {
    const view = await mount()
    try {
      const body = win.document.body.textContent ?? ''
      expect(body).toContain('Image Hero')
      expect(body).toContain('image-hero')
      const zh = (await import('../../messages/zh-CN')).default
      expect(body).toContain(zh['admin.logicalModel.status.available'])

      await click(view.simulateButton()!)
      const dialog = view.dialog()
      expect(dialog).not.toBeNull()
      expect(dialog?.textContent).toContain(zh['admin.logicalModel.operation'])
      expect(dialog?.textContent).toContain('image')
    } finally {
      await _act(async () => view.root.unmount())
      view.host.remove()
    }
  })
})
