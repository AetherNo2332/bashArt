/**
 * 身份运行策略表单的纯求值（无 IO、不重写后端规则）。
 *
 * 口径对齐后端 identity.policy 的校验与归一化：
 * - 每个叶子都是整数，`0` 表示缺省（保存后由后端按内置默认值填充，前端不擅自替换）；
 * - 非 0 值必须落在 1..999999 区间内（四个叶子同区间）；
 * - 字段清单与区间 / 默认值来自能力包元数据 `IDENTITY_POLICY_FIELDS`，本文件不另写一份。
 * 错误以字段 key + 错误码返回，文案由渲染层按码取 i18n。
 */

import { IDENTITY_POLICY_FIELDS, type IdentityPolicyFieldKey } from './identity-policy-fields'
import type { AdminIdentityPolicy } from './types'

export type IdentityPolicyFieldError = 'required' | 'invalid' | 'range'

/** 表单草稿：整数叶子按字符串录入，提交前换算回整数。 */
export type IdentityPolicyForm = Record<IdentityPolicyFieldKey, string>

export interface IdentityPolicyEvaluation {
  policy: AdminIdentityPolicy | null
  errors: Record<string, IdentityPolicyFieldError>
}

/** 策略文档 → 表单草稿。 */
export function policyToForm(policy: AdminIdentityPolicy): IdentityPolicyForm {
  const form = {} as IdentityPolicyForm
  for (const field of IDENTITY_POLICY_FIELDS) form[field.key] = String(policy[field.key])
  return form
}

/** 表单草稿 → 后端策略文档；校验失败时 policy 为 null，errors 按字段 key 返回错误码。 */
export function evaluateIdentityPolicyForm(form: IdentityPolicyForm): IdentityPolicyEvaluation {
  const errors: Record<string, IdentityPolicyFieldError> = {}
  const policy = {} as AdminIdentityPolicy

  const fail = (key: IdentityPolicyFieldKey, code: IdentityPolicyFieldError): void => {
    errors[key] = code
    policy[key] = 0
  }

  for (const field of IDENTITY_POLICY_FIELDS) {
    const raw = form[field.key].trim()
    if (raw === '') {
      fail(field.key, 'required')
      continue
    }
    if (!/^\d+$/.test(raw)) {
      fail(field.key, 'invalid')
      continue
    }
    const value = Number(raw)
    if (!Number.isSafeInteger(value)) {
      fail(field.key, 'invalid')
      continue
    }
    // 0 表示缺省；其余值必须落在后端允许区间内，越界不提交。
    if (value !== 0 && (value < field.min || value > field.max)) {
      fail(field.key, 'range')
      continue
    }
    policy[field.key] = value
  }

  if (Object.keys(errors).length > 0) return { policy: null, errors }
  return { policy, errors }
}
