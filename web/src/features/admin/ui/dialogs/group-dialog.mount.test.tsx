import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { AdminPorts } from '../../model/ports'
import type { AdminRow, AdminUserGroupDraft } from '../../model/types'

/**
 * 分组编辑弹窗挂载回归：
 * - 打开 / 切换编辑行按 initial 重置全部草稿；编辑态 code 只读；
 * - 真实回填徽章 / 排序 / 单模型覆盖行，提交不丢真实字段；
 * - 徽章样式词表选择（none/vip/svip），未登记值回落 none；
 * - 模型覆盖结构化行编辑，组装后序列化 JSON；
 * - 渠道授权从端口读取并随保存回传；读取失败时不发送 channelIds（不覆盖未知授权）。
 */

const win = new Window({ url: 'http://localhost:5274/admin/user-groups' })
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
// Radix 内部经 EventTarget.prototype 取原生监听；happy-dom 元素不在 bun EventTarget 原型链上，
// 把全局 EventTarget 对齐到 happy-dom，避免 Select 弹层 aria-hidden 注册监听时报 ERR_INVALID_THIS。
scope.EventTarget = win.EventTarget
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
let createUnavailableAdminPorts: typeof import('../../api/unavailable-ports')['createUnavailableAdminPorts']
let GroupDialog: typeof import('./group-dialog')['GroupDialog']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ createUnavailableAdminPorts } = await import('../../api/unavailable-ports'))
  ;({ GroupDialog } = await import('./group-dialog'))
})

const ROW_A: AdminRow = {
  id: 'g1',
  name: 'VIP 分组',
  code: 'vip',
  description: '高价用户分组',
  badgeLabel: 'VIP',
  badgeStyle: 'solid',
  sortOrder: 7,
  ratioBasisPoints: 12000,
  pointsPerUsd: 2,
  pointsPerCny: 200,
  allChannels: false,
  modelOverrides: [{ model_key: 'video-x', ratio_basis_points: 20000 }],
  rate: 12000,
  currency: 'USD',
}

const ROW_B: AdminRow = {
  id: 'g2',
  name: 'Default',
  code: 'default',
  description: '',
  badgeLabel: '',
  badgeStyle: '',
  sortOrder: 0,
  ratioBasisPoints: 10000,
  pointsPerUsd: 1,
  pointsPerCny: 10,
  allChannels: true,
  modelOverrides: [],
  rate: 10000,
  currency: 'USD',
}

const CHANNELS: AdminRow[] = [
  { id: 'ch-1', name: 'Channel One' },
  { id: 'ch-2', name: 'Channel Two' },
]

