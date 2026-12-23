import { beforeAll, describe, expect, test } from 'bun:test'
import { mountElement, setupMountEnv } from './mount-env.test'
import { createElement } from 'react'
import { t } from '@/i18n'
import type { AdminPorts } from '../../model/ports'
import { CreditAdjustDialog } from './credit-adjust-dialog'

beforeAll(setupMountEnv)

function makePorts(overrides: Partial<AdminPorts>): AdminPorts {
  return { grantCredits: async () => ({ ok: true, key: 'u1', revision: null }), ...overrides } as AdminPorts
}

describe('CreditAdjustDialog：两步核对调额', () => {
  test('禁止 0 / 非整数，第二步核对目标与备注，可返回修改，确认后提交并回调刷新', async () => {
    const calls: Array<{ userId: string; amountMicrocredits: number; memo?: string }> = []
    let refreshed = 0
    const view = await mountElement(
      createElement(CreditAdjustDialog, {
        open: true,
        userId: 'u1',
        userName: 'Alice',
        ports: makePorts({
          grantCredits: async (userId, amountMicrocredits, memo) => {
            calls.push({ userId, amountMicrocredits, memo })
            return { ok: true, key: 'u1', revision: null }
          },
        }),
        onClose: () => undefined,
        onSuccess: () => {
          refreshed += 1
        },
      }),
    )
    try {
      const dialog = view.window.document.querySelector('[role="dialog"]') as unknown as HTMLElement
      expect(dialog.textContent).toContain(t('admin.users.creditAdjust.step1'))
      const amount = dialog.querySelector('#credit-adjust-amount') as unknown as HTMLInputElement
      const memo = dialog.querySelector('#credit-adjust-memo') as unknown as HTMLInputElement

      await view.setInputValue(amount, '0')
      await view.click(view.buttonByText(t('admin.users.creditAdjust.confirmToReview'), dialog)!)
      expect(dialog.textContent).toContain(t('admin.users.creditAdjust.error.invalidAmount'))
      await view.setInputValue(amount, '10.5')
      await view.click(view.buttonByText(t('admin.users.creditAdjust.confirmToReview'), dialog)!)
      expect(dialog.textContent).toContain(t('admin.users.creditAdjust.error.invalidAmount'))
      expect(calls).toHaveLength(0)

      await view.setInputValue(amount, '-500')
      await view.setInputValue(memo, '手工扣减')
      await view.click(view.buttonByText(t('admin.users.creditAdjust.confirmToReview'), dialog)!)
      const review = view.window.document.querySelector('[role="dialog"]') as unknown as HTMLElement
      expect(review.textContent).toContain(t('admin.users.creditAdjust.step2'))
      expect(review.textContent).toContain('Alice')
      expect(review.textContent).toContain('-500')
      expect(review.textContent).toContain('手工扣减')

      await view.click(view.buttonByText(t('admin.users.creditAdjust.back'), review)!)
      const back = view.window.document.querySelector('[role="dialog"]') as unknown as HTMLElement
      expect(back.textContent).toContain(t('admin.users.creditAdjust.step1'))
      await view.click(view.buttonByText(t('admin.users.creditAdjust.confirmToReview'), back)!)
      await view.click(view.buttonByText(t('admin.users.creditAdjust.confirm'), view.window.document.querySelector('[role="dialog"]')!)!)
      await view.settle()

      expect(calls).toEqual([{ userId: 'u1', amountMicrocredits: -500, memo: '手工扣减' }])
      expect(refreshed).toBe(1)
      expect(view.window.document.body.textContent).toContain(t('admin.users.creditAdjust.success'))
    } finally {
      await view.cleanup()
    }
  })

  test('失败展示分类化后端 message 且不触发刷新', async () => {
    let refreshed = 0
    const view = await mountElement(
      createElement(CreditAdjustDialog, {
        open: true,
        userId: 'u1',
        ports: makePorts({
          grantCredits: async () => ({ ok: false, kind: 'conflict', message: 'stale revision' }),
        }),
        onClose: () => undefined,
        onSuccess: () => {
          refreshed += 1
        },
      }),
    )
    try {
      const dialog = view.window.document.querySelector('[role="dialog"]') as unknown as HTMLElement
      await view.setInputValue(dialog.querySelector('#credit-adjust-amount') as unknown as HTMLInputElement, '1000')
      await view.click(view.buttonByText(t('admin.users.creditAdjust.confirmToReview'), dialog)!)
      await view.click(view.buttonByText(t('admin.users.creditAdjust.confirm'), view.window.document.querySelector('[role="dialog"]')!)!)
      await view.settle()
      expect(view.window.document.body.textContent).toContain('调额失败（conflict）：stale revision')
      expect(refreshed).toBe(0)
    } finally {
      await view.cleanup()
    }
  })
})
