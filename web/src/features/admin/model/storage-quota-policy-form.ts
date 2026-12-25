/**
 * 存储配额策略表单的纯求值（无 IO、不重写后端规则）。
 *
 * 口径对齐后端 capability/storagequota/policy/internal/logic.go 的 Validate：
 * - 字节型字段（default_base_bytes / daily_upload_bytes / max_upload_bytes / max_user_bytes）非负；
 * - grace_period_days 0..365；max_upload_bytes 不超过 max_user_bytes；
 * - plans：plan_code 必填且不重复，base_bytes 非负；
 * - overrides：user_id 必填且不重复，base_bytes / max_bytes 若设置则非负，且 max_bytes 不低于 base_bytes。
 * 表单以 GB（1024^3 字节）录入，提交前换算回字节；错误以字段 key + 错误码返回，文案由渲染层按码取 i18n。
 */

import type {
  AdminStorageQuotaPolicy,
  AdminStorageQuotaPolicyOverride,
  AdminStorageQuotaPolicyPlan,
} from './types'
import { BYTES_PER_GB } from './grant-form'

/** 超额宽限天数上限（对齐后端 api.MaxGracePeriodDays）。 */
export const POLICY_GRACE_DAYS_MAX = 365

export type StorageQuotaPolicyFieldError =
  | 'required'
  | 'invalid'
  | 'range'
  | 'duplicate'
  | 'maxBelowBase'
  | 'maxUploadExceedsMaxUser'

export interface StorageQuotaPlanDraft {
  planCode: string
  baseGb: string
}

export interface StorageQuotaOverrideDraft {
  userId: string
  baseGb: string
  maxGb: string
}

/** 表单草稿：GB 字段按字符串录入，plans / overrides 为可增删行。 */
export interface StorageQuotaPolicyForm {
  defaultBaseGb: string
  gracePeriodDays: string
  dailyUploadGb: string
  maxUploadGb: string
  maxUserGb: string
  plans: StorageQuotaPlanDraft[]
  overrides: StorageQuotaOverrideDraft[]
}

export interface StorageQuotaPolicyEvaluation {
  policy: AdminStorageQuotaPolicy | null
  errors: Record<string, StorageQuotaPolicyFieldError>
}

/** 字节数 → 可回读的 GB 字符串（除以 2^30 为二进制精确运算；极小值展开为普通小数，避免科学计数法被 parseGb 拒收）。 */
export function formatGb(bytes: number): string {
  const gb = bytes / BYTES_PER_GB
  const text = String(gb)
  if (!text.includes('e') && !text.includes('E')) return text
  return gb.toFixed(30).replace(/\.?0+$/, '')
}

/** GB 字符串 → 字节数；非数字 / 负数 / 溢出返回 null。 */
export function parseGb(raw: string): number | null {
  const text = raw.trim()
  if (!/^\d+(?:\.\d+)?$/.test(text)) return null
  const bytes = Math.round(Number(text) * BYTES_PER_GB)
  if (!Number.isSafeInteger(bytes) || bytes < 0) return null
  return bytes
}

/** 策略文档 → 表单草稿。 */
export function policyToForm(policy: AdminStorageQuotaPolicy): StorageQuotaPolicyForm {
  return {
    defaultBaseGb: formatGb(policy.defaultBaseBytes),
    gracePeriodDays: String(policy.gracePeriodDays),
    dailyUploadGb: formatGb(policy.dailyUploadBytes),
    maxUploadGb: formatGb(policy.maxUploadBytes),
    maxUserGb: formatGb(policy.maxUserBytes),
    plans: policy.plans.map((plan) => ({ planCode: plan.planCode, baseGb: formatGb(plan.baseBytes) })),
    overrides: policy.overrides.map((override) => ({
      userId: override.userId,
      baseGb: override.baseBytes === null ? '' : formatGb(override.baseBytes),
      maxGb: override.maxBytes === null ? '' : formatGb(override.maxBytes),
    })),
  }
}

/** 新建计划档位行的默认草稿。 */
export function emptyPlanDraft(): StorageQuotaPlanDraft {
  return { planCode: '', baseGb: '0' }
}

