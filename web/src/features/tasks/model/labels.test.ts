import { describe, expect, test } from 'bun:test'
import { MODE_LABEL_KEY, TAB_LABEL_KEY, TASK_LABEL_KEYS } from './labels'
import { TASK_KINDS, TASK_STATUSES, TASK_STATUS_FILTERS } from './types'

describe('任务标签键映射', () => {
  test('状态 → 文案键', () => {
    expect(TASK_LABEL_KEYS.status.queued).toBe('tasks.status.queued')
    expect(TASK_LABEL_KEYS.status.failed).toBe('tasks.status.failed')
  })

  test('状态筛选 → 文案键', () => {
    expect(TASK_LABEL_KEYS.statusFilter.all).toBe('tasks.status.all')
    expect(TASK_LABEL_KEYS.statusFilter.active).toBe('tasks.status.active')
  })

  test('任务类别 → 文案键', () => {
    expect(TASK_LABEL_KEYS.kind.image).toBe('tasks.kind.image')
    expect(TASK_LABEL_KEYS.kind.agent_model_step).toBe('tasks.kind.agent_model_step')
    expect(TASK_LABEL_KEYS.kind.other).toBe('tasks.kind.other')
  })

  test('失败分类 → 文案键', () => {
    expect(TASK_LABEL_KEYS.failure.unauthenticated).toBe('tasks.error.unauthenticated')
    expect(TASK_LABEL_KEYS.failure.unknown).toBe('tasks.error.unknown')
  })

  test('同步模式 → 文案键', () => {
    expect(MODE_LABEL_KEY.project).toBe('tasks.sync.mode.project')
    expect(MODE_LABEL_KEY.single).toBe('tasks.sync.mode.single')
  })

  test('详情页签 → 文案键', () => {
    expect(TAB_LABEL_KEY.gallery).toBe('tasks.detail.gallery')
    expect(TAB_LABEL_KEY.rawResult).toBe('tasks.detail.rawResult')
  })

  test('枚举全集都有文案键（表不缺项）', () => {
    for (const status of TASK_STATUSES) expect(TASK_LABEL_KEYS.status[status]).toMatch(/^tasks\./)
    for (const filter of TASK_STATUS_FILTERS) expect(TASK_LABEL_KEYS.statusFilter[filter]).toMatch(/^tasks\./)
    for (const kind of TASK_KINDS) expect(TASK_LABEL_KEYS.kind[kind]).toMatch(/^tasks\./)
  })

  test('状态表与筛选表共享 key 空间（同一状态同一文案）', () => {
    expect(TASK_LABEL_KEYS.statusFilter.succeeded).toBe(TASK_LABEL_KEYS.status.succeeded)
    expect(TASK_LABEL_KEYS.statusFilter.failed).toBe(TASK_LABEL_KEYS.status.failed)
    expect(TASK_LABEL_KEYS.statusFilter.cancelled).toBe(TASK_LABEL_KEYS.status.cancelled)
  })

  test('未知 key 无兜底：取值为 undefined（兜底留给调用点）', () => {
    const unknown = 'nope'
    const lookup = (table: object) => (table as Record<string, string | undefined>)[unknown]
    expect(lookup(TASK_LABEL_KEYS.status)).toBeUndefined()
    expect(lookup(TASK_LABEL_KEYS.statusFilter)).toBeUndefined()
    expect(lookup(TASK_LABEL_KEYS.kind)).toBeUndefined()
    expect(lookup(TASK_LABEL_KEYS.failure)).toBeUndefined()
    expect(lookup(MODE_LABEL_KEY)).toBeUndefined()
    expect(lookup(TAB_LABEL_KEY)).toBeUndefined()
  })
})
