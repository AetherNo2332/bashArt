import { describe, expect, test } from 'bun:test'
import { CONFLICT_ACTIONS, describeConflict, reasonLabel } from './conflicts'
import { FlightRef, flightKey } from './flight'
import type { ConflictEntry } from './store'

function entry(overrides: Partial<ConflictEntry>): ConflictEntry {
  return {
    id: 'c1',
    kind: 'superseded',
    nodeId: 'n1',
    path: 'content',
    createdAt: 1,
    ...overrides,
  }
}

describe('冲突三动作', () => {
  test('superseded：采用服务端 / 草稿重试 / 导出草稿', () => {
    expect(CONFLICT_ACTIONS.superseded).toEqual(['accept-server', 'retry-draft', 'export-draft'])
    const view = describeConflict(entry({ kind: 'superseded' }))
    expect(view.actions).toHaveLength(3)
    expect(view.requiresConfirm).toBe(true)
    expect(view.messageKey).toBe('canvas.conflict.superseded')
  })

  test('blocked：重读 / 覆盖重试 / 导出草稿', () => {
    expect(CONFLICT_ACTIONS.blocked).toEqual(['reread', 'force-retry', 'export-draft'])
    const view = describeConflict(entry({ kind: 'blocked', reason: 'entity_deleted' }))
    expect(view.actions).toEqual(['reread', 'force-retry', 'export-draft'])
    expect(view.messageKey).toBe('canvas.conflict.blocked.reason')
    expect(view.params['reason']).toBe('entity_deleted')
  })

  test('未知 reason 回落到 unknown 文案', () => {
    expect(reasonLabel('something_new')).toBe('canvas.error.unknown')
    expect(reasonLabel('unauthorized')).toBe('canvas.error.unauthorized')
    expect(reasonLabel('capability_unavailable')).toBe('canvas.error.capability_unavailable')
  })
})

describe('flight ref', () => {
  test('同一（冲突, 动作）同时只允许一个在途', () => {
    const ref = new FlightRef()
    const key = flightKey('c1', 'retry-draft')
    expect(ref.tryStart(key)).toBe(true)
    expect(ref.tryStart(key)).toBe(false)
    ref.finish(key)
    expect(ref.tryStart(key)).toBe(true)
  })
})