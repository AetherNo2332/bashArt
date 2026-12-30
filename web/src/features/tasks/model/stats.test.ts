import { describe, expect, test } from 'bun:test'
import { makeTask } from './fixtures'
import { summarizeTasks } from './stats'

const NOW = new Date(1_700_000_000_000)

describe('summarizeTasks 本地分桶', () => {
  test('空集合各桶为 0', () => {
    expect(summarizeTasks([], NOW)).toEqual({ today: 0, active: 0, succeeded: 0, failed: 0 })
  })

  test('进行中 / 已完成 / 失败归并；取消计入失败（对齐老仓口径）', () => {
    const items = [
      makeTask({ status: 'queued' }),
      makeTask({ status: 'running' }),
      makeTask({ status: 'succeeded' }),
      makeTask({ status: 'failed' }),
      makeTask({ status: 'cancelled' }),
    ]
    expect(summarizeTasks(items, NOW)).toEqual({ today: 5, active: 2, succeeded: 1, failed: 2 })
  })

  test('今日按本地日界：昨天创建不计入今日', () => {
    const todayTask = makeTask({ id: 't-1', status: 'running', createdAt: NOW.getTime() })
    const yesterday = makeTask({ id: 't-2', status: 'succeeded', createdAt: NOW.getTime() - 86_400_000 })
    expect(summarizeTasks([todayTask, yesterday], NOW).today).toBe(1)
  })

  test('非法 / 空时间戳不计入今日', () => {
    const items = [
      makeTask({ id: 't-1', createdAt: 0 }),
      makeTask({ id: 't-2', createdAt: NaN }),
    ]
    expect(summarizeTasks(items, NOW).today).toBe(0)
  })
})
