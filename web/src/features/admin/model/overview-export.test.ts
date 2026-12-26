import { describe, expect, test } from 'bun:test'
import { buildOverviewCsv, OVERVIEW_EXPORT_MAX_ROWS } from './overview-export'
import type { AnalyticsOverview } from './types'

const EXPECTED_HEADER = [
  'section',
  'window_from',
  'window_to',
  'day',
  'model',
  'capability',
  'user_id',
  'user_display_name',
  'requests',
  'succeeded',
  'failed',
  'success_rate',
  'avg_latency_ms',
  'p50_latency_ms',
  'p95_latency_ms',
  'unique_users',
  'count',
  'error_type',
  'error_summary',
  'last_seen_at',
  'top_models',
]

function fixture(overrides?: Partial<AnalyticsOverview>): AnalyticsOverview {
  return {
    from: '2026-11-22T00:00:00Z',
    to: '2026-12-22T00:00:00Z',
    kpi: {
      total: 100,
      succeeded: 90,
      failed: 10,
      successRate: 0.9,
      avgLatencyMs: 120,
      p95LatencyMs: 300,
      uniqueUsers: 12,
    },
    trend: [
      { day: '2026-12-20', requests: 40, succeeded: 36, failed: 4, successRate: 0.9, avgLatencyMs: 110 },
      { day: '2026-12-21', requests: 60, succeeded: 54, failed: 6, successRate: 0.9, avgLatencyMs: 130 },
    ],
    models: [
      {
        model: 'gpt-x',
        capability: 'chat',
        requests: 70,
        succeeded: 63,
        failed: 7,
        successRate: 0.9,
        uniqueUsers: 10,
        avgLatencyMs: 115,
        p50LatencyMs: 90,
        p95LatencyMs: 280,
      },
    ],
    users: [
      {
        userId: 'u-1',
        userDisplayName: 'Alice',
        requests: 30,
        succeeded: 27,
        failed: 3,
        successRate: 0.9,
        lastSeenAt: '2026-12-22T01:00:00Z',
        topModels: ['gpt-x', 'claude-y'],
      },
    ],
    failures: [
      {
        model: 'gpt-x',
        capability: 'chat',
        errorSummary: '=SUM(A1)',
        count: 5,
        lastSeenAt: '2026-12-22T02:00:00Z',
        errorType: 'rate_limit',
      },
    ],
    ...overrides,
  }
}

function rowsOf(csv: string): string[][] {
  return csv
    .split('\n')
    .filter((line) => line !== '')
    .map((line) => line.split(','))
}

describe('overview-export 表头与行序', () => {
  test('表头 21 列固定顺序', () => {
    const result = buildOverviewCsv(fixture())
    expect(result.ok).toBe(true)
    if (!result.ok) return
    const rows = rowsOf(result.value.csv)
    expect(rows[0]).toEqual(EXPECTED_HEADER)
    expect(rows[0]?.length).toBe(21)
  })

  test('section 行序 kpi → trend → model → user → failure', () => {
    const result = buildOverviewCsv(fixture())
    expect(result.ok).toBe(true)
    if (!result.ok) return
    const sections = rowsOf(result.value.csv).slice(1).map((row) => row[0])
    expect(sections).toEqual(['kpi', 'trend', 'trend', 'model', 'user', 'failure'])
  })
})

