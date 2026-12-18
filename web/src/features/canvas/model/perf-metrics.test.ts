import { describe, expect, test } from 'bun:test'
import {
  activePerfMetrics,
  createPerfMetrics,
  disablePerfMetrics,
  enablePerfMetrics,
} from './perf-metrics'

describe('perf-metrics', () => {
  test('空快照全 0', () => {
    const metrics = createPerfMetrics()
    expect(metrics.snapshot()).toEqual({
      frameCount: 0,
      frameP50: 0,
      frameP95: 0,
      longestFrame: 0,
      minimapDraws: 0,
      minimapLastMs: 0,
      scene: { visitedNodes: 0, visitedEdges: 0, mountedNodes: 0, mountedEdges: 0 },
    })
  })

  test('帧耗时 P50/P95/longest：最近秩百分位', () => {
    const metrics = createPerfMetrics(200)
    for (let i = 1; i <= 100; i += 1) metrics.recordFrame(i)
    const snap = metrics.snapshot()
    expect(snap.frameCount).toBe(100)
    expect(snap.frameP50).toBe(50)
    expect(snap.frameP95).toBe(95)
    expect(snap.longestFrame).toBe(100)
  })

  test('环形缓冲只保留最近 capacity 条样本', () => {
    const metrics = createPerfMetrics(3)
    for (const ms of [100, 1, 2, 3, 4]) metrics.recordFrame(ms)
    const snap = metrics.snapshot()
    expect(snap.frameCount).toBe(3)
    expect(snap.frameP50).toBe(3)
    expect(snap.longestFrame).toBe(100)
  })

  test('小地图次数/最近耗时与场景计数独立记录；reset 清零', () => {
    const metrics = createPerfMetrics()
    metrics.recordMinimap(1.5)
    metrics.recordMinimap(2.5)
    metrics.setScene({ visitedNodes: 10, visitedEdges: 20, mountedNodes: 5, mountedEdges: 8 })
    const snap = metrics.snapshot()
    expect(snap.minimapDraws).toBe(2)
    expect(snap.minimapLastMs).toBe(2.5)
    expect(snap.scene).toEqual({ visitedNodes: 10, visitedEdges: 20, mountedNodes: 5, mountedEdges: 8 })

    metrics.reset()
    expect(metrics.snapshot().minimapDraws).toBe(0)
    expect(metrics.snapshot().frameCount).toBe(0)
    expect(metrics.snapshot().scene.visitedNodes).toBe(0)
  })

  test('默认单例是 no-op；enable 后采集、disable 后回到 no-op', () => {
    disablePerfMetrics()
    activePerfMetrics().recordFrame(12)
    expect(activePerfMetrics().snapshot().frameCount).toBe(0)

    enablePerfMetrics(10)
    activePerfMetrics().recordFrame(4)
    activePerfMetrics().recordFrame(8)
    expect(activePerfMetrics().snapshot().frameCount).toBe(2)
    expect(activePerfMetrics().snapshot().longestFrame).toBe(8)

    disablePerfMetrics()
    expect(activePerfMetrics().snapshot().frameCount).toBe(0)
  })
})