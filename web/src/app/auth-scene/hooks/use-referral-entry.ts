import { useEffect } from 'react'
import { rememberReferralCode } from '../model/referral-session'

/**
 * 挂载时把 URL 上的 `?ref=` 会话级记住（登录 / 注册切换不丢）；空值不落库。
 * 注册成功后的清除由注册表单经 `clearReferralCode` 完成，不在本 hook 内。
 */
export function useReferralEntry(ref: string | null | undefined): void {
  useEffect(() => {
    rememberReferralCode(ref)
  }, [ref])
}
