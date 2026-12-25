import { describe, expect, test } from 'bun:test'
import { BYTES_PER_GB } from './grant-form'
import {
  POLICY_GRACE_DAYS_MAX,
  emptyOverrideDraft,
  evaluatePolicyForm,
  formatGb,
  parseGb,
  policyToForm,
  type StorageQuotaPolicyForm,
} from './storage-quota-policy-form'
import type { AdminStorageQuotaPolicy } from './types'

const POLICY: AdminStorageQuotaPolicy = {
  defaultBaseBytes: 2 * BYTES_PER_GB,
  gracePeriodDays: 7,
  dailyUploadBytes: 10 * BYTES_PER_GB,
  maxUploadBytes: 1 * BYTES_PER_GB,
  maxUserBytes: 100 * BYTES_PER_GB,
  plans: [{ planCode: 'pro', baseBytes: 20 * BYTES_PER_GB }],
  overrides: [
    { userId: 'u1', baseBytes: 5 * BYTES_PER_GB, maxBytes: null },
    { userId: 'u2', baseBytes: null, maxBytes: 50 * BYTES_PER_GB },
  ],
}

function formOf(policy: AdminStorageQuotaPolicy): StorageQuotaPolicyForm {
  return policyToForm(policy)
}

describe('storage-quota 策略表单求值', () => {
  test('快照 → 表单 → 策略往返保持字节与空容量覆盖（null 不被当成 0）', () => {
    const evaluation = evaluatePolicyForm(formOf(POLICY))
    expect(evaluation.errors).toEqual({})
    expect(evaluation.policy).toEqual(POLICY)
    expect(evaluation.policy?.overrides).toEqual([
      { userId: 'u1', baseBytes: 5 * BYTES_PER_GB, maxBytes: null },
      { userId: 'u2', baseBytes: null, maxBytes: 50 * BYTES_PER_GB },
    ])
  })

  test('小数 GB 精确换算回字节', () => {
    expect(parseGb('1.5')).toBe(1.5 * BYTES_PER_GB)
    expect(formatGb(1.5 * BYTES_PER_GB)).toBe('1.5')
  })

  test('极小字节数格式化为普通小数，可被 parseGb 无损回读（不落科学计数法）', () => {
    for (const bytes of [1, 512, 1024, 1536]) {
      const text = formatGb(bytes)
      expect(text).not.toMatch(/e/i)
      expect(parseGb(text)).toBe(bytes)
    }
  })

  test('对齐后端校验：宽限天数越界、单次上传超单用户上限、计划代码重复、覆盖上限低于基础容量', () => {
    const form = formOf(POLICY)
    form.gracePeriodDays = String(POLICY_GRACE_DAYS_MAX + 1)
    form.maxUploadGb = '200'
    form.plans = [
      { planCode: 'pro', baseGb: '20' },
      { planCode: ' pro ', baseGb: '30' },
    ]
    form.overrides = [
      { userId: 'u1', baseGb: '10', maxGb: '5' },
      { userId: ' u1 ', baseGb: '', maxGb: '' },
    ]
    const evaluation = evaluatePolicyForm(form)
    expect(evaluation.policy).toBeNull()
    expect(evaluation.errors).toEqual({
      gracePeriodDays: 'range',
      maxUploadGb: 'maxUploadExceedsMaxUser',
      'plans.1.planCode': 'duplicate',
      'overrides.0.maxGb': 'maxBelowBase',
      'overrides.1.userId': 'duplicate',
    })
  })

  test('非法数字与必填为空按字段报错', () => {
    const form = formOf(POLICY)
    form.defaultBaseGb = ''
    form.dailyUploadGb = '-1'
    form.overrides = [emptyOverrideDraft()]
    const evaluation = evaluatePolicyForm(form)
    expect(evaluation.errors['defaultBaseGb']).toBe('required')
    expect(evaluation.errors['dailyUploadGb']).toBe('invalid')
    expect(evaluation.errors['overrides.0.userId']).toBe('required')
  })
})
