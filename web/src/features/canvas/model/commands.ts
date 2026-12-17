import { createFieldDefaults, isWritableField } from './field-declarations'
import { descriptorFor } from './registry'
import type { CanvasClock } from './ports'
import type {
  Command,
  FieldRecord,
  FieldValue,
  FieldWrite,
  KnownNodeType,
  NodeCreate,
  NodeType,
  Slot,
  SlotRecord,
  Surface,
} from './types'

/**
 * 命令构造（唯一写形状）。
 *
 * 纪律：
 * - 一次用户意图 = 一条 Command = 一个 OpID；重试复用同一个 Command，不重新生成；
 * - `baseRevision` 只能从 store 读（禁止写死 0）；
 * - `path` 必须是字段声明里的扁平 key，且该字段允许 `user` 面写；
 * - `surface` 前端只填 `user`（回写归 program，agent 面由适配侧构造）；
 * - 不产生 edges。
 */

export class CommandBuildError extends Error {
  constructor(message: string) {
    super(message)
    this.name = 'CommandBuildError'
  }
}

export interface CommandContext {
  clock: CanvasClock
  /** 从 store 现取画布级 revision。 */
  baseRevision: () => number
  nodeOf: (nodeId: string) => { type: NodeType; version: number } | undefined
}

const USER_SURFACE: Surface = 'user'

function nextCommand(
  context: CommandContext,
  parts: Pick<Command, 'creates' | 'deletes' | 'fieldWrites'>,
): Command {
  const baseRevision = context.baseRevision()
  if (!Number.isFinite(baseRevision) || baseRevision < 0) {
    throw new CommandBuildError(`invalid baseRevision: ${String(baseRevision)}`)
  }
  return {
    surface: USER_SURFACE,
    opId: context.clock.newOpId(),
    baseRevision,
    creates: parts.creates,
    deletes: parts.deletes,
    fieldWrites: parts.fieldWrites,
  }
}

function assertWritable(nodeType: NodeType, path: string): void {
  if (!isWritableField(nodeType, path, USER_SURFACE)) {
    throw new CommandBuildError(`field "${path}" is not writable on ${nodeType} by user`)
  }
}

export interface NodePlacement {
  x: number
  y: number
  width?: number
  height?: number
  /** 覆盖注册表里的创建字段（如从别的节点复制内容）。 */
  content?: string
  /** 按声明复制的额外字段；每个 key 必须对 `user` 面可写。 */
  fields?: FieldRecord
}

export type TextNodePlacement = NodePlacement

/**
 * 新建节点：位置/尺寸随 creates 一起给出，创建字段取声明默认值 + 注册表补充。
 * 一条意图一条命令，`opId` 只在这里生成一次。
 */
export function createNodeCommand(
  context: CommandContext,
  type: KnownNodeType,
  placement: NodePlacement,
): Command {
  const descriptor = descriptorFor(type)
  if (!descriptor) throw new CommandBuildError(`node type "${type}" is not creatable`)
  for (const key of Object.keys(placement.fields ?? {})) {
    assertWritable(type, key)
  }
  const fields: FieldRecord = {
    ...createFieldDefaults(type),
    ...descriptor.createFields,
    ...(placement.fields ?? {}),
    x: Math.round(placement.x),
    y: Math.round(placement.y),
    width: Math.round(placement.width ?? descriptor.defaultWidth),
    height: Math.round(placement.height ?? descriptor.defaultHeight),
  }
  if (placement.content !== undefined) fields['content'] = placement.content
  const node: NodeCreate = { type, scopeId: null, fields }
  return nextCommand(context, { creates: [node], deletes: [], fieldWrites: [] })
}

/** text 便捷入口（测试与空态按钮共用同一条命令形状）。 */
export function createTextNodeCommand(context: CommandContext, placement: TextNodePlacement): Command {
  return createNodeCommand(context, 'text', placement)
}

function fieldWriteOf(
  context: CommandContext,
  nodeId: string,
  path: string,
): FieldWrite {
  const node = context.nodeOf(nodeId)
  if (!node) throw new CommandBuildError(`node "${nodeId}" is not in the local view`)
  assertWritable(node.type, path)
  return { nodeId, path, op: 'set', baseVersion: node.version }
}

