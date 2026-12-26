/**
 * 调用日志恢复幂等键生成（纯助手，不依赖 crypto / 浏览器 API）。
 */

/** 键总长上限；前缀超长时截断前缀，时间 + 随机后缀必须保留。 */
const MAX_KEY_LENGTH = 160

/** 前缀 trim 后为空时的回退前缀。 */
const FALLBACK_PREFIX = 'recover'

/** 时间 + 随机后缀（base36），保证两次调用不同。 */
function randomSuffix(): string {
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`
}

/**
 * 生成恢复操作幂等键：`<前缀>-<时间>-<随机段>`。
 * 前缀 trim 后为空回退 `recover`；总长不超过 160 字符，超长只截断前缀、保留后缀。
 */
export function newCallLogRecoveryIdempotencyKey(prefix: string): string {
  const trimmed = prefix.trim()
  const base = trimmed === '' ? FALLBACK_PREFIX : trimmed
  const suffix = randomSuffix()
  const maxPrefixLength = MAX_KEY_LENGTH - suffix.length - 1
  const safePrefix = base.length > maxPrefixLength ? base.slice(0, maxPrefixLength) : base
  return `${safePrefix}-${suffix}`
}
