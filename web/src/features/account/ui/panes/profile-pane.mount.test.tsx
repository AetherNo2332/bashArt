import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { AccountData } from '../../hooks/use-account-data'
import type { AccountPorts } from '../../model/ports'
import type { AccountProfile } from '../../model/types'
import { UNAVAILABLE_FEATURE_FLAGS } from '../../model/types'

/**
 * 个人资料头像区挂载回归：预设清单由生成物闭集派生（8 项）；选择预设 / 恢复默认
 * 经端口写回，失败不落本地假成功。不接真实后端。
 */

const win = new Window({ url: 'http://localhost:5274/account?section=profile' })
const scope = globalThis as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.DocumentFragment = win.DocumentFragment
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

beforeAll(async () => {
  const { initI18n, changeLocale } = await import('@/i18n')
  await initI18n()
  await changeLocale('zh-CN')
})

const profile: AccountProfile = {
  displayName: 'Alice',
  email: 'alice@example.com',
  emailVerified: true,
  avatarUrl: null,
  avatarMode: 'preset',
  avatarPreset: 'person',
  oauthProvider: null,
}

async function renderPane(overrides: Partial<AccountPorts> = {}) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { ProfilePane } = await import('./profile-pane')
  const { createUnavailableAccountPorts } = await import('../../api/unavailable')
  const { DeviceProvider } = await import('@/shared/device/device-context')
  const { createFakeDevicePorts } = await import('@/foundation/device')

  const presetCalls: string[] = []
  let resetCalls = 0
  const base = createUnavailableAccountPorts()
  const ports: AccountPorts = {
    ...base,
    getProfile: async () => profile,
    getAvatarBlob: async () => null,
    updateAvatar: async () => profile,
    selectAvatarPreset: async (preset) => {
      presetCalls.push(preset)
      return { ...profile, avatarMode: 'preset', avatarPreset: preset }
    },
    resetAvatar: async () => {
      resetCalls += 1
      return { ...profile, avatarMode: 'preset', avatarPreset: 'person' }
    },
    ...overrides,
  }

  const data: AccountData = {
    status: 'ready',
    flags: UNAVAILABLE_FEATURE_FLAGS,
    profile,
    preferences: null,
    models: [],
    prompts: [],
    memory: [],
    feedbacks: [],
    wallet: null,
    walletEntries: [],
    storageUsage: null,
    storageGrants: [],
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        DeviceProvider,
        { ports: createFakeDevicePorts() },
        createElement(ProfilePane, { ports, data }),
      ),
    )
  })
  for (let i = 0; i < 8; i += 1) await Promise.resolve()
  await act(async () => undefined)

  return {
    presetCalls,
    resetCalls: () => resetCalls,
    cleanup: async () => {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

function presetButton(label: string): HTMLButtonElement | null {
  const buttons = Array.from(win.document.querySelectorAll('button[aria-pressed]'))
  const match = buttons.find((button) => button.textContent?.includes(label))
  return (match ?? null) as unknown as HTMLButtonElement | null
}

describe('个人资料头像区', () => {
  test('预设清单渲染生成物闭集 8 项；选择预设调用端口写回', async () => {
    const { presetCalls, cleanup } = await renderPane()
    const buttons = win.document.querySelectorAll('button[aria-pressed]')
    expect(buttons.length).toBe(8)

    const cat = presetButton('小猫')
    expect(cat).not.toBeNull()
    const { act } = await import('react')
    await act(async () => {
      cat?.click()
    })
    expect(presetCalls).toEqual(['cat'])
    await cleanup()
  })

  test('恢复默认调用 resetAvatar 端口', async () => {
    const { resetCalls, cleanup } = await renderPane()
    const resetButton = Array.from(win.document.querySelectorAll('button')).find((button) =>
      button.textContent?.includes('恢复默认头像'),
    ) as unknown as HTMLButtonElement | null
    expect(resetButton).not.toBeNull()
    const { act } = await import('react')
    await act(async () => {
      resetButton?.click()
    })
    expect(resetCalls()).toBe(1)
    await cleanup()
  })
})
