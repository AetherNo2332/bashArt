/**
 * 资产运行策略表单的纯求值（无 IO、不重写后端规则）。
 *
 * 口径对齐后端 `capability/assets/policy/internal` 的 Validate / Normalize：
 * - 五个数值叶子（传输超时 / 访问 URL 有效期 / 提供商 URL 有效期 / 非 seekable 缓冲 /
 *   错误体上限）必须落在各自 `[min, max]` 内，`0` 不表示缺省，越界由后端拒为 400；
 * - `recycle_bin_retention_days` 是可空叶子：留空即 `null`（保存时整个字段以 null 下发，
 *   后端按内置默认 30 天填充），显式 `0` 表示「永不清理」，显式值域 `[0, 365]`；
 * - 字段清单与区间 / 默认值 / 可空性来自能力包元数据 `ASSETS_POLICY_FIELDS`，本文件不另写一份。
 * 错误以字段 key + 错误码返回，文案由渲染层按码取 i18n。
 */

import { ASSETS_POLICY_FIELDS, type AssetsPolicyFieldKey } from './assets-policy-fields'
import type { AdminAssetsPolicy } from './types'

export type AssetsPolicyFieldError = 'required' | 'invalid' | 'range'

/** 表单草稿：整数叶子按字符串录入，提交前换算回整数；可空叶子留空表示不下发。 */
export type AssetsPolicyForm = Record<AssetsPolicyFieldKey, string>

export interface AssetsPolicyEvaluation {
  policy: AdminAssetsPolicy | null
  errors: Record<string, AssetsPolicyFieldError>
}

/** 策略文档 → 表单草稿；可空叶子为 null 时回显为空串（留空 = 不下发该字段）。 */
export function policyToForm(policy: AdminAssetsPolicy): AssetsPolicyForm {
  const form = {} as AssetsPolicyForm
  for (const field of ASSETS_POLICY_FIELDS) {
    const value = policy[field.key]
    form[field.key] = value === null ? '' : String(value)
  }
  return form
}

/** 表单草稿 → 后端策略文档；校验失败时 policy 为 null，errors 按字段 key 返回错误码。 */
export function evaluateAssetsPolicyForm(form: AssetsPolicyForm): AssetsPolicyEvaluation {
  const errors: Record<string, AssetsPolicyFieldError> = {}
  const policy: AdminAssetsPolicy = {
    transferTimeoutSeconds: 0,
    accessUrlTtlSeconds: 0,
    providerAccessUrlTtlSeconds: 0,
    nonSeekableBufferMb: 0,
    errorBodyKb: 0,
    recycleBinRetentionDays: null,
  }

  for (const field of ASSETS_POLICY_FIELDS) {
    const raw = form[field.key].trim()
    if (raw === '') {
      // 可空叶子留空 = 不下发该字段（后端按默认填充）；其余叶子必填。
      if (field.nullable) continue
      errors[field.key] = 'required'
      continue
    }
    if (!/^\d+$/.test(raw)) {
      errors[field.key] = 'invalid'
      continue
    }
    const value = Number(raw)
    if (!Number.isSafeInteger(value)) {
      errors[field.key] = 'invalid'
      continue
    }
    if (value < field.min || value > field.max) {
      errors[field.key] = 'range'
      continue
    }
    policy[field.key] = value
  }

  if (Object.keys(errors).length > 0) return { policy: null, errors }
  return { policy, errors }
}