export function setFieldCommand(
  context: CommandContext,
  nodeId: string,
  path: string,
  value: FieldValue,
): Command {
  const write = fieldWriteOf(context, nodeId, path)
  return nextCommand(context, {
    creates: [],
    deletes: [],
    fieldWrites: [{ ...write, op: 'set', value }],
  })
}

/** 一次写入多个字段（拖拽结束落位）：仍是一条 Command / 一个 OpID。 */
export function setFieldsCommand(
  context: CommandContext,
  nodeId: string,
  values: Record<string, FieldValue>,
): Command {
  const writes = Object.entries(values).map(([path, value]) => {
    const write = fieldWriteOf(context, nodeId, path)
    return { ...write, op: 'set' as const, value }
  })
  return nextCommand(context, { creates: [], deletes: [], fieldWrites: writes })
}

/** 一次拖拽 = 一条 Command：多节点一起落位，每个节点写 x / y 两行。 */
export function moveNodesCommand(
  context: CommandContext,
  moves: ReadonlyArray<{ nodeId: string; x: number; y: number }>,
): Command {
  const writes: FieldWrite[] = []
  for (const move of moves) {
    for (const [path, value] of [
      ['x', Math.round(move.x)],
      ['y', Math.round(move.y)],
    ] as const) {
      const write = fieldWriteOf(context, move.nodeId, path)
      writes.push({ ...write, op: 'set', value })
    }
  }
  if (writes.length === 0) throw new CommandBuildError('nothing to move')
  return nextCommand(context, { creates: [], deletes: [], fieldWrites: writes })
}

/** `unset` 即删除该字段行。 */
export function unsetFieldCommand(
  context: CommandContext,
  nodeId: string,
  path: string,
): Command {
  const write = fieldWriteOf(context, nodeId, path)
  return nextCommand(context, {
    creates: [],
    deletes: [],
    fieldWrites: [{ ...write, op: 'unset' }],
  })
}

export function deleteNodesCommand(context: CommandContext, nodeIds: readonly string[]): Command {
  const deletes = [...new Set(nodeIds)].filter((id) => context.nodeOf(id) !== undefined)
  if (deletes.length === 0) throw new CommandBuildError('nothing to delete')
  return nextCommand(context, { creates: [], deletes, fieldWrites: [] })
}

/**
 * 新增槽位：走唯一写入口 `fieldWrites` 的 `references` 字段（存储路径 slots），
 * 一条 Command / 一个 OpID。值 = 合并现有槽位 map 后的完整 JSON。
 */
export function addSlotCommand(
  context: CommandContext,
  targetNodeId: string,
  slotId: string,
  slot: Slot,
  existingSlots: SlotRecord = {},
): Command {
  const node = context.nodeOf(targetNodeId)
  if (!node) throw new CommandBuildError(`node "${targetNodeId}" is not in the local view`)
  assertWritable(node.type, 'references')
  const slots: SlotRecord = { ...existingSlots, [slotId]: slot }
  return nextCommand(context, {
    creates: [],
    deletes: [],
    fieldWrites: [
      { nodeId: targetNodeId, path: 'references', op: 'set', value: slots, baseVersion: node.version },
    ],
  })
}

/** 移除槽位：清空后 references 整行 unset；仍有其余槽位则写回剩余 map。 */
export function removeSlotCommand(
  context: CommandContext,
  targetNodeId: string,
  slotId: string,
  existingSlots: SlotRecord = {},
): Command {
  const node = context.nodeOf(targetNodeId)
  if (!node) throw new CommandBuildError(`node "${targetNodeId}" is not in the local view`)
  assertWritable(node.type, 'references')
  const remaining: SlotRecord = {}
  for (const [id, slot] of Object.entries(existingSlots)) {
    if (id !== slotId) remaining[id] = slot
  }
  const write: FieldWrite =
    Object.keys(remaining).length === 0
      ? { nodeId: targetNodeId, path: 'references', op: 'unset', baseVersion: node.version }
      : { nodeId: targetNodeId, path: 'references', op: 'set', value: remaining, baseVersion: node.version }
  return nextCommand(context, { creates: [], deletes: [], fieldWrites: [write] })
}