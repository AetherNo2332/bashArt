import { describe, expect, test } from 'bun:test'
import { nextRunning, planBatches, UPLOAD_CONCURRENCY } from './upload-queue'

describe('上传并发调度', () => {
  test('默认并发为 4', () => {
    expect(UPLOAD_CONCURRENCY).toBe(4)
  })

  test('按 4 并发切批：10 项 → 4 / 4 / 2', () => {
    const keys = Array.from({ length: 10 }, (_, i) => `k${i}`)
    const batches = planBatches(keys, UPLOAD_CONCURRENCY)
    expect(batches.map((b) => b.keys)).toEqual([keys.slice(0, 4), keys.slice(4, 8), keys.slice(8, 10)])
  })

  test('队列不足一批时单批返回全部', () => {
    expect(planBatches(['a', 'b'], 4)).toHaveLength(1)
    expect(planBatches([], 4)).toEqual([])
  })

  test('可运行槽位 = 剩余并发容量内的排队项', () => {
    expect(nextRunning(['a', 'b', 'c'], 1, 4)).toEqual(['a', 'b', 'c'])
    expect(nextRunning(['a', 'b', 'c'], 3, 4)).toEqual(['a'])
    expect(nextRunning(['a', 'b'], 4, 4)).toEqual([])
  })
})
