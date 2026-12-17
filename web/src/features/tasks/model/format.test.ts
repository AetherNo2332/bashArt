import { describe, expect, test } from 'bun:test'
import { makeTask } from './fixtures'
import {
  formatCredits,
  formatLogTime,
  formatTaskTime,
  progressPercent,
  showsProgress,
} from './format'

describe('展示格式化', () => {
  test('时间戳为 0 / 非法时返回空串，合法时间非空', () => {
    expect(formatTaskTime(0)).toBe('')
    expect(formatTaskTime(Number.NaN)).toBe('')
    expect(formatTaskTime(1_700_000_000_000).length).toBeGreaterThan(0)
    expect(formatLogTime(1_700_000_000_000).length).toBeGreaterThan(0)
  })

  test('积分：null 返回空串，数值四舍五入到两位', () => {
    expect(formatCredits(null)).toBe('')
    expect(formatCredits(12.5)).toBe('12.5')
    expect(formatCredits(10)).toBe('10')
  })

  test('进度百分比夹取到 0–100，不支持进度返回 null', () => {
    expect(progressPercent(makeTask({ progress: 80 }))).toBe(80)
    expect(progressPercent(makeTask({ progress: 140 }))).toBe(100)
    expect(progressPercent(makeTask({ progress: -20 }))).toBe(0)
    expect(progressPercent(makeTask({ progress: null }))).toBeNull()
  })

  test('可展示进度条：进行中且带进度值', () => {
    expect(showsProgress(makeTask({ status: 'running', progress: 60 }))).toBe(true)
    expect(showsProgress(makeTask({ status: 'queued', progress: 10 }))).toBe(true)
    expect(showsProgress(makeTask({ status: 'failed', progress: 40 }))).toBe(false)
    expect(showsProgress(makeTask({ status: 'running', progress: null }))).toBe(false)
  })
})
