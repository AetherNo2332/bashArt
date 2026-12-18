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
import { parseNodeType } from '../model/document'
import type { CanvasTransport } from '../model/ports'
import {
  CanvasTransportError,
  toCursor,
  type CanvasNode,
  type CanvasView,
  type ChangeBatch,
  type ChangeOp,
  type Command,
  type DerivedEdge,
  type FieldRecord,
  type FieldValue,
  type KnownNodeType,
  type NodeCreate,
  type NodeType,
  type ReasonCode,
  type Receipt,
  type ReceiptConflict,
  type RuntimeRecord,
  type Slot,
  type SlotKind,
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

const SLOT_KINDS: readonly SlotKind[] = [
  'media.image',
  'media.video',
  'media.audio',
  'character',
  'scope',
  'text',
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

function mapSlots(raw: WireNode['slots']): Record<string, Slot> {
  if (!raw) return {}
  const slots: Record<string, Slot> = {}
  for (const [id, slot] of Object.entries(raw)) {
    // S6 起由槽位声明校验；本轮只做结构搬运，未知 kind 保留原样字符串。
    const kind = SLOT_KINDS.includes(slot.kind as SlotKind) ? (slot.kind as SlotKind) : 'text'
    slots[id] = {
      kind,
      label: slot.label ?? id,
      role: slot.role ?? '',
      source: slot.source as Slot['source'],
    }
  }
  return slots
}

export function mapWireNode(node: WireNode): CanvasNode {
  const type: NodeType = parseNodeType(node.type)
  const grouped = groupFieldsByDomain(type, mergeFlat(node))
  return {
    id: node.id,
    type,
    rawType: node.type,
    scopeId: node.scopeId ?? null,
    version: node.version ?? 1,
    fields: grouped.fields,
    settings: grouped.settings,
    runtime: { ...(node.runtime ?? {}) } as RuntimeRecord,
    slots: mapSlots(node.slots),
  }
}

export function mapWireView(view: WireView): CanvasView {
  const edges: DerivedEdge[] = (view.edges ?? []).map((edge) => ({
    from: edge.from,
    to: edge.to,
    labels: edge.labels ?? [],
  }))
  return {
    canvasId: view.canvasId,
    revision: view.revision,
    nodes: view.nodes.map(mapWireNode),
    edges,
  }
}

function mapOp(op: WireChangeOp): ChangeOp | null {
  switch (op.type) {
    case 'node.upsert': {
      if (op.nodeId === undefined) throw new WireProtocolError('node.upsert missing nodeId')
      return {
        type: 'node.upsert',
        nodeId: op.nodeId,
        ...(op.nodeType === undefined ? {} : { nodeType: parseNodeType(op.nodeType) }),
        ...(op.version === undefined ? {} : { version: op.version }),
        ...(op.scopeId === undefined ? {} : { scopeId: op.scopeId }),
        ...(op.fields === undefined ? {} : { fields: op.fields as FieldRecord }),
        ...(op.settings === undefined ? {} : { settings: op.settings as FieldRecord }),
        ...(op.runtime === undefined ? {} : { runtime: op.runtime as RuntimeRecord }),
        ...(op.slots === undefined ? {} : { slots: mapSlots(op.slots) }),
      }
    }
    case 'node.delete': {
      if (op.nodeId === undefined) throw new WireProtocolError('node.delete missing nodeId')
      return { type: 'node.delete', nodeId: op.nodeId }
    }
    case 'node.notice':
      return { type: 'node.notice', notice: op.notice ?? 'notice', ...(op.nodeId === undefined ? {} : { nodeId: op.nodeId }) }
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
        nodeId: conflict.nodeId,
        path: conflict.path,
        serverVersion: conflict.serverVersion ?? 0,
        clientBaseVersion: conflict.clientBaseVersion ?? 0,
      })
    } else if (conflict.type !== 'superseded') {
      conflicts.push({
        type: 'structure',
        nodeId: conflict.nodeId,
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
      scopeId: create.scopeId,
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
    slots: command.slots.map((slot) => ({ ...slot })),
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

export function fieldValueOrNull(value: unknown): FieldValue {
  return typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean'
    ? value
    : null
}
