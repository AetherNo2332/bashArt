import { describe, expect, test } from 'bun:test'
import {
  createAccountCapabilityPorts,
  type AccountBillingCapability,
} from './account-capability-ports'
import { createUnavailableAccountPorts } from '@/features/account'

function makePorts(billing: AccountBillingCapability) {
  return createAccountCapabilityPorts(
    {} as never,
    billing,
    {} as never,
    {} as never,
    {} as never,
    {} as never,
    createUnavailableAccountPorts(),
    {},
  )
}

const emptyLedger = { entries: [], total: 0 }

describe('billing 本人兑换写轴 → account 域端口翻译', () => {
  test('redeemWalletCode 透传明文码，核销成功返回成功回执', async () => {
    const calls: string[] = []
    const ports = makePorts({
      account: async () => ({
        user_id: 'u1',
        available_microcredits: 2_500_000,
        reserved_microcredits: 500_000,
        version: 4,
      }),
      ledger: async () => emptyLedger,
      redeem: async (code) => {
        calls.push(code)
        return {
          user_id: 'u1',
          available_microcredits: 2_500_000,
          reserved_microcredits: 500_000,
          version: 4,
        }
      },
    })

    await expect(ports.redeemWalletCode('CODE-123')).resolves.toEqual({ ok: true })
    expect(calls).toEqual(['CODE-123'])
  })

  test('redeem 失败归一为分类化回执，保留 kind 与后端 message，不伪造成功', async () => {
    const ports = makePorts({
      account: async () => ({
        user_id: 'u1',
        available_microcredits: 2_000_000,
        reserved_microcredits: 0,
        version: 3,
      }),
      ledger: async () => emptyLedger,
      redeem: async () => {
        throw { kind: 'code_expired', status: 409, code: 'billing.redeem_code_expired', message: 'expired' }
      },
    })

    await expect(ports.redeemWalletCode('CODE-123')).resolves.toEqual({
      ok: false,
      kind: 'code_expired',
      message: 'expired',
    })
  })
})
