import { describe, expect, test } from 'bun:test'
import { RESULT_KIND_OPERATIONS } from './payment-enums'
import { RECONCILIATION_KIND_OPTIONS, reconciliationKindOption } from './reconciliation-kind'

describe('对账明细结果词表（D-4）', () => {
  test('选项值与生成物 RESULT_KIND_OPERATIONS 一一对应，顺序一致', () => {
    expect(RECONCILIATION_KIND_OPTIONS.map((option) => option.value)).toEqual([
      ...RESULT_KIND_OPERATIONS,
    ])
  })

  test('生成物每个取值都登记了文案 key 与徽章色', () => {
    for (const option of RECONCILIATION_KIND_OPTIONS) {
      expect(option.labelKey).toBeTruthy()
      expect(option.tone).toBeTruthy()
    }
  })

  test('词表外取值返回 null，由调用方原样展示', () => {
    expect(reconciliationKindOption('recovered')).toBeNull()
    expect(reconciliationKindOption('unknown')).toBeNull()
  })

  test('已知结果值命中词表项', () => {
    expect(reconciliationKindOption('matched')?.labelKey).toBe(
      'admin.reconciliation.result.matched',
    )
    expect(reconciliationKindOption('amount_mismatch')?.tone).toBe('danger')
  })
})
