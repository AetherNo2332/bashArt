import { describe, expect, test } from 'bun:test'
import { evaluateAssetsPolicyForm, policyToForm, type AssetsPolicyForm } from './assets-policy-form'
import { ASSETS_POLICY_FIELDS } from './assets-policy-fields'
import type { AdminAssetsPolicy } from './types'

const POLICY: AdminAssetsPolicy = {
  transferTimeoutSeconds: 120,
  accessUrlTtlSeconds: 14_400,
  providerAccessUrlTtlSeconds: 14_400,
  nonSeekableBufferMb: 64,
  errorBodyKb: 1,
  recycleBinRetentionDays: 30,
}

describe('assets.policy 表单求值', () => {
  test('快照 → 表单 → 策略往返不丢字段', () => {
    const evaluation = evaluateAssetsPolicyForm(policyToForm(POLICY))
    expect(evaluation.errors).toEqual({})
    expect(evaluation.policy).toEqual(POLICY)
  })

  test('可空叶子：null 回显为空串，留空求值为 null（不下发），显式 0 求值为 0（永不清理）', () => {
    const absent = policyToForm({ ...POLICY, recycleBinRetentionDays: null })
    expect(absent.recycleBinRetentionDays).toBe('')
    const kept = evaluateAssetsPolicyForm(absent)
    expect(kept.errors).toEqual({})
    expect(kept.policy?.recycleBinRetentionDays).toBeNull()

    const zero = evaluateAssetsPolicyForm({ ...policyToForm(POLICY), recycleBinRetentionDays: '0' })
    expect(zero.errors).toEqual({})
    expect(zero.policy?.recycleBinRetentionDays).toBe(0)

    const upper = evaluateAssetsPolicyForm({ ...policyToForm(POLICY), recycleBinRetentionDays: '365' })
    expect(upper.errors).toEqual({})
    expect(upper.policy?.recycleBinRetentionDays).toBe(365)
  })

  test('字段清单覆盖能力包元数据的全部叶子（区间 / 默认值 / 可空性随元数据下发）', () => {
    const form = policyToForm(POLICY) as Record<string, string>
    expect(Object.keys(form).sort()).toEqual(ASSETS_POLICY_FIELDS.map((field) => field.key).sort())
    expect(ASSETS_POLICY_FIELDS.find((field) => field.key === 'transferTimeoutSeconds')).toMatchObject({
      min: 10,
      max: 3600,
      defaultValue: 120,
      nullable: false,
    })
    expect(ASSETS_POLICY_FIELDS.find((field) => field.key === 'recycleBinRetentionDays')).toMatchObject({
      min: 0,
      max: 365,
      defaultValue: 30,
      nullable: true,
    })
  })

  test('非可空叶子留空 / 非整数 / 越界分别报 required / invalid / range，且不产出策略', () => {
    const form: AssetsPolicyForm = {
      ...policyToForm(POLICY),
      transferTimeoutSeconds: ' ',
      accessUrlTtlSeconds: '1.5',
      nonSeekableBufferMb: '1000',
    }
    const evaluation = evaluateAssetsPolicyForm(form)
    expect(evaluation.policy).toBeNull()
    expect(evaluation.errors).toEqual({
      transferTimeoutSeconds: 'required',
      accessUrlTtlSeconds: 'invalid',
      nonSeekableBufferMb: 'range',
    })
  })

  test('五个数值叶子的 0 不再表示缺省：低于下界按越界处理', () => {
    const evaluation = evaluateAssetsPolicyForm({
      ...policyToForm(POLICY),
      transferTimeoutSeconds: '0',
      providerAccessUrlTtlSeconds: '299',
      errorBodyKb: '1025',
    })
    expect(evaluation.policy).toBeNull()
    expect(evaluation.errors).toEqual({
      transferTimeoutSeconds: 'range',
      providerAccessUrlTtlSeconds: 'range',
      errorBodyKb: 'range',
    })
  })

  test('区间上下界放行', () => {
    const ok = evaluateAssetsPolicyForm({
      ...policyToForm(POLICY),
      transferTimeoutSeconds: '10',
      accessUrlTtlSeconds: '86400',
      providerAccessUrlTtlSeconds: '300',
      nonSeekableBufferMb: '999',
      errorBodyKb: '1024',
    })
    expect(ok.errors).toEqual({})
    expect(ok.policy).toEqual({
      transferTimeoutSeconds: 10,
      accessUrlTtlSeconds: 86_400,
      providerAccessUrlTtlSeconds: 300,
      nonSeekableBufferMb: 999,
      errorBodyKb: 1024,
      recycleBinRetentionDays: 30,
    })
  })
})
