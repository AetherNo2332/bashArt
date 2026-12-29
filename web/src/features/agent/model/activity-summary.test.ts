import { describe, expect, test } from 'bun:test'
import {
  formatDurationParts,
  hasActivityFailure,
  hasMeasuredActivityDuration,
  latestToolSummary,
  resolveActivityDurationMs,
  resolveActivityExpanded,
  shouldShowActivityBlock,
  summarizeToolCategories,
} from './activity-summary'

describe('activity-summary', () => {
  test('进行态按 startedAt（缺省回退 createdAt）计算耗时，无合法时间戳返回 null', () => {
    expect(
      resolveActivityDurationMs({ streaming: true, startedAt: 10_000, createdAt: 9_000 }, 22_400),
    ).toBe(12_400)
    expect(
      resolveActivityDurationMs({ streaming: true, createdAt: 10_000 }, 15_000),
    ).toBe(5_000)
    expect(
      resolveActivityDurationMs({ streaming: true, createdAt: 0 }, 15_000),
    ).toBeNull()
  })

  test('完成态仅在 startedAt 与 completedAt 同时合法且有序时返回耗时，绝不伪造', () => {
    expect(hasMeasuredActivityDuration({ startedAt: 10_000, completedAt: 30_000 })).toBe(true)
    expect(resolveActivityDurationMs({ streaming: false, startedAt: 10_000, completedAt: 30_000 }, 99_000)).toBe(20_000)
    expect(resolveActivityDurationMs({ streaming: false, startedAt: 10_000 }, 99_000)).toBeNull()
    expect(resolveActivityDurationMs({ streaming: false, completedAt: 30_000 }, 99_000)).toBeNull()
    expect(resolveActivityDurationMs({ streaming: false, startedAt: 30_000, completedAt: 10_000 }, 99_000)).toBeNull()
  })

  test('formatDurationParts 区分秒与分秒', () => {
    expect(formatDurationParts(0)).toEqual({ unit: 'seconds', seconds: 0 })
    expect(formatDurationParts(12_900)).toEqual({ unit: 'seconds', seconds: 12 })
    expect(formatDurationParts(65_000)).toEqual({ unit: 'minutes', minutes: 1, seconds: 5 })
  })

  test('summarizeToolCategories 去重保序，latestToolSummary 取最新非空摘要', () => {
    const tools = [
      { id: '1', toolName: 'canvas_read', status: 'done' as const, summary: '读取画布' },
      { id: '2', toolName: 'vision_read', status: 'done' as const, summary: '查看参考图' },
      { id: '3', toolName: 'list_nodes', status: 'running' as const, summary: '' },
    ]
    expect(summarizeToolCategories(tools)).toEqual(['read', 'vision'])
    expect(latestToolSummary(tools)).toBe('list_nodes')
    expect(hasActivityFailure(tools)).toBe(false)
    expect(hasActivityFailure([...tools, { id: '4', toolName: 'x', status: 'rejected' }])).toBe(true)
  })

  test('shouldShowActivityBlock 与 resolveActivityExpanded 遵守状态机', () => {
    expect(shouldShowActivityBlock({ streaming: true, reasoning: [], toolCalls: [] })).toBe(true)
    expect(shouldShowActivityBlock({ streaming: false, reasoning: [], toolCalls: [] })).toBe(false)
    expect(
      shouldShowActivityBlock({
        streaming: false,
        reasoning: [],
        toolCalls: [],
        startedAt: 1_000,
        completedAt: 5_000,
      }),
    ).toBe(true)

    expect(resolveActivityExpanded(true, false, null)).toBe(false)
    expect(resolveActivityExpanded(true, true, null)).toBe(true)
    expect(resolveActivityExpanded(true, true, false)).toBe(false)
    expect(resolveActivityExpanded(false, true, null)).toBe(false)
    expect(resolveActivityExpanded(false, true, true)).toBe(true)
  })
})
