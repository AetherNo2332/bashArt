import { beforeEach, describe, expect, test } from 'bun:test'
import { selectSaveState } from './selectors'
import { useCanvasStore } from './store'
import { toCursor, type CanvasView, type Command } from './types'

const store = () => useCanvasStore.getState()

const initialView: CanvasView = {
  canvasId: 'c1',
  revision: 1,
  nodes: [
    {
      id: 'n1',
      type: 'text',
      rawType: 'text',
      scopeId: null,
      version: 1,
      fields: { content: 'server', x: 0, y: 0 },
      settings: {},
      runtime: {},
      slots: {},
    },
  ],
  edges: [],
}

function command(overrides: Partial<Command> = {}): Command {
  return {
    surface: 'user',
    opId: 'op-1',
    baseRevision: 1,
    creates: [],
    deletes: [],
    fieldWrites: [{ nodeId: 'n1', path: 'content', op: 'set', value: 'sent', baseVersion: 1 }],
    slots: [],
    ...overrides,
  }
}

beforeEach(() => {
  store().resetSession('c1')
  store().installSnapshot(initialView)
})

describe('会话 store', () => {
  test('回执只推进命令基线，不推进安装水位、不安装 changes（ACK ≠ 权威）', () => {
    const cmd = command()
    store().beginPending(cmd, 1)
    store().applyReceipt(
      cmd,
      {
        revision: 2,
        changes: [{ type: 'node.upsert', nodeId: 'n1', fields: { content: 'from-receipt' } }],
        conflicts: [],
      },
      2,
    )
    expect(store().document.nodes['n1']?.fields['content']).toBe('server')
    // 命令基线前进（下一次 baseRevision 是 2），安装水位留在 1：同 revision 的权威事件仍须安装。
    expect(store().document.revision).toBe(2)
    expect(store().lastRevision).toBe(1)
    expect(Object.keys(store().pending)).toHaveLength(0)

    store().installChanges({
      cursor: toCursor('r2'),
      revision: 2,
      final: true,
      surface: 'user',
      ops: [{ type: 'node.upsert', nodeId: 'n1', fields: { content: 'from-event' } }],
    })
    expect(store().document.nodes['n1']?.fields['content']).toBe('from-event')
    expect(store().lastRevision).toBe(2)
  })

  test('提交的草稿在权威事件安装后清除', () => {
    store().setDraft({ nodeId: 'n1', path: 'content', value: 'local', baseRevision: 1, committedOpId: 'op-1' })
    store().installChanges({
      cursor: toCursor('r2'),
      revision: 2,
      final: true,
      surface: 'user',
      ops: [{ type: 'node.upsert', nodeId: 'n1', fields: { content: 'local' } }],
    })
    expect(store().drafts['n1:content']).toBeUndefined()
    expect(selectSaveState(store())).toBe('server')
  })

  test('远端事件不覆盖未确认草稿，并标记"服务端已变"', () => {
    store().setDraft({ nodeId: 'n1', path: 'content', value: 'typing', baseRevision: 1 })
    store().installChanges({
      cursor: toCursor('r2'),
      revision: 2,
      final: true,
      surface: 'user',
      ops: [{ type: 'node.upsert', nodeId: 'n1', fields: { content: 'remote' } }],
    })
    expect(store().drafts['n1:content']?.value).toBe('typing')
    expect(store().serverChangedWhileDirty['n1:content']).toBe(true)
  })

  test('保存状态区分本地 / 同步中 / 服务端 / 失败', () => {
    expect(selectSaveState(store())).toBe('server')
    store().setDraft({ nodeId: 'n1', path: 'content', value: 'x', baseRevision: 1 })
    expect(selectSaveState(store())).toBe('local')
    store().setDraft({ nodeId: 'n1', path: 'content', value: 'x', baseRevision: 1, committedOpId: 'op-1' })
    store().beginPending(command(), 1)
    expect(selectSaveState(store())).toBe('syncing')
    store().failPending('op-1', 'boom')
    expect(selectSaveState(store())).toBe('error')
  })

  test('回执 superseded 与结构冲突都进冲突切片', () => {
    const cmd = command()
    store().beginPending(cmd, 1)
    store().applyReceipt(
      cmd,
      {
        revision: 2,
        changes: [],
        conflicts: [
          { type: 'superseded', nodeId: 'n1', path: 'content', serverVersion: 2, clientBaseVersion: 1 },
          { type: 'structure', nodeId: 'n1', reason: 'entity_deleted' },
        ],
      },
      2,
    )
    expect(store().conflicts.map((entry) => entry.kind)).toEqual(['superseded', 'blocked'])
    expect(store().conflicts[1]?.reason).toBe('entity_deleted')
  })

  test('失败的命令保留同 OpID 供幂等重试', () => {
    const cmd = command()
    store().beginPending(cmd, 1)
    store().failPending(cmd.opId, 'network')
    expect(store().failedOps[cmd.opId]?.opId).toBe(cmd.opId)
    store().beginPending(cmd, 2)
    expect(store().failedOps[cmd.opId]).toBeUndefined()
  })
})