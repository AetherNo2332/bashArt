/**
 * 推广码会话缓存语义（纯规则）：
 * 老项目在登录/注册会话内保留推广码，随提交带上；不写持久化、不做归属判定。
 */

export const REFERRAL_CODE_MAX_LENGTH = 16

const CODE_PATTERN = /^[A-Za-z0-9_-]+$/

/** 归一化：去首尾空白、转大写；空串归一为 ""。 */
export function normalizeReferralCode(raw: string): string {
  return raw.trim().toUpperCase()
}

export function isReferralCodeValid(code: string): boolean {
  if (code.length === 0) return false
  if (code.length > REFERRAL_CODE_MAX_LENGTH) return false
  return CODE_PATTERN.test(code)
}
