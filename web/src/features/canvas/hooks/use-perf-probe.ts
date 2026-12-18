import { useEffect, useMemo } from 'react'
import {
  activePerfMetrics,
  disablePerfMetrics,
  enablePerfMetrics,
  type PerfSnapshot,
} from '../model/perf-metrics'

/**
 * 性能探针开关：稀疏开启（设计 §4.8）。
 *
 * 仅当 URL 带 `?canvasPerf=1` 时实例化采集器并开始记录；否则 `activePerfMetrics()`
 * 保持 no-op 单例。不接 RUM、不上报后端。
 *
 * 注：设计原文另提 `localStorage` 标志，但守卫 G4 禁止 `features/**` 触碰 `localStorage`
 * （IO 名册），当前只认 URL 查询串；如需持久开关由集成者以端口方式注入。
 */

export const PERF_PROBE_QUERY_KEY = 'canvasPerf'

export function isPerfProbeRequested(search: string): boolean {
  const value = new URLSearchParams(search).get(PERF_PROBE_QUERY_KEY)
  return value === '1' || value === 'true'
}

export interface PerfProbeApi {
  enabled: boolean
  snapshot(): PerfSnapshot
  reset(): void
}

export function usePerfProbe(): PerfProbeApi {
  const enabled = useMemo(
    () => typeof window !== 'undefined' && isPerfProbeRequested(window.location.search),
    [],
  )

  useEffect(() => {
    if (!enabled) return
    enablePerfMetrics()
    return () => {
      disablePerfMetrics()
    }
  }, [enabled])

  return useMemo(
    () => ({
      enabled,
      snapshot: () => activePerfMetrics().snapshot(),
      reset: () => activePerfMetrics().reset(),
    }),
    [enabled],
  )
}