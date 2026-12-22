import { beforeAll, describe, expect, test } from 'bun:test'
import { mountElement, setupMountEnv } from './mount-env.test'
import { createElement } from 'react'
import type { AdminPorts } from '../../model/ports'
import type { AdminUserLedgerPageView } from '../../model/types'
import { t } from '@/i18n'
import { CreditLedgerTab } from './credit-ledger-tab'

beforeAll(setupMountEnv)

function ledgerPage(page: number, entries: AdminUserLedgerPageView['entries'] = []): AdminUserLedgerPageView {
  return { entries, total: 40, page, pageSize: 20 }
}

function makePorts(overrides: Partial<AdminPorts>): AdminPorts {
  return {
    getUserCreditAccounts: async () => [],
    getUserLedger: async () => null,
    ...overrides,
  } as AdminPorts
}

describe('CreditLedgerTab：账户与账本', () => {
  test('展示账户可用/冻结积分与账本流水，类型筛选与分页传真实参数', async () => {
    const queries: Array<{ entryType?: string; page?: number; pageSize?: number }> = []
    const accountCalls: string[][] = []
    const view = await mountElement(
      createElement(CreditLedgerTab, {
        userId: 'u1',
        ports: makePorts({
          getUserCreditAccounts: async (ids) => {
            accountCalls.push(ids)
            return [{ userId: 'u1', availableMicrocredits: 5000, reservedMicrocredits: 200 }]
          },
          getUserLedger: async (_userId, query) => {
            queries.push(query ?? {})
            return ledgerPage(query?.page ?? 1, [
              {
                id: 'e1',
                userId: 'u1',
                entryType: 'admin_grant',
                amountMicrocredits: 1000,
                availableAfterMicrocredits: 5000,
                reservedAfterMicrocredits: 200,
                memo: '补偿',
                createdAt: '2026-12-01T00:00:00Z',
              },
            ])
          },
        }),
      }),
    )
    try {
      expect(accountCalls).toEqual([['u1']])
      expect(view.text()).toContain('5000')
      expect(view.text()).toContain('200')
      expect(view.text()).toContain('admin_grant')
      expect(view.text()).toContain('补偿')
      expect(queries[0]).toEqual({ entryType: undefined, page: 1, pageSize: 20 })

      await view.click(view.buttonByText(t('admin.users.credit.entryType.income'))!)
      expect(queries.at(-1)).toEqual({ entryType: 'income', page: 1, pageSize: 20 })

      await view.click(view.buttonByText(t('admin.pagination.next'))!)
      expect(queries.at(-1)).toEqual({ entryType: 'income', page: 2, pageSize: 20 })
    } finally {
      await view.cleanup()
    }
  })

  test('端口返回 null 时展示明确不可用空态，不造假数字', async () => {
    const view = await mountElement(
      createElement(CreditLedgerTab, { userId: 'u1', ports: makePorts({}) }),
    )
    try {
      expect(view.text()).toContain(t('admin.users.credit.accountUnavailable'))
      expect(view.text()).toContain(t('admin.users.credit.unavailable'))
      expect(view.text()).not.toContain('admin_grant')
    } finally {
      await view.cleanup()
    }
  })

  test('加载失败提供重试并丢弃旧请求的竞态结果', async () => {
    let call = 0
    const pending: { resolve: ((value: AdminUserLedgerPageView | null) => void) | null } = { resolve: null }
    const view = await mountElement(
      createElement(CreditLedgerTab, {
        userId: 'u1',
        ports: makePorts({
          getUserLedger: () => {
            call += 1
            if (call === 1) {
              return new Promise((resolve) => {
                pending.resolve = resolve
              })
            }
            return Promise.resolve(ledgerPage(1, []))
          },
        }),
      }),
    )
    try {
      await view.click(view.buttonByText(t('admin.users.credit.entryType.expense'))!)
      await view.settle()
      pending.resolve?.(ledgerPage(1, [
        {
          id: 'stale',
          userId: 'u1',
          entryType: 'stale_type',
          amountMicrocredits: 1,
          availableAfterMicrocredits: 1,
          reservedAfterMicrocredits: 0,
          memo: 'stale',
          createdAt: '2026-12-01T00:00:00Z',
        },
      ]))
      await view.settle()
      expect(view.text()).not.toContain('stale_type')
      expect(view.text()).toContain(t('admin.users.credit.empty'))
    } finally {
      await view.cleanup()
    }
  })
})
