import { beforeEach, describe, expect, test } from 'bun:test'
import { useCanvasStore } from './store'
import { toCursor, type AppliedSettingNote } from './types'

const store = () => useCanvasStore.getState()

beforeEach(() => {
  store().resetSession('c1')
})

describe('设定提示切片', () => {
  test('push / dismiss / clear', () => {
    const applied: AppliedSettingNote[] = [
      {
        nodeId: 'n1',
        note: { reason: 'capability_reconcile', field: 'ratio', from: '16:9', to: '1:1' },
      },
      { nodeId: 'n2', note: { reason: 'missing_required', field: 'resolution', from: '4k' } },
    ]
    store().pushSettingNotices(applied)
    expect(store().settingNotices).toHaveLength(2)
    expect(store().settingNotices[0]?.nodeId).toBe('n1')

    const firstId = store().settingNotices[0]?.id ?? ''
    store().dismissSettingNotice(firstId)
    expect(store().settingNotices).toHaveLength(1)
    expect(store().settingNotices[0]?.note.field).toBe('resolution')

    store().clearSettingNotices()
    expect(store().settingNotices).toHaveLength(0)
  })

  test('权威事件携带 notes 时进入提示队列；不重放时清空', () => {
    store().installSnapshot({
      canvasId: 'c1',
      revision: 1,
      nodes: [
        {
          id: 'n1',
          type: 'image',
          rawType: 'image',
          scopeId: null,
          version: 1,
          fields: { model: 'm2', ratio: '1:1' },
          settings: {},
          runtime: {},
          slots: {},
        },
      ],
    })
    const outcome = store().installChanges({
      cursor: toCursor('r2'),
      revision: 2,
      final: true,
      surface: 'user',
      ops: [
        {
          type: 'node.upsert',
          nodeId: 'n1',
          fields: { ratio: '1:1' },
          notes: [{ reason: 'capability_reconcile', field: 'ratio', from: '16:9', to: '1:1' }],
        },
      ],
    })
    expect(outcome).toBeUndefined()
    expect(store().settingNotices).toHaveLength(1)
    expect(store().settingNotices[0]?.note).toEqual({
      reason: 'capability_reconcile',
      field: 'ratio',
      from: '16:9',
      to: '1:1',
    })
    expect(store().document.nodes['n1']?.fields['ratio']).toBe('1:1')

    store().resetSession('c1')
    expect(store().settingNotices).toHaveLength(0)
  })
})