describe('overview-export 字段映射', () => {
  test('kpi 行映射窗口 / 汇总字段', () => {
    const result = buildOverviewCsv(fixture())
    expect(result.ok).toBe(true)
    if (!result.ok) return
    const kpiRow = rowsOf(result.value.csv).find((row) => row[0] === 'kpi')
    expect(kpiRow).toEqual([
      'kpi',
      '2026-11-22T00:00:00Z',
      '2026-12-22T00:00:00Z',
      '',
      '',
      '',
      '',
      '',
      '100',
      '90',
      '10',
      '0.9',
      '120',
      '',
      '300',
      '12',
      '',
      '',
      '',
      '',
      '',
    ])
  })

  test('model 行携带 p50 / p95 延迟', () => {
    const result = buildOverviewCsv(fixture())
    expect(result.ok).toBe(true)
    if (!result.ok) return
    const modelRow = rowsOf(result.value.csv).find((row) => row[0] === 'model')
    expect(modelRow?.[13]).toBe('90')
    expect(modelRow?.[14]).toBe('280')
  })

  test('user 行展示名与 topModels 用 | 连接', () => {
    const result = buildOverviewCsv(fixture())
    expect(result.ok).toBe(true)
    if (!result.ok) return
    const userRow = rowsOf(result.value.csv).find((row) => row[0] === 'user')
    expect(userRow?.[7]).toBe('Alice')
    expect(userRow?.[20]).toBe('gpt-x|claude-y')
  })

  test('failure 行映射 errorType / errorSummary / count', () => {
    const result = buildOverviewCsv(fixture())
    expect(result.ok).toBe(true)
    if (!result.ok) return
    const failureRow = rowsOf(result.value.csv).find((row) => row[0] === 'failure')
    expect(failureRow?.[16]).toBe('5')
    expect(failureRow?.[17]).toBe('rate_limit')
    expect(failureRow?.[18]).toBe("'=SUM(A1)")
  })

  test('可选值缺失输出空串，不造 0', () => {
    const overview = fixture({
      kpi: { total: 0, succeeded: 0, failed: 0, successRate: null, avgLatencyMs: 0, p95LatencyMs: 0, uniqueUsers: 0 },
      models: [{ model: 'm', capability: 'c', requests: 1, succeeded: 1, failed: 0, successRate: 1, uniqueUsers: 1, avgLatencyMs: 1 }],
      users: [{ userId: 'u-9', requests: 1, succeeded: 1, failed: 0, successRate: 1, lastSeenAt: '2026-12-22T03:00:00Z' }],
      failures: [{ model: 'm', capability: 'c', errorSummary: 'boom', count: 2, lastSeenAt: '2026-12-22T04:00:00Z' }],
    })
    const result = buildOverviewCsv(overview)
    expect(result.ok).toBe(true)
    if (!result.ok) return
    const rows = rowsOf(result.value.csv)
    const kpiRow = rows.find((row) => row[0] === 'kpi')
    expect(kpiRow?.[11]).toBe('')
    const modelRow = rows.find((row) => row[0] === 'model')
    expect(modelRow?.[13]).toBe('')
    expect(modelRow?.[14]).toBe('')
    const userRow = rows.find((row) => row[0] === 'user')
    expect(userRow?.[7]).toBe('')
    expect(userRow?.[20]).toBe('')
    const failureRow = rows.find((row) => row[0] === 'failure')
    expect(failureRow?.[17]).toBe('')
  })
})

describe('overview-export 公式净化', () => {
  test('公式前缀字段与加号开头模型被加单引号前缀', () => {
    const overview = fixture({
      models: [{ model: '+stealth', capability: 'c', requests: 1, succeeded: 1, failed: 0, successRate: 1, uniqueUsers: 1, avgLatencyMs: 1 }],
    })
    const result = buildOverviewCsv(overview)
    expect(result.ok).toBe(true)
    if (!result.ok) return
    expect(result.value.csv).toContain("'+stealth")
    expect(result.value.csv).toContain("'=SUM(A1)")
  })
})

describe('overview-export 行上限与文件名', () => {
  function withTrendRows(count: number): AnalyticsOverview {
    const base = fixture()
    base.trend = Array.from({ length: count }, (_, i) => ({
      day: `2026-12-${String(20 + (i % 8)).padStart(2, '0')}`,
      requests: 1,
      succeeded: 1,
      failed: 0,
      successRate: 1,
      avgLatencyMs: 1,
    }))
    base.models = []
    base.users = []
    base.failures = []
    return base
  }

  test('超过 200 数据行（不含表头）返回 too_many_rows 且不产出 csv', () => {
    const overflow = buildOverviewCsv(withTrendRows(OVERVIEW_EXPORT_MAX_ROWS))
    expect(overflow).toEqual({ ok: false, error: 'too_many_rows' })
  })

  test('恰好 200 数据行允许通过', () => {
    const exact = buildOverviewCsv(withTrendRows(OVERVIEW_EXPORT_MAX_ROWS - 1))
    expect(exact.ok).toBe(true)
    if (!exact.ok) return
    expect(exact.value.csv.endsWith('\n')).toBe(true)
  })

  test('文件名按 UTC 日期拼接', () => {
    const result = buildOverviewCsv(fixture())
    expect(result.ok).toBe(true)
    if (!result.ok) return
    expect(result.value.filename).toBe('overview-analytics-20261122-20261222.csv')
  })

  test('时间不可解析回退通用文件名', () => {
    const result = buildOverviewCsv(fixture({ from: '', to: 'not-a-date' }))
    expect(result.ok).toBe(true)
    if (!result.ok) return
    expect(result.value.filename).toBe('overview-analytics.csv')
  })
})
