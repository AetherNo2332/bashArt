import type { DramaFailureReason } from './ports'

/**
 * 错误分类不变量：写操作失败 → 机器可读 reason。
 *
 * 拥有的不变量：同一后端错误码恒定映射到同一 reason；未知码归 unknown（不泄漏原始文案）。
 */

/** 后端错误码 → 域内失败分类。 */
const errors = {
  'drama.feature_disabled': 'featureDisabled',
  'drama.denied': 'denied',
  'drama.unauthenticated': 'unauthenticated',
  'drama.conflict': 'conflict',
  'drama.insufficient_balance': 'insufficientBalance',
  'drama.not_found': 'notFound',
  'drama.invalid': 'validation',
  'drama.too_large': 'tooLarge',
  'drama.deferred': 'deferred',
  'drama.unavailable': 'unavailable',
} as const

export function failureReason(error: unknown): DramaFailureReason {
  const code = error && typeof error === 'object' && 'code' in error ? error.code : undefined
  return typeof code === 'string' && Object.hasOwn(errors, code)
    ? errors[code as keyof typeof errors]
    : 'unknown'
}
