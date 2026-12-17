import { useEffect, useState } from 'react'
import { nextRemaining } from '../model/rules'

export interface VerificationCountdown {
  /** 剩余倒计时（秒）；0 表示可重发。 */
  remaining: number
  active: boolean
  start: (seconds: number) => void
  clear: () => void
}

/**
 * 验证码倒计时：秒级递减，下限 0；重发/限流由调用方传入秒数启动。
 * 纯时钟副作用，不触碰存储与网络。
 */
export function useVerificationCountdown(initial = 0): VerificationCountdown {
  const [remaining, setRemaining] = useState(initial)

  useEffect(() => {
    if (remaining <= 0) return
    const interval = setInterval(() => setRemaining((current) => nextRemaining(current)), 1000)
    return () => clearInterval(interval)
  }, [remaining > 0])

  const start = (seconds: number) => setRemaining(Math.max(0, seconds))
  const clear = () => setRemaining(0)

  return { remaining, active: remaining > 0, start, clear }
}
