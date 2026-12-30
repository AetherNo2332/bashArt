import { describe, expect, test } from 'bun:test'
import {
  evaluateBonusPolicyForm,
  emptyBonusPolicyForm,
  MAX_BONUS_MICROCREDITS,
  snapshotToForm,
  bonusPolicyToForm,
  type BonusPolicyFieldError,
  type BonusPolicyForm,
} from './affiliate-policy-form'
import type { AdminAffiliateBonusPolicySnapshot } from './types'

/**
 * 赠送策略表单纯求值：积分 ↔ 微积分折算、边界（0 / 上限 / 空串关闭）与分类化错误码。
 * 口径对齐后端 api.MaxBonusMicrocredits；不在前端重算计价规则。
 */

const SNAPSHOT: AdminAffiliateBonusPolicySnapshot = {
  policy: { signupBonusMicrocredits: 2_500_000, checkinBonusMicrocredits: 0 },
  revision: 3,
}

describe('bonusPolicyToForm / snapshotToForm 往返', () => {
  test('微积分 → 积分原文；0 落成空串', () => {
    expect(bonusPolicyToForm(SNAPSHOT.policy)).toEqual({ signupBonus: '2.5', checkinBonus: '' })
    expect(snapshotToForm(SNAPSHOT)).toEqual({ signupBonus: '2.5', checkinBonus: '' })
  })

  test('表单 → 评估 → 策略文档，往返微积分一致', () => {
    const form = bonusPolicyToForm(SNAPSHOT.policy)
    const evaluation = evaluateBonusPolicyForm(form)
    expect(evaluation.policy).toEqual(SNAPSHOT.policy)
    expect(evaluation.errors).toEqual({ signupBonus: undefined, checkinBonus: undefined })
  })
})

describe('evaluateBonusPolicyForm 校验与折算', () => {
  test('空串按 0（关闭赠送）', () => {
    const evaluation = evaluateBonusPolicyForm({ signupBonus: '', checkinBonus: '' })
    expect(evaluation.policy).toEqual({ signupBonusMicrocredits: 0, checkinBonusMicrocredits: 0 })
  })

  test('上限 100 积分（100_000_000 微积分）内合法；6 位小数折算', () => {
    const evaluation = evaluateBonusPolicyForm({
      signupBonus: '100',
      checkinBonus: '0.000001',
    })
    expect(evaluation.policy).toEqual({
      signupBonusMicrocredits: MAX_BONUS_MICROCREDITS,
      checkinBonusMicrocredits: 1,
    })
  })

  test('非法输入分类化：非数字 / 负值 / 超精度 / 超上限，且不产出 payload', () => {
    const cases: Array<[BonusPolicyForm, BonusPolicyForm['signupBonus'], BonusPolicyFieldError]> = [
      [{ signupBonus: 'abc', checkinBonus: '' }, 'abc', 'nan'],
      [{ signupBonus: '-1', checkinBonus: '' }, '-1', 'negative'],
      [{ signupBonus: '1.1234567', checkinBonus: '' }, '1.1234567', 'too_precise'],
      [{ signupBonus: '100.1', checkinBonus: '' }, '100.1', 'out_of_range'],
    ]
    for (const [form, raw, reason] of cases) {
      const evaluation = evaluateBonusPolicyForm(form)
      expect(evaluation.policy).toBeNull()
      expect(evaluation.errors.signupBonus).toBe(reason)
      expect(evaluation.errors.checkinBonus).toBeUndefined()
      expect(raw).toBeDefined()
    }
  })

  test('两个字段同时非法时错误分别落位', () => {
    const evaluation = evaluateBonusPolicyForm({ signupBonus: '-2', checkinBonus: 'xyz' })
    expect(evaluation.policy).toBeNull()
    expect(evaluation.errors.signupBonus).toBe('negative')
    expect(evaluation.errors.checkinBonus).toBe('nan')
  })
})

describe('emptyBonusPolicyForm', () => {
  test('空草稿两档均为空串', () => {
    expect(emptyBonusPolicyForm()).toEqual({ signupBonus: '', checkinBonus: '' })
  })
})
