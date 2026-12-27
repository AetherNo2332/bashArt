import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { AccountPorts } from '../../model/ports'
import type { AccountData } from '../../hooks/use-account-data'

/**
 * 钱包面板挂载回归：兑换码表单——空码禁用提交；提交后调用 redeem 写轴；成功刷新
 * 余额与流水两条既有读轴，失败按后端分类错误展示。不接真实后端。
 */

const win = new Window({ url: 'http://localhost:5274/account?section=wallet' })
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

interface RenderedPane {
  host: Element
  redeemCalls: () => string[]
  balanceCalls: () => number
  ledgerCalls: () => number
}

async function renderPane(ports: AccountPorts): Promise<RenderedPane> {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { WalletPane } = await import('./wallet-pane')

  const data: AccountData = {
    status: 'ready',
    flags: {
      creditsEnabled: true,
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
    feedbacks: [],
    wallet: null,
    walletEntries: [],
    storageUsage: null,
    storageGrants: [],
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as Parameters<typeof createRoot>[0])
  await act(async () => {
    root.render(createElement(WalletPane, { ports, data }))
  })
  return { host: host as unknown as Element, redeemCalls: () => redeemCalls, balanceCalls: () => balanceCalls, ledgerCalls: () => ledgerCalls }
}

let redeemCalls: string[] = []
let balanceCalls = 0
let ledgerCalls = 0

function resetProbes() {
  redeemCalls = []
  balanceCalls = 0
  ledgerCalls = 0
}

describe('钱包面板兑换码表单', () => {
  test('空码时提交按钮禁用，兑换写轴不被调用', async () => {
    const { initI18n, changeLocale } = await import('@/i18n')
    await initI18n()
    await changeLocale('zh-CN')
    resetProbes()
    const ports: AccountPorts = {
      ...(await import('../../api/unavailable')).createUnavailableAccountPorts(),
      getWalletBalance: async () => {
        balanceCalls += 1
        return null
      },
      getWalletLedger: async () => {
        ledgerCalls += 1
        return []
      },
      redeemWalletCode: async (code) => {
        redeemCalls.push(code)
        return { ok: true }
      },
    }

    const { host } = await renderPane(ports)
    const submit = [...host.querySelectorAll('button')].find((b) =>
      b.textContent?.includes('兑换'),
    )
    expect(submit).not.toBeUndefined()
    expect(submit?.disabled).toBe(true)
    expect(redeemCalls).toHaveLength(0)
  })

  test('提交成功后刷新余额与流水两条读轴并展示成功提示', async () => {
    const { initI18n, changeLocale } = await import('@/i18n')
    await initI18n()
    await changeLocale('zh-CN')
    const zh = (await import('../../messages/zh-CN')).default
    resetProbes()
    const ports: AccountPorts = {
      ...(await import('../../api/unavailable')).createUnavailableAccountPorts(),
      getWalletBalance: async () => {
        balanceCalls += 1
        return { availableCredits: 25, reservedCredits: 0 }
      },
      getWalletLedger: async () => {
        ledgerCalls += 1
        return []
      },
      redeemWalletCode: async (code) => {
        redeemCalls.push(code)
        return { ok: true }
      },
    }

    const { host } = await renderPane(ports)
    const react = await import('react')
    const input = host.querySelector('#wallet-redeem-code') as unknown as HTMLInputElement
    const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')?.set
    setter?.call(input, '  CODE-123  ')
    input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)

    const submit = [...host.querySelectorAll('button')].find((b) =>
      b.textContent?.includes(zh['account.wallet.redeemSubmit']),
    )
    await react.act(async () => {
      submit?.click()
    })

    expect(redeemCalls).toEqual(['CODE-123'])
    expect(balanceCalls).toBeGreaterThan(0)
    expect(ledgerCalls).toBeGreaterThan(0)
    expect(host.textContent).toContain(zh['account.wallet.redeemSuccess'])
  })

  test('兑换失败展示后端 message，不刷新读轴', async () => {
    const { initI18n, changeLocale } = await import('@/i18n')
    await initI18n()
    await changeLocale('zh-CN')
    const zh = (await import('../../messages/zh-CN')).default
    resetProbes()
    const ports: AccountPorts = {
      ...(await import('../../api/unavailable')).createUnavailableAccountPorts(),
      getWalletBalance: async () => {
        balanceCalls += 1
        return null
      },
      getWalletLedger: async () => {
        ledgerCalls += 1
        return []
      },
      redeemWalletCode: async () => ({
        ok: false,
        kind: 'code_expired',
        message: '兑换码已过期',
      }),
    }

    const { host } = await renderPane(ports)
    const react = await import('react')
    const input = host.querySelector('#wallet-redeem-code') as unknown as HTMLInputElement
    const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')?.set
    setter?.call(input, 'CODE-123')
    input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)

    const submit = [...host.querySelectorAll('button')].find((b) =>
      b.textContent?.includes(zh['account.wallet.redeemSubmit']),
    )
    await react.act(async () => {
      submit?.click()
    })

    expect(host.textContent).toContain('兑换码已过期')
    expect(balanceCalls).toBe(0)
    expect(ledgerCalls).toBe(0)
    expect(host.textContent).not.toContain(zh['account.wallet.redeemSuccess'])
  })
})