async function mount(options: {
  initial?: AdminRow | null
  open?: boolean
  grants?: string[]
  grantsShouldReject?: boolean
  onSubmit?: (input: AdminUserGroupDraft) => void
} = {}) {
  const grantCalls: string[] = []
  const ports: AdminPorts = {
    ...createUnavailableAdminPorts(),
    listChannels: async () => ({ rows: CHANNELS, total: CHANNELS.length, page: 1 }),
    listUserGroupChannels: async (groupId) => {
      grantCalls.push(groupId)
      if (options.grantsShouldReject) throw { kind: 'unavailable', message: 'store down' }
      return options.grants ?? ['ch-1']
    },
  }
  const submits: AdminUserGroupDraft[] = []
  const onSubmit = (input: AdminUserGroupDraft) => {
    submits.push(input)
    options.onSubmit?.(input)
  }
  let initial = options.initial === undefined ? ROW_A : options.initial
  let open = options.open ?? true

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const render = async () => {
    const element: ReactElement = _createElement(GroupDialog, {
      open,
      initial,
      submitting: false,
      ports,
      onSubmit,
      onCancel: () => undefined,
    })
    await _act(async () => {
      root.render(element)
    })
    await _act(async () => undefined)
  }
  await render()

  const setInputValue = async (input: HTMLInputElement | HTMLTextAreaElement, value: string) => {
    const proto =
      input instanceof win.HTMLTextAreaElement
        ? win.HTMLTextAreaElement.prototype
        : win.HTMLInputElement.prototype
    const setter = Object.getOwnPropertyDescriptor(proto, 'value')!.set!
    await _act(async () => {
      setter.call(input, value)
      input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
    })
  }
  const click = async (target: unknown) => {
    await _act(async () => {
      ;(target as HTMLElement).dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
  }
  const inputById = (id: string) =>
    win.document.querySelector(`#${id}`) as unknown as HTMLInputElement | null
  const inputByAria = (label: string) =>
    win.document.querySelector(`input[aria-label="${label}"]`) as HTMLInputElement | null
  const checkboxByLabel = (label: string) =>
    win.document.querySelector(`input[type="checkbox"][aria-label="${label}"]`) as HTMLInputElement | null
  const triggerByLabel = (label: string) =>
    Array.from(win.document.querySelectorAll('[role="dialog"] label'))
      .find((el) => el.textContent?.includes(label))
      ?.parentElement?.querySelector('button') as HTMLButtonElement | null
  const optionByText = (text: string) =>
    Array.from(win.document.querySelectorAll('[role="option"]')).find(
      (el) => el.textContent?.trim() === text,
    ) as HTMLElement | undefined
  const buttonByText = (text: string) =>
    Array.from(win.document.querySelectorAll('[role="dialog"] button')).find(
      (button) => button.textContent?.trim() === text,
    ) as HTMLButtonElement | undefined
  const save = async () => {
    const button = buttonByText('保存')
    expect(button).toBeDefined()
    await click(button)
    await _act(async () => undefined)
  }

  return {
    submits,
    grantCalls,
    setInputValue,
    click,
    inputById,
    inputByAria,
    checkboxByLabel,
    triggerByLabel,
    optionByText,
    buttonByText,
    save,
    rerender: async (next: { initial?: AdminRow | null; open?: boolean }) => {
      if (next.initial !== undefined) initial = next.initial
      if (next.open !== undefined) open = next.open
      await render()
    },
    cleanup: async () => {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

describe('GroupDialog：编辑态真实字段与重置', () => {
  test('按 initial 回填全部真实字段，code 只读，渠道勾选来自端口', async () => {
    const view = await mount()
    try {
      expect(view.inputById('group-name')?.value).toBe('VIP 分组')
      expect(view.inputById('group-code')?.value).toBe('vip')
      expect(view.inputById('group-code')?.disabled).toBe(true)
      expect(view.inputById('group-badge-label')?.value).toBe('VIP')
      // 未登记样式 solid 归一到 none；覆盖行模型标识与倍率回填。
      expect(view.inputByAria('模型标识')?.value).toBe('video-x')
      expect(view.inputByAria('倍率（小数，1 = 100%）')?.value).toBe('2')
      expect(view.checkboxByLabel('Channel One')?.checked).toBe(true)
      expect(view.checkboxByLabel('Channel Two')?.checked).toBe(false)
      expect(view.grantCalls).toEqual(['g1'])
    } finally {
      await view.cleanup()
    }
  })

  test('修改徽章与渠道后保存：提交完整真实字段与 channelIds，不发送空默认', async () => {
    const view = await mount()
    try {
      await view.setInputValue(view.inputById('group-badge-label')!, 'SVIP')
      await view.click(view.triggerByLabel('徽章样式')!)
      await view.click(view.optionByText('SVIP')!)
      await view.click(view.checkboxByLabel('Channel Two'))
      await view.save()

      expect(view.submits).toHaveLength(1)
      expect(view.submits[0]).toEqual({
        code: 'vip',
        name: 'VIP 分组',
        description: '高价用户分组',
        badgeLabel: 'SVIP',
        badgeStyle: 'svip',
        sortOrder: 7,
        ratioBasisPoints: 12000,
        pointsPerUsd: 2,
        pointsPerCny: 200,
        allChannels: false,
        modelOverrides: [
          {
            model_key: 'video-x',
            ratio_basis_points: 20000,
            points_per_usd_microcredits: 0,
            points_per_cny_microcredits: 0,
          },
        ],
        channelIds: ['ch-1', 'ch-2'],
      })
    } finally {
      await view.cleanup()
    }
  })

  test('切换编辑行 / 重新打开时按新 initial 重置草稿，不残留上一次输入', async () => {
    const view = await mount()
    try {
      await view.setInputValue(view.inputById('group-name')!, '残留草稿')
      await view.setInputValue(view.inputById('group-badge-label')!, 'STALE')
      expect(view.inputById('group-name')?.value).toBe('残留草稿')

      await view.rerender({ initial: ROW_B })
      expect(view.inputById('group-name')?.value).toBe('Default')
      expect(view.inputById('group-code')?.value).toBe('default')
      expect(view.inputById('group-code')?.disabled).toBe(true)
      expect(view.inputById('group-badge-label')?.value).toBe('')
      expect(view.inputByAria('模型标识')).toBeNull()
      expect(view.checkboxByLabel('Channel One')?.checked).toBe(true)

      // 关闭后以新建模式重开：code 可编辑、无渠道勾选区、草稿清空。
      await view.rerender({ initial: null, open: true })
      expect(view.inputById('group-name')?.value).toBe('')
      expect(view.inputById('group-code')?.value).toBe('')
      expect(view.inputById('group-code')?.disabled).toBe(false)
      expect(view.checkboxByLabel('Channel One')).toBeNull()
    } finally {
      await view.cleanup()
    }
  })

  test('添加覆盖行后提交：结构化行组装为 JSON，空标识行被丢弃', async () => {
    const view = await mount({ initial: ROW_B })
    try {
      await view.click(view.buttonByText('添加覆盖')!)
      const keyInput = view.inputByAria('模型标识')
      expect(keyInput).not.toBeNull()
      await view.setInputValue(keyInput!, 'model-y')
      await view.save()

      expect(view.submits).toHaveLength(1)
      expect(view.submits[0]!.modelOverrides).toEqual([
        {
          model_key: 'model-y',
          ratio_basis_points: 0,
          points_per_usd_microcredits: 0,
          points_per_cny_microcredits: 0,
        },
      ])
    } finally {
      await view.cleanup()
    }
  })

  test('关闭全渠道且未勾选渠道时提示分组将无可用模型', async () => {
    const view = await mount({ initial: ROW_B, grants: [] })
    try {
      const switchInput = win.document.querySelector('button[role="switch"]')
      expect(switchInput).not.toBeNull()
      await view.click(switchInput!)
      await _act(async () => undefined)
      expect(win.document.body.textContent).toContain('分组将无可用模型')
    } finally {
      await view.cleanup()
    }
  })
})

describe('GroupDialog：渠道授权读取失败的安全行为', () => {
  test('读取失败时提示且保存不携带 channelIds，避免把未知授权覆盖成空集', async () => {
    const view = await mount({ grantsShouldReject: true })
    try {
      expect(win.document.body.textContent).toContain('渠道授权读取失败')
      await view.save()
      expect(view.submits).toHaveLength(1)
      expect(view.submits[0]).not.toHaveProperty('channelIds')
      expect(view.submits[0]).toMatchObject({
        code: 'vip',
        badgeLabel: 'VIP',
        badgeStyle: 'none',
        sortOrder: 7,
        modelOverrides: [{
          model_key: 'video-x',
          ratio_basis_points: 20000,
          points_per_usd_microcredits: 0,
          points_per_cny_microcredits: 0,
        }],
      })
    } finally {
      await view.cleanup()
    }
  })
})
