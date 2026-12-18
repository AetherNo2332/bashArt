import { describe, expect, test } from 'bun:test'
import { makeTask } from './fixtures'
import {
  classifyStatus,
  countByStatus,
  filterByStatus,
  isActive,
  isFailed,
  isRetryBlocked,
} from './status'
import type { TaskStatus } from './types'

describe('状态归并与计数', () => {
  test('进行中：排队 / 运行；终态与取消不计入', () => {
    expect(isActive('queued')).toBe(true)
    expect(isActive('running')).toBe(true)
    expect(isActive('succeeded')).toBe(false)
    expect(isActive('failed')).toBe(false)
    expect(isActive('cancelled')).toBe(false)
  })

  test('classifyStatus 归并到筛选档', () => {
    expect(classifyStatus('queued')).toBe('active')
    expect(classifyStatus('running')).toBe('active')
    expect(classifyStatus('succeeded')).toBe('succeeded')
    expect(classifyStatus('failed')).toBe('failed')
    expect(classifyStatus('cancelled')).toBe('active')
  })

  test('countByStatus：active 汇总排队与运行，all 为总数，各档之和=总数', () => {
    const items = [
      makeTask({ status: 'queued' }),
      makeTask({ status: 'running' }),
      makeTask({ status: 'succeeded' }),
      makeTask({ status: 'failed' }),
      makeTask({ status: 'cancelled' }),
    ]
    const counts = countByStatus(items)
    expect(counts.all).toBe(5)
    expect(counts.active).toBe(3)
    expect(counts.succeeded).toBe(1)
    expect(counts.failed).toBe(1)
    expect(counts.active + counts.succeeded + counts.failed).toBe(counts.all)
  })

  test('filterByStatus 按档保留任务，all 不过滤', () => {
    const items: ReturnType<typeof makeTask>[] = [
      makeTask({ status: 'queued' }),
      makeTask({ status: 'succeeded' }),
      makeTask({ status: 'failed' }),
    ]
    expect(filterByStatus(items, 'active')).toHaveLength(1)
    expect(filterByStatus(items, 'succeeded')).toHaveLength(1)
    expect(filterByStatus(items, 'failed')).toHaveLength(1)
    expect(filterByStatus(items, 'all')).toHaveLength(3)
  })

  test('失败判定与重试阻塞', () => {
    expect(isFailed(makeTask({ status: 'failed' }))).toBe(true)
    expect(isFailed(makeTask({ status: 'running' }))).toBe(false)
    expect(isRetryBlocked('succeeded')).toBe(true)
    expect(isRetryBlocked('cancelled')).toBe(true)
    expect(isRetryBlocked('failed')).toBe(false)
    expect(isRetryBlocked('running')).toBe(false)
  })

  test('status 类型覆盖全部枚举', () => {
    const all: TaskStatus[] = ['queued', 'running', 'succeeded', 'failed', 'cancelled']
    expect(all).toHaveLength(5)
  })
})