/** 新建用户覆盖行的默认草稿（容量留空表示不覆盖）。 */
export function emptyOverrideDraft(): StorageQuotaOverrideDraft {
  return { userId: '', baseGb: '', maxGb: '' }
}

function parseBytesField(
  raw: string,
  key: string,
  errors: Record<string, StorageQuotaPolicyFieldError>,
): number | null {
  if (raw.trim() === '') {
    errors[key] = 'required'
    return null
  }
  const bytes = parseGb(raw)
  if (bytes === null) {
    errors[key] = 'invalid'
    return null
  }
  return bytes
}

function parseGraceDays(
  raw: string,
  key: string,
  errors: Record<string, StorageQuotaPolicyFieldError>,
): number | null {
  const text = raw.trim()
  if (text === '') {
    errors[key] = 'required'
    return null
  }
  if (!/^\d+$/.test(text)) {
    errors[key] = 'invalid'
    return null
  }
  const days = Number(text)
  if (days > POLICY_GRACE_DAYS_MAX) {
    errors[key] = 'range'
    return null
  }
  return days
}

/** 表单草稿 → 后端策略文档；校验失败时 policy 为 null，errors 按字段 key 返回错误码。 */
export function evaluatePolicyForm(form: StorageQuotaPolicyForm): StorageQuotaPolicyEvaluation {
  const errors: Record<string, StorageQuotaPolicyFieldError> = {}

  const defaultBaseBytes = parseBytesField(form.defaultBaseGb, 'defaultBaseGb', errors)
  const gracePeriodDays = parseGraceDays(form.gracePeriodDays, 'gracePeriodDays', errors)
  const dailyUploadBytes = parseBytesField(form.dailyUploadGb, 'dailyUploadGb', errors)
  const maxUploadBytes = parseBytesField(form.maxUploadGb, 'maxUploadGb', errors)
  const maxUserBytes = parseBytesField(form.maxUserGb, 'maxUserGb', errors)

  if (maxUploadBytes !== null && maxUserBytes !== null && maxUploadBytes > maxUserBytes) {
    errors['maxUploadGb'] = 'maxUploadExceedsMaxUser'
  }

  const seenPlans = new Set<string>()
  const plans: AdminStorageQuotaPolicyPlan[] = form.plans.map((plan, index) => {
    const code = plan.planCode.trim()
    if (code === '') errors['plans.' + index + '.planCode'] = 'required'
    else if (seenPlans.has(code)) errors['plans.' + index + '.planCode'] = 'duplicate'
    else seenPlans.add(code)
    const baseBytes = parseBytesField(plan.baseGb, 'plans.' + index + '.baseGb', errors)
    return { planCode: code, baseBytes: baseBytes ?? 0 }
  })

  const seenUsers = new Set<string>()
  const overrides: AdminStorageQuotaPolicyOverride[] = form.overrides.map((override, index) => {
    const userId = override.userId.trim()
    if (userId === '') errors['overrides.' + index + '.userId'] = 'required'
    else if (seenUsers.has(userId)) errors['overrides.' + index + '.userId'] = 'duplicate'
    else seenUsers.add(userId)

    const baseBytes =
      override.baseGb.trim() === ''
        ? null
        : parseBytesField(override.baseGb, 'overrides.' + index + '.baseGb', errors)
    const maxBytes =
      override.maxGb.trim() === ''
        ? null
        : parseBytesField(override.maxGb, 'overrides.' + index + '.maxGb', errors)
    if (baseBytes !== null && maxBytes !== null && maxBytes < baseBytes) {
      errors['overrides.' + index + '.maxGb'] = 'maxBelowBase'
    }
    return { userId, baseBytes, maxBytes }
  })

  if (Object.keys(errors).length > 0) return { policy: null, errors }

  return {
    policy: {
      defaultBaseBytes: defaultBaseBytes ?? 0,
      gracePeriodDays: gracePeriodDays ?? 0,
      dailyUploadBytes: dailyUploadBytes ?? 0,
      maxUploadBytes: maxUploadBytes ?? 0,
      maxUserBytes: maxUserBytes ?? 0,
      plans,
      overrides,
    },
    errors,
  }
}
