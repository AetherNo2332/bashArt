import { describe, expect, test } from 'bun:test'
import { evaluateIdentityPolicyForm, policyToForm, type IdentityPolicyForm } from './identity-policy-form'
import { IDENTITY_POLICY_FIELDS } from './identity-policy-fields'
import type { AdminIdentityPolicy } from './types'

const POLICY: AdminIdentityPolicy = {
  registerPerHour: 30,
  emailCodePerHour: 60,
  loginIpPerTenMinutes: 50,
  loginAccountPerTenMinutes: 10,
}

describe('identity.policy 表单求值', () => {
  test('快照 → 表单 → 策略往返不丢字段（0 表示缺省原样保留）', () => {
    const evaluation = evaluateIdentityPolicyForm(policyToForm(POLICY))
    expect(evaluation.errors).toEqual({})
    expect(evaluation.policy).toEqual(POLICY)

    const absent = evaluateIdentityPolicyForm({ ...policyToForm(POLICY), registerPerHour: '0' })
    expect(absent.errors).toEqual({})
    expect(absent.policy?.registerPerHour).toBe(0)
  })

  test('字段清单覆盖能力包元数据的全部叶子（区间 / 默认值随元数据下发）', () => {
    const form = policyToForm(POLICY) as Record<string, string>
    expect(Object.keys(form).sort()).toEqual(IDENTITY_POLICY_FIELDS.map((field) => field.key).sort())
    const loginIp = IDENTITY_POLICY_FIELDS.find((field) => field.key === 'loginIpPerTenMinutes')
    expect(loginIp).toMatchObject({ min: 1, max: 999999, defaultValue: 50 })
  })

  test('空值 / 非整数 / 越界分别报 required / invalid / range，且不产出策略', () => {
    const form: IdentityPolicyForm = {
      ...policyToForm(POLICY),
      registerPerHour: ' ',
      emailCodePerHour: '1.5',
      loginAccountPerTenMinutes: '1000000',
    }
    const evaluation = evaluateIdentityPolicyForm(form)
    expect(evaluation.policy).toBeNull()
    expect(evaluation.errors).toEqual({
      registerPerHour: 'required',
      emailCodePerHour: 'invalid',
      loginAccountPerTenMinutes: 'range',
    })
  })

  test('区间下界 1 与上界 999999 放行、0 与超上界按缺省 / 越界处理', () => {
    const ok = evaluateIdentityPolicyForm({
      ...policyToForm(POLICY),
      registerPerHour: '1',
      emailCodePerHour: '999999',
      loginIpPerTenMinutes: '0',
    })
    expect(ok.errors).toEqual({})
    expect(ok.policy?.registerPerHour).toBe(1)
    expect(ok.policy?.emailCodePerHour).toBe(999999)
    expect(ok.policy?.loginIpPerTenMinutes).toBe(0)
  })
})
