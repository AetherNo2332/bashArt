import {
  createCanvasHttpClient,
  WireProtocolError,
  type CanvasHttpClientOptions,
  type WireChangeFrame,
  type WireChangeOp,
  type WireCommand,
  type WireNode,
  type WireReceipt,
  type WireView,
} from '@/services/api/canvas'
import { HttpError } from '@/services/api/http'
import { groupFieldsByDomain } from '../model/field-declarations'
import { parseNodeType, slotsFromReferences } from '../model/document'
import type { CanvasTransport } from '../model/ports'
import {
  CanvasTransportError,
  toCursor,
  type CanvasNode,
  type CanvasView,
  type ChangeBatch,
  type ChangeOp,
  type Command,
  type FieldRecord,
  type KnownNodeType,
  type NodeCreate,
  type NodeType,
  type ReasonCode,
  type Receipt,
  type ReceiptConflict,
  type RuntimeRecord,
  type SettingNote,
  type SettingRecord,
  type Surface,
} from '../model/types'

/**
 * 唯一适配面：wire ↔ model。
 * 字段分组、reason 枚举、游标、SSE 帧、分页形状都在这里翻译；
 * model / ui / hooks 不认识任何 wire 细节（docs/build §11.2）。
 */

const REASONS: readonly ReasonCode[] = [
  'invalid_command',
  'operation_id_reused',
  'revision_mismatch',
  'conflict',
  'entity_deleted',
  'unauthorized',
  'not_supported',
  'capability_unavailable',
  'unsupported_value',
]

const KNOWN_NODE_TYPES: readonly KnownNodeType[] = [
  'text',
  'draw',
  'image',
  'video',
  'audio',
  'convert',
  'frame',
  'submap',
]

function parseSurface(value: string | undefined): Surface {
  return value === 'program' || value === 'agent' ? value : 'user'
}

function parseReason(value: string | undefined): ReasonCode | 'unknown' {
  return REASONS.includes(value as ReasonCode) ? (value as ReasonCode) : 'unknown'
}

function mergeFlat(node: WireNode): FieldRecord {
  const flat: FieldRecord = {}
  for (const source of [node.fields, node.settings]) {
    if (!source) continue
    for (const [key, value] of Object.entries(source)) flat[key] = value
  }
  return flat
}

export function mapWireNode(node: WireNode): CanvasNode {
  const type: NodeType = parseNodeType(node.type)
  const grouped = groupFieldsByDomain(type, mergeFlat(node))
  const scope = grouped.fields['scopeId']
  return {
    id: node.id,
    type,
    rawType: node.type,
    // 后端 NodeView 无顶层 scopeId：归属字段在 fields.scopeId，视图侧从字段派生。
    scopeId: typeof scope === 'string' ? scope : null,
    version: node.version ?? 1,
    fields: grouped.fields,
    settings: grouped.settings,
    runtime: { ...(node.runtime ?? {}) } as RuntimeRecord,
    slots: slotsFromReferences(grouped.fields['references']),
  }
}

export function mapWireView(view: WireView): CanvasView {
  return {
    canvasId: view.canvasId,
    revision: view.revision,
    nodes: view.nodes.map(mapWireNode),
  }
}

function mapSettingNote(note: {
  reason: string
  field: string
  from?: string
  to?: string
}): SettingNote | null {
  if (note.field.trim() === '') return null
  const reason =
    note.reason === 'capability_reconcile' || note.reason === 'missing_required'
      ? note.reason
      : 'unknown'
  return {
    reason,
    field: note.field,
    ...(note.from === undefined ? {} : { from: note.from }),
    ...(note.to === undefined ? {} : { to: note.to }),
  }
}

