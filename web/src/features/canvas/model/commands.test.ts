import { describe, expect, test } from 'bun:test'
import {
  addSlotCommand,
  CommandBuildError,
  createNodeCommand,
  createTextNodeCommand,
  deleteNodesCommand,
  moveNodesCommand,
  setFieldCommand,
  setFieldsCommand,
  unsetFieldCommand,
  type CommandContext,
} from './commands'
import type { Slot } from './types'

function context(overrides: Partial<CommandContext> = {}): CommandContext {
  let seq = 0
  return {
    clock: { now: () => 1, newOpId: () => `op-${++seq}` },
    baseRevision: () => 12,
    nodeOf: (nodeId) => (nodeId === 'n1' ? { type: 'text', version: 3 } : undefined),
    ...overrides,
  }
}

describe('command 构造', () => {
  test('baseRevision 来自上下文，不写死 0', () => {
    const command = setFieldCommand(context(), 'n1', 'content', 'hello')
    expect(command.baseRevision).toBe(12)
    expect(command.surface).toBe('user')
    expect(command.opId).toBe('op-1')
    expect('slots' in command).toBe(false)
  })

  test('字段写入带 baseVersion 与 set 语义', () => {
    const command = setFieldCommand(context(), 'n1', 'content', 'hello')
    expect(command.fieldWrites).toEqual([
      { nodeId: 'n1', path: 'content', op: 'set', value: 'hello', baseVersion: 3 },
    ])
  })

  test('unset 表示删除字段行', () => {
    const command = unsetFieldCommand(context(), 'n1', 'content')
    expect(command.fieldWrites[0]).toMatchObject({ path: 'content', op: 'unset' })
    expect(command.fieldWrites[0]?.value).toBeUndefined()
  })

  test('结构化多字段写入只产生一条 Command / 一个 OpID', () => {
    const command = setFieldsCommand(context(), 'n1', { x: 10, y: 20 })
    expect(command.opId).toBe('op-1')
    expect(command.fieldWrites.map((write) => write.path)).toEqual(['x', 'y'])
  })

  test('text 节点创建带默认结构字段与空内容', () => {
    const command = createTextNodeCommand(context(), { x: 10.4, y: 20.6 })
    expect(command.creates).toHaveLength(1)
    const created = command.creates[0]
    expect(created?.type).toBe('text')
    expect(created?.fields['x']).toBe(10)
    expect(created?.fields['y']).toBe(21)
    expect(created?.fields['content']).toBe('')
    expect(created?.fields['width']).toBe(340)
    expect(created?.fields['height']).toBe(240)
  })

  test('image 节点创建带提示词默认值与比例，尺寸取注册表', () => {
    const command = createNodeCommand(context(), 'image', { x: 0, y: 0 })
    const created = command.creates[0]
    expect(created?.type).toBe('image')
    expect(created?.fields['width']).toBe(720)
    expect(created?.fields['height']).toBe(405)
    expect(created?.fields['prompt']).toBe('')
    expect(created?.fields['count']).toBe(1)
    expect(created?.fields['ratio']).toBe('1:1')
  })

  test('placement.fields 覆盖创建字段，不可写 key 被拒绝', () => {
    const command = createNodeCommand(context(), 'text', { x: 0, y: 0, fields: { content: 'copied' } })
    expect(command.creates[0]?.fields['content']).toBe('copied')

    expect(() =>
      createNodeCommand(context(), 'text', { x: 0, y: 0, fields: { status: 'done' } }),
    ).toThrow(CommandBuildError)
  })

  test('placement.fields 拒绝声明但非 user 可写的运行域字段', () => {
    expect(() =>
      createNodeCommand(context(), 'image', { x: 0, y: 0, fields: { status: 'done' } }),
    ).toThrow(CommandBuildError)
  })

  test('一次拖拽落位是一条命令：多字段写入共用一个 OpID', () => {
    const command = moveNodesCommand(context(), [{ nodeId: 'n1', x: 12.4, y: 30.6 }])
    expect(command.fieldWrites.map((write) => write.path).sort()).toEqual(['x', 'y'])
    expect(command.fieldWrites.find((write) => write.path === 'x')?.value).toBe(12)
    expect(command.fieldWrites.find((write) => write.path === 'y')?.value).toBe(31)
  })

  test('运行域字段被声明拒绝（不是前端黑名单）', () => {
    expect(() => setFieldCommand(context(), 'n1', 'status', 'done')).toThrow(CommandBuildError)
  })

  test('未声明字段被拒绝', () => {
    expect(() => setFieldCommand(context(), 'n1', 'content.prompt', 'x')).toThrow(CommandBuildError)
  })

  test('未知节点不能写', () => {
    expect(() => setFieldCommand(context(), 'n9', 'content', 'x')).toThrow(CommandBuildError)
  })

  test('删除去重并过滤未知节点', () => {
    const command = deleteNodesCommand(context(), ['n1', 'n1', 'n9'])
    expect(command.deletes).toEqual(['n1'])
  })

  test('每次意图生成新的 OpID（重试复用同一对象，不重新生成）', () => {
    const ctx = context()
    const first = setFieldCommand(ctx, 'n1', 'content', 'a')
    const retry = first
    const second = setFieldCommand(ctx, 'n1', 'content', 'b')
    expect(retry.opId).toBe(first.opId)
    expect(second.opId).not.toBe(first.opId)
  })

  test('槽位写入走唯一入口 references 字段，命令不带 slots', () => {
    const ctx = context({
      nodeOf: (nodeId) => (nodeId === 'n1' ? { type: 'image', version: 3 } : undefined),
    })
    const slot: Slot = {
      kind: 'text',
      label: '源文本',
      role: '',
      source: { type: 'node', nodeId: 'n2' },
    }
    const existing: Record<string, Slot> = {
      'slot-0': {
        kind: 'media.image',
        label: '已有',
        role: '',
        source: { type: 'node', nodeId: 'n3' },
      },
    }
    const command = addSlotCommand(ctx, 'n1', 'slot-1', slot, existing)
    expect('slots' in command).toBe(false)
    expect(command.fieldWrites).toEqual([
      {
        nodeId: 'n1',
        path: 'references',
        op: 'set',
        value: { 'slot-0': existing['slot-0'], 'slot-1': slot },
        baseVersion: 3,
      },
    ])
  })
})