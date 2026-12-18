/**
 * 画布性能度量（纯 TS，无 React/DOM）。
 *
 * 稀疏开启：默认 `activePerfMetrics()` 是 no-op 单例（所有记录函数 O(1) 空转）；
 * 只有探针（`?canvasPerf=1`，见 `hooks/use-perf-probe.ts`）调用 `enablePerfMetrics()`
 * 后才真正保留帧耗时环形缓冲并计算 P50/P95。不接 RUM、不上报后端。
 */

export interface PerfSnapshot {
  frameCount: number
  frameP50: number
  frameP95: number
  longestFrame: number
  minimapDraws: number
  minimapLastMs: number
  scene: { visitedNodes: number; visitedEdges: number; mountedNodes: number; mountedEdges: number }
}

export interface PerfMetrics {
  recordFrame(ms: number): void
  recordMinimap(ms: number): void
  setScene(s: PerfSnapshot['scene']): void
  snapshot(): PerfSnapshot
  reset(): void
}

const DEFAULT_CAPACITY = 240

function emptyScene(): PerfSnapshot['scene'] {
  return { visitedNodes: 0, visitedEdges: 0, mountedNodes: 0, mountedEdges: 0 }
}

function emptySnapshot(): PerfSnapshot {
  return {
    frameCount: 0,
    frameP50: 0,
    frameP95: 0,
    longestFrame: 0,
    minimapDraws: 0,
    minimapLastMs: 0,
    scene: emptyScene(),
  }
}

/** 最近秩百分位：sorted 非空，p ∈ (0, 100]。 */
function percentile(sorted: readonly number[], p: number): number {
  if (sorted.length === 0) return 0
  const rank = Math.ceil((p / 100) * sorted.length)
  const index = Math.min(sorted.length - 1, Math.max(0, rank - 1))
  return sorted[index] ?? 0
}

export function createPerfMetrics(capacity: number = DEFAULT_CAPACITY): PerfMetrics {
  const limit = Math.max(1, Math.floor(capacity))
  const samples = new Array<number>(limit)
  let next = 0
  let count = 0
  let longestFrame = 0
  let minimapDraws = 0
  let minimapLastMs = 0
  let scene = emptyScene()

  return {
    recordFrame(ms) {
      if (!Number.isFinite(ms)) return
      samples[next] = ms
      next = (next + 1) % limit
      count = Math.min(limit, count + 1)
      if (ms > longestFrame) longestFrame = ms
    },
    recordMinimap(ms) {
      minimapDraws += 1
      minimapLastMs = Number.isFinite(ms) ? ms : 0
    },
    setScene(s) {
      scene = { ...s }
    },
    snapshot() {
      const recent = samples.slice(0, count).sort((a, b) => a - b)
      return {
        frameCount: count,
        frameP50: percentile(recent, 50),
        frameP95: percentile(recent, 95),
        longestFrame,
        minimapDraws,
        minimapLastMs,
        scene: { ...scene },
      }
    },
    reset() {
      next = 0
      count = 0
      longestFrame = 0
      minimapDraws = 0
      minimapLastMs = 0
      scene = emptyScene()
    },
  }
}

const NOOP_PERF_METRICS: PerfMetrics = {
  recordFrame() {},
  recordMinimap() {},
  setScene() {},
  snapshot: emptySnapshot,
  reset() {},
}

let activeMetrics: PerfMetrics = NOOP_PERF_METRICS

export function activePerfMetrics(): PerfMetrics {
  return activeMetrics
}

export function enablePerfMetrics(capacity: number = DEFAULT_CAPACITY): PerfMetrics {
  activeMetrics = createPerfMetrics(capacity)
  return activeMetrics
}

export function disablePerfMetrics(): void {
  activeMetrics = NOOP_PERF_METRICS
}