function mapOp(op: WireChangeOp): ChangeOp | null {
  switch (op.type) {
    case 'node.upsert': {
      if (op.nodeId === undefined) throw new WireProtocolError('node.upsert missing nodeId')
      // 后端 ChangeOp 是扁平 fields + unset；unset 映射为 null，由模型 mergeRecord 删除。
      const flat: FieldRecord = { ...(op.fields ?? {}) }
      for (const key of op.unset ?? []) flat[key] = null
      let fields: FieldRecord | undefined
      let settings: SettingRecord | undefined
      let runtime: RuntimeRecord | undefined
      if (Object.keys(flat).length > 0) {
        if (op.nodeType === undefined) {
          fields = flat
        } else {
          const grouped = groupFieldsByDomain(parseNodeType(op.nodeType), flat)
          if (Object.keys(grouped.fields).length > 0) fields = grouped.fields
          if (Object.keys(grouped.settings).length > 0) settings = grouped.settings
          if (Object.keys(grouped.runtime).length > 0) runtime = grouped.runtime as RuntimeRecord
        }
      }
      const notes = (op.notes ?? [])
        .map(mapSettingNote)
        .filter((note): note is SettingNote => note !== null)
      return {
        type: 'node.upsert',
        nodeId: op.nodeId,
        ...(op.nodeType === undefined ? {} : { nodeType: parseNodeType(op.nodeType) }),
        ...(fields === undefined ? {} : { fields }),
        ...(settings === undefined ? {} : { settings }),
        ...(runtime === undefined ? {} : { runtime }),
        ...(notes.length === 0 ? {} : { notes }),
      }
    }
    case 'node.delete': {
      if (op.nodeId === undefined) throw new WireProtocolError('node.delete missing nodeId')
      return { type: 'node.delete', nodeId: op.nodeId }
    }
    default:
      // 未知变更类型不得静默忽略：宁可让水位停住并可见，也不假装已同步。
      throw new WireProtocolError(`unknown change op: ${op.type}`)
  }
}

export function mapWireFrame(frame: WireChangeFrame): ChangeBatch {
  const revision = frame.revision ?? frame.seq
  return {
    cursor: toCursor(frame.cursor),
    ...(revision === undefined ? {} : { revision }),
    final: frame.final ?? false,
    surface: parseSurface(frame.surface),
    ops: (frame.ops ?? []).map(mapOp).filter((op): op is ChangeOp => op !== null),
  }
}

export function mapWireReceipt(receipt: WireReceipt): Receipt {
  const conflicts: ReceiptConflict[] = []
  for (const conflict of receipt.conflicts ?? []) {
    if (conflict.type === 'superseded' && conflict.path !== undefined) {
      conflicts.push({
        type: 'superseded',
        nodeId: conflict.nodeId ?? '',
        path: conflict.path,
        serverVersion: conflict.serverVersion ?? 0,
        clientBaseVersion: conflict.clientBaseVersion ?? 0,
      })
    } else if (conflict.type !== 'superseded') {
      conflicts.push({
        type: 'structure',
        nodeId: conflict.nodeId ?? '',
        ...(conflict.path === undefined ? {} : { path: conflict.path }),
        reason: 'conflict',
      })
    }
  }
  return {
    revision: receipt.revision,
    changes: (receipt.changes ?? [])
      .map(mapOp)
      .filter((op): op is ChangeOp => op !== null),
    conflicts,
  }
}

export function toWireCommand(command: Command): WireCommand {
  return {
    surface: command.surface,
    opId: command.opId,
    baseRevision: command.baseRevision,
    creates: command.creates.map((create) => ({
      type: create.type,
      fields: { ...create.fields },
    })),
    deletes: [...command.deletes],
    fieldWrites: command.fieldWrites.map((write) => ({
      nodeId: write.nodeId,
      path: write.path,
      op: write.op,
      ...(write.value === undefined ? {} : { value: write.value }),
      ...(write.baseVersion === undefined ? {} : { baseVersion: write.baseVersion }),
    })),
  }
}

export function mapTransportError(error: unknown): CanvasTransportError {
  if (error instanceof CanvasTransportError) return error
  if (error instanceof HttpError) {
    return new CanvasTransportError(parseReason(error.reason), error.message)
  }
  if (error instanceof WireProtocolError) {
    return new CanvasTransportError('unknown', error.message)
  }
  return new CanvasTransportError(
    'unknown',
    error instanceof Error ? error.message : String(error),
  )
}

export interface HttpCanvasTransportOptions extends CanvasHttpClientOptions {
  client?: ReturnType<typeof createCanvasHttpClient>
}

export function createCanvasHttpTransport(options: HttpCanvasTransportOptions): CanvasTransport {
  const client = options.client ?? createCanvasHttpClient(options)
  return {
    async read(canvasId, signal) {
      try {
        return mapWireView(await client.read(canvasId, signal))
      } catch (error) {
        throw mapTransportError(error)
      }
    },
    async apply(canvasId, command, signal) {
      try {
        return mapWireReceipt(await client.apply(canvasId, toWireCommand(command), signal))
      } catch (error) {
        throw mapTransportError(error)
      }
    },
    async head(canvasId, signal) {
      try {
        const info = await client.head(canvasId, signal)
        return { revision: info.revision }
      } catch (error) {
        throw mapTransportError(error)
      }
    },
    async *changes(canvasId, cursor, signal) {
      try {
        for await (const frame of client.changes(canvasId, cursor, signal)) {
          yield mapWireFrame(frame)
        }
      } catch (error) {
        throw mapTransportError(error)
      }
    },
  }
}
