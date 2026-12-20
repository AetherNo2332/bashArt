/**
 * 推广码会话缓存（仿旧 auth-entry；app 层允许 sessionStorage）。
 *
 * 从 `?ref=` 进入后会话级记住，登录 / 注册切换不丢；注册成功后清除。
 * 归一口径与后端 `NormalizeCode` 一致（小写）；归一与校验单一真源在 `capabilities/affiliate`。
 */

import { normalizeReferralCode } from './referral'

const STORAGE_KEY = 'bashart:referral-code'

function readStorage(): Storage | null {
  return typeof window === 'undefined' ? null : window.sessionStorage
}

/** 记住推广码；空串等价清除。 */
export function rememberReferralCode(raw: string | null | undefined): void {
  const storage = readStorage()
  if (!storage) return
  const code = normalizeReferralCode(raw ?? '')
  if (code) storage.setItem(STORAGE_KEY, code)
  else storage.removeItem(STORAGE_KEY)
}

/** 读取会话级推广码；未记住时返回空串。 */
export function readReferralCode(): string {
  const storage = readStorage()
  return storage?.getItem(STORAGE_KEY)?.trim() ?? ''
}

/** 注册成功后清除会话级推广码。 */
export function clearReferralCode(): void {
  const storage = readStorage()
  if (!storage) return
  storage.removeItem(STORAGE_KEY)
}
