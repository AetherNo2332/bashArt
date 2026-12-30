import { describe, expect, test } from 'bun:test'
import { makeTask } from './fixtures'
import {
  cancelGateAllowed,
  classifyStatus,
  countByStatus,
  filterByStatus,
  isActive,
  isFailed,
  isRetryBlocked,
  rescueGateAvailability,
  retryGateAvailability,
} from './status'
import type { TaskMedia, TaskStatus } from './types'

describe('状态归并与计数', () => {
  test('进行中：排队 / 运行；终态与取消不计入', () => {
    expect(isActive('queued')).toBe(true)
    expect(isActive('running')).toBe(true)
    expect(isActive('succeeded')).toBe(false)
    expect(isActive('failed')).toBe(false)
    expect(isActive('cancelled')).toBe(false)
  })

  test('classifyStatus 归并到筛选档：取消单独成档', () => {
    expect(classifyStatus('queued')).toBe('active')
    expect(classifyStatus('running')).toBe('active')
    expect(classifyStatus('succeeded')).toBe('succeeded')
    expect(classifyStatus('failed')).toBe('failed')
    expect(classifyStatus('cancelled')).toBe('cancelled')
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
    expect(counts.active).toBe(2)
    expect(counts.succeeded).toBe(1)
    expect(counts.failed).toBe(1)
    expect(counts.cancelled).toBe(1)
    expect(counts.active + counts.succeeded + counts.failed + counts.cancelled).toBe(counts.all)
  })

  test('filterByStatus 按档保留任务，all 不过滤', () => {
    const items: ReturnType<typeof makeTask>[] = [
      makeTask({ status: 'queued' }),
      makeTask({ status: 'succeeded' }),
      makeTask({ status: 'failed' }),
      makeTask({ status: 'cancelled' }),
    ]
    expect(filterByStatus(items, 'active')).toHaveLength(1)
    expect(filterByStatus(items, 'succeeded')).toHaveLength(1)
    expect(filterByStatus(items, 'failed')).toHaveLength(1)
    expect(filterByStatus(items, 'cancelled')).toHaveLength(1)
    expect(filterByStatus(items, 'all')).toHaveLength(4)
  })

  test('失败判定与状态层重试阻塞（failed / cancelled 可进入授权门禁）', () => {
    expect(isFailed(makeTask({ status: 'failed' }))).toBe(true)
    expect(isFailed(makeTask({ status: 'running' }))).toBe(false)
    expect(isRetryBlocked('succeeded')).toBe(true)
    expect(isRetryBlocked('queued')).toBe(true)
    expect(isRetryBlocked('running')).toBe(true)
    expect(isRetryBlocked('failed')).toBe(false)
    expect(isRetryBlocked('cancelled')).toBe(false)
  })

  test('status 类型覆盖全部枚举', () => {
    const all: TaskStatus[] = ['queued', 'running', 'succeeded', 'failed', 'cancelled']
    expect(all).toHaveLength(5)
  })
})

describe('按快照 actions 裁决门禁按钮', () => {
  test('详情快照 actions 存在时以服务端提示为准，不按状态二次判断', () => {
    const refunded = makeTask({
      status: 'failed',
      actions: [{ name: 'retry', enabled: false, reason: 'refunded work requires a new submission' }],
    })
    expect(retryGateAvailability(refunded)).toEqual({
      allowed: false,
      reason: 'refunded work requires a new submission',
    })

    const cancelledAllowed = makeTask({
      status: 'cancelled',
      actions: [{ name: 'retry', enabled: true, reason: null }],
    })
    expect(retryGateAvailability(cancelledAllowed)).toEqual({ allowed: true, reason: null })

    const unbilled = makeTask({
      status: 'cancelled',
      actions: [{ name: 'retry', enabled: false, reason: 'control lease carries no billing order' }],
    })
    expect(retryGateAvailability(unbilled).allowed).toBe(false)
    expect(retryGateAvailability(unbilled).reason).toBe('control lease carries no billing order')
  })

  test('列表行没有 actions 时按状态保守判断（最终仍由后端门禁裁决）', () => {
    expect(retryGateAvailability(makeTask({ status: 'failed' })).allowed).toBe(true)
    expect(retryGateAvailability(makeTask({ status: 'cancelled' })).allowed).toBe(true)
    expect(retryGateAvailability(makeTask({ status: 'succeeded' })).allowed).toBe(false)
    expect(retryGateAvailability(makeTask({ status: 'running' })).allowed).toBe(false)
  })

  test('取消门禁：列表按 active，详情以 actions 提示为准', () => {
    expect(cancelGateAllowed(makeTask({ status: 'queued' }))).toBe(true)
    expect(cancelGateAllowed(makeTask({ status: 'running' }))).toBe(true)
    expect(cancelGateAllowed(makeTask({ status: 'failed' }))).toBe(false)
    expect(
      cancelGateAllowed(
        makeTask({ status: 'running', actions: [{ name: 'cancel', enabled: true, reason: null }] }),
      ),
    ).toBe(true)
    expect(
      cancelGateAllowed(
        makeTask({ status: 'running', actions: [{ name: 'cancel', enabled: false, reason: null }] }),
      ),
    ).toBe(false)
  })
})

describe('重存门禁（前端保守判断，资格由后端裁决）', () => {
  const media: TaskMedia[] = [{ mediaId: 'res-1', kind: 'image', url: '', thumbUrl: '', width: null, height: null, durationMillis: null, label: 'out.png', role: 'output' }]

  test('failed 且快照含产物 → 允许；其余状态或无产物 → 阻塞', () => {
    expect(rescueGateAvailability(makeTask({ status: 'failed', media })).allowed).toBe(true)
    expect(rescueGateAvailability(makeTask({ status: 'failed' })).allowed).toBe(false)
    expect(rescueGateAvailability(makeTask({ status: 'running', media })).allowed).toBe(false)
    expect(rescueGateAvailability(makeTask({ status: 'succeeded', media })).allowed).toBe(false)
  })
})
