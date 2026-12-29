import { useEffect, useState } from 'react'
import { resolveActivityAnchor, resolveActivityDurationMs } from '../model/activity-summary'

/**
 * 实时耗时计时 hook：仅在 live=true 且具备合法起点时间戳时启 1s 定时器；
 * 进入完成态或卸载立即清理，并回落到真实的 completedAt - startedAt（缺省返回 null）。
 */
export function useElapsedMs(input: {
  live: boolean
  startedAt?: number
  completedAt?: number
  createdAt?: number
}): number | null {
  const { live, startedAt, completedAt, createdAt } = input
  const anchor = live ? resolveActivityAnchor({ startedAt, createdAt }) : undefined
  const [nowMs, setNowMs] = useState(() => Date.now())

  useEffect(() => {
    if (!live || anchor === undefined) return
    setNowMs(Date.now())
    const timer = globalThis.setInterval(() => {
      setNowMs(Date.now())
    }, 1000)
    return () => {
      globalThis.clearInterval(timer)
    }
  }, [live, anchor])

  return resolveActivityDurationMs(
    {
      startedAt,
      completedAt,
      createdAt,
      streaming: live,
    },
    nowMs,
  )
}
