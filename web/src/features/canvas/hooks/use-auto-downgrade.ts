import { useEffect, useRef } from 'react'
import { activePerfMetrics } from '../model/perf-metrics'
import { useCanvasStore } from '../model/store'
import { createDowngradeTracker, nextLowerMode, trackDowngradeFrame } from '../model/store-ui'
import type { FrameScheduler } from './use-frame-scheduler'

/**
 * 自动降级（设计 §7）：挂在共享调度器的帧任务里，读 perf-metrics 的滑动窗口 P95；
 * 连续超阈达到规则帧数 → 经 store-ui 唯一写入口降一档。
 *
 * 放在 hook 层而不是 ui 层：`ui/` 不得直接取 model 写函数（守卫 G16）。
 * 手动切换（reason `manual`）后由 store 的 `performanceManualLocked` 锁定，本会话不再自动改回。
 */
export const PERF_DOWNGRADE_TASK = 'perf-downgrade'

export function useAutoDowngrade(scheduler: FrameScheduler): void {
  const trackerRef = useRef(createDowngradeTracker())
  useEffect(() => {
    const evaluate = () => {
      const state = useCanvasStore.getState()
      if (state.performanceManualLocked) return
      const frameP95 = activePerfMetrics().snapshot().frameP95
      if (trackDowngradeFrame(trackerRef.current, frameP95) === 'downgrade') {
        state.setPerformanceMode(nextLowerMode(state.performanceMode), 'degraded_p95')
      }
    }
    return scheduler.register(PERF_DOWNGRADE_TASK, evaluate)
  }, [scheduler])
}