import { describe, expect, test } from 'bun:test'
import { activePerfMetrics, disablePerfMetrics, enablePerfMetrics } from '../model/perf-metrics'
import { createFrameScheduler } from './use-frame-scheduler'
import type { FrameInfo } from './use-frame-scheduler'

function fakeRaf() {
  const pending = new Map<number, (t: number) => void>()
  let nextHandle = 1
  return {
    raf: (cb: (t: number) => void) => {
      const handle = nextHandle
      nextHandle += 1
      pending.set(handle, cb)
      return handle
    },
    caf: (handle: number) => {
      pending.delete(handle)
    },
    flush(time: number) {
      const callbacks = [...pending.values()]
      pending.clear()
      for (const cb of callbacks) cb(time)
    },
    get size() {
      return pending.size
    },
  }
}

describe('frame-scheduler', () => {
  test('同帧多次 invalidate 只排一次 rAF；flush 后再次 invalidate 排下一帧', () => {
    const clock = fakeRaf()
    const scheduler = createFrameScheduler({ raf: clock.raf, caf: clock.caf })
    scheduler.register('a', () => {})
    scheduler.invalidate()
    scheduler.invalidate()
    scheduler.invalidate()
    expect(clock.size).toBe(1)
    clock.flush(16)
    expect(clock.size).toBe(0)
    scheduler.invalidate()
    expect(clock.size).toBe(1)
    scheduler.destroy()
  })

  test('按注册顺序执行任务并传入 now/delta', () => {
    const clock = fakeRaf()
    const scheduler = createFrameScheduler({ raf: clock.raf, caf: clock.caf })
    const frames: FrameInfo[] = []
    const order: string[] = []
    scheduler.register('first', (frame) => {
      order.push('first')
      frames.push(frame)
    })
    scheduler.register('second', () => {
      order.push('second')
    })
    scheduler.invalidate()
    clock.flush(100)
    scheduler.invalidate()
    clock.flush(116)
    expect(order).toEqual(['first', 'second', 'first', 'second'])
    expect(frames[0]).toEqual({ now: 100, delta: 0 })
    expect(frames[1]).toEqual({ now: 116, delta: 16 })
    scheduler.destroy()
  })

  test('退订后任务不再执行；destroy 取消挂起帧并忽略后续 invalidate', () => {
    const clock = fakeRaf()
    const scheduler = createFrameScheduler({ raf: clock.raf, caf: clock.caf })
    let runs = 0
    const off = scheduler.register('a', () => {
      runs += 1
    })
    off()
    scheduler.invalidate()
    clock.flush(16)
    expect(runs).toBe(0)

    scheduler.register('b', () => {
      runs += 1
    })
    scheduler.invalidate()
    expect(clock.size).toBe(1)
    scheduler.destroy()
    expect(clock.size).toBe(0)
    scheduler.invalidate()
    expect(clock.size).toBe(0)
    expect(runs).toBe(0)
  })

  test('每帧上报耗时到 perf-metrics（探针开启时计入 frameCount）', () => {
    const clock = fakeRaf()
    const scheduler = createFrameScheduler({ raf: clock.raf, caf: clock.caf })
    scheduler.register('noop', () => {})
    enablePerfMetrics(10)
    scheduler.invalidate()
    clock.flush(16)
    scheduler.invalidate()
    clock.flush(32)
    const snap = activePerfMetrics().snapshot()
    expect(snap.frameCount).toBe(2)
    expect(snap.longestFrame).toBeGreaterThanOrEqual(0)
    disablePerfMetrics()
    scheduler.destroy()
  })
})