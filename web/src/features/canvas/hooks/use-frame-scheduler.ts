import { useEffect, useRef } from 'react'
import { activePerfMetrics } from '../model/perf-metrics'

/**
 * 帧调度器：全画布唯一 rAF 循环（共享时钟，不是共享状态；设计 §3.1 / D2）。
 *
 * - `invalidate()` 请求下一帧；同一帧内多次调用只排一次 rAF；
 * - 每帧按注册顺序执行所有 task，记录本轮耗时并上报 `model/perf-metrics.ts`；
 * - 各 job 自己读所属通道（视口位姿 / 手势 live 值 / 文档引用），job 之间不传状态；
 * - 约定（守卫 G17）：`requestAnimationFrame/cancelAnimationFrame` 只允许出现在本文件。
 */

export interface FrameInfo {
  now: number
  delta: number
}

export type FrameTask = (frame: FrameInfo) => void

export interface FrameScheduler {
  /** 请求下一帧；同帧多次调用只排一次 rAF。 */
  invalidate(): void
  register(key: string, task: FrameTask): () => void
  destroy(): void
}

export interface FrameSchedulerOptions {
  raf?: (cb: (t: number) => void) => number
  caf?: (h: number) => void
}

interface SuspensableScheduler extends FrameScheduler {
  /** 取消已挂起的 rAF（不销毁任务表；供卸载/StrictMode 重放使用）。 */
  suspend(): void
}

function nowMs(): number {
  if (typeof performance !== 'undefined' && typeof performance.now === 'function') {
    return performance.now()
  }
  return Date.now()
}

function createScheduler(options: FrameSchedulerOptions = {}): SuspensableScheduler {
  const raf = options.raf ?? ((cb: (t: number) => void) => requestAnimationFrame(cb))
  const caf = options.caf ?? ((handle: number) => cancelAnimationFrame(handle))
  const tasks = new Map<string, FrameTask>()
  let handle: number | null = null
  let destroyed = false
  let lastTime = 0

  const cancelPending = () => {
    if (handle !== null) {
      caf(handle)
      handle = null
    }
  }

  const flush = (time: number) => {
    handle = null
    if (destroyed) return
    const start = nowMs()
    const delta = lastTime === 0 ? 0 : Math.max(0, time - lastTime)
    lastTime = time
    const frame: FrameInfo = { now: time, delta }
    for (const task of [...tasks.values()]) task(frame)
    activePerfMetrics().recordFrame(nowMs() - start)
  }

  return {
    invalidate() {
      if (destroyed || handle !== null) return
      handle = raf(flush)
    },
    register(key, task) {
      if (destroyed) return () => {}
      tasks.set(key, task)
      return () => {
        if (tasks.get(key) === task) tasks.delete(key)
      }
    },
    destroy() {
      if (destroyed) return
      destroyed = true
      tasks.clear()
      cancelPending()
    },
    suspend() {
      cancelPending()
    },
  }
}

export function createFrameScheduler(options?: FrameSchedulerOptions): FrameScheduler {
  return createScheduler(options)
}

let sharedScheduler: SuspensableScheduler | null = null
let sharedUsers = 0

/**
 * 画布内所有钩子共享同一个调度器（一画布一个 rAF 循环）。
 * 最后一个消费者卸载时取消挂起帧；实例本身保留（StrictMode 会 effect 重放，
 * 销毁再重建会让子组件仍持有旧引用），需要显式销毁时用 `destroy()`。
 */
export function useFrameScheduler(): FrameScheduler {
  const ref = useRef<SuspensableScheduler | null>(null)
  if (ref.current === null) {
    if (sharedScheduler === null) sharedScheduler = createScheduler()
    ref.current = sharedScheduler
  }
  const scheduler = ref.current
  useEffect(() => {
    sharedUsers += 1
    return () => {
      sharedUsers = Math.max(0, sharedUsers - 1)
      if (sharedUsers === 0) scheduler.suspend()
    }
  }, [scheduler])
  return scheduler
}