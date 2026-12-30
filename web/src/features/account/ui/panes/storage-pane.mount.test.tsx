import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import { formatStorageDateTime } from '../../model/format'
import type { AccountPorts } from '../../model/ports'
import type { AccountData } from '../../hooks/use-account-data'

/**
 * 存储面板挂载回归：用量 / 已购 / 剩余 / 下一到期由 model 纯函数派生并渲染进度条；
 * 无生效额度行时落空态展示，不伪造到期与购买入口。
 */

const win = new Window({ url: 'http://localhost:5274/account?section=storage' })
const scope = globalThis as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.HTMLButtonElement = win.HTMLButtonElement
scope.DocumentFragment = win.DocumentFragment
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

function baseData(overrides: Partial<AccountData>): AccountData {
  return {
    status: 'ready',
    flags: {
      creditsEnabled: false,
      customChannelsEnabled: false,
      frontendModelsEnabled: false,
      runningHubEnabled: false,
      arkAssetsEnabled: false,
    },
    profile: null,
    preferences: null,
    models: [],
    prompts: [],
    memory: [],
    wallet: null,
    walletEntries: [],
    storageUsage: null,
    storageGrants: [],
    ...overrides,
  }
}

async function renderPane(data: AccountData): Promise<HTMLElement> {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { StoragePane } = await import('./storage-pane')
  const { createUnavailableAccountPorts } = await import('../../api/unavailable')

  const ports: AccountPorts = createUnavailableAccountPorts()
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as Parameters<typeof createRoot>[0])
  await act(async () => {
    root.render(createElement(StoragePane, { ports, data }))
  })
  return host as unknown as HTMLElement
}

describe('存储面板用量派生渲染', () => {
  test('生效额度行：渲染已购 / 剩余 / 下一到期与占用进度条', async () => {
    const { initI18n, changeLocale } = await import('@/i18n')
    await initI18n()
    await changeLocale('zh-CN')
    const zh = (await import('../../messages/zh-CN')).default

    const host = await renderPane(
      baseData({
        storageUsage: {
          usedBytes: 512,
          reservedBytes: 0,
          effectiveBytes: 2048,
          baseBytes: 1024,
          dailyUsedBytes: 20,
          dailyBudgetBytes: 100,
          overLimit: false,
          graceExpired: false,
          readOnly: false,
          overLimitSince: null,
        },
        storageGrants: [
          {
            id: 'g1',
            source: 'payment',
            productName: '年度扩容',
            bytes: 1024,
            durationDays: 365,
            startsAt: null,
            expiresAt: '2027-01-10T00:00:00Z',
            revokedAt: null,
            note: '',
            revokeReason: '',
            createdAt: null,
            status: 'active',
          },
          {
            id: 'g2',
            source: 'admin',
            productName: '',
            bytes: 512,
            durationDays: 0,
            startsAt: null,
            expiresAt: null,
            revokedAt: null,
            note: '',
            revokeReason: '',
            createdAt: null,
            status: 'active',
          },
          {
            id: 'g3',
            source: 'payment',
            productName: '',
            bytes: 4096,
            durationDays: 30,
            startsAt: null,
            expiresAt: '2026-01-01T00:00:00Z',
            revokedAt: null,
            note: '',
            revokeReason: '',
            createdAt: null,
            status: 'expired',
          },
        ],
      }),
    )

    const text = host.textContent ?? ''
    expect(text).toContain(zh['account.storage.used'])
    expect(text).toContain(zh['account.storage.purchased'])
    expect(text).toContain(zh['account.storage.remaining'])
    expect(text).toContain(zh['account.storage.nextExpiresAt'])

    const bar = host.querySelector('[role="progressbar"]')
    expect(bar).not.toBeNull()
    expect(bar?.getAttribute('aria-valuenow')).toBe('25')
    // 已购 1024+512=1.5 KB；剩余 2048−512=1.5 KB；最早到期 2027-01-10。
    expect(text).toContain('1.5 KB')
    const earliest = formatStorageDateTime('2027-01-10T00:00:00Z')
    expect(text).toContain(zh['account.storage.nextExpiresAt'] + earliest)
  })

  test('无额度行：已购为 0、到期落空态，进度条按未知配额展示', async () => {
    const { initI18n, changeLocale } = await import('@/i18n')
    await initI18n()
    await changeLocale('zh-CN')
    const zh = (await import('../../messages/zh-CN')).default

    const host = await renderPane(
      baseData({
        storageUsage: {
          usedBytes: 0,
          reservedBytes: 0,
          effectiveBytes: 1024,
          baseBytes: 1024,
          dailyUsedBytes: 0,
          dailyBudgetBytes: 100,
          overLimit: false,
          graceExpired: false,
          readOnly: false,
          overLimitSince: null,
        },
        storageGrants: [],
      }),
    )

    const text = host.textContent ?? ''
    expect(text).toContain(zh['account.storage.grantsEmpty'])
    expect(host.querySelector('[role="progressbar"]')).not.toBeNull()
  })
})
