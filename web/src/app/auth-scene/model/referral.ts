/**
 * 推广码会话缓存语义（纯规则，单一真源在 `capabilities/affiliate`）。
 *
 * 这里只做门面再导出，不保留第二份实现；归一口径与后端
 * `NormalizeCode = strings.ToLower(strings.TrimSpace(code))` 一致（小写）。
 */
export {
  REFERRAL_CODE_MAX_LENGTH,
  isReferralCodeValid,
  normalizeReferralCode,
} from '@/capabilities/affiliate'