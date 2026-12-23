import { describe, expect, test } from 'bun:test'
import { HttpError } from '../../../services/api/http'
import { WireProtocolError, type WireChangeFrame, type WireView } from '../../../services/api/canvas'
import {
  createCanvasHttpTransport,
  mapTransportError,
  mapWireFrame,
  mapWireReceipt,
  mapWireView,
  toWireCommand,
} from './http-transport'
import type { Command } from '../model/types'

const wireView: WireView = {
  canvasId: 'c1',
  revision: 4,
  nodes: [
    {
      id: 'n1',
      type: 'text',
      version: 2,
      fields: {
        content: 'hi',
        x: 10,
        y: 20,
        scopeId: 'frame-1',
        references: {
          'slot-0': {
            kind: 'text',
            label: '源文本',
            role: '',
            source: { type: 'node', nodeId: 'n2' },
          },
        },
      },
      runtime: { status: 'idle' },
    },
    {
      id: 'n2',
      type: 'image',
      version: 1,
      fields: { prompt: 'a cat', ratio: '16:9' },
      settings: { ratio: '16:9', seed: 7 },
      runtime: {},
    },
  ],
}

const command: Command = {
  surface: 'user',
  opId: 'op-1',
  baseRevision: 4,
  creates: [],
  deletes: [],
  fieldWrites: [{ nodeId: 'n1', path: 'content', op: 'set', value: 'x', baseVersion: 2 }],
}

describe('wire → model 映射', () => {
  test('按字段声明分 domain，key 保持扁平', () => {
    const view = mapWireView(wireView)
    const text = view.nodes[0]
    const image = view.nodes[1]
    expect(text?.fields['content']).toBe('hi')
    expect(text?.fields['x']).toBe(10)
    // 后端 NodeView 无顶层 scopeId：从 fields.scopeId 派生。
    expect(text?.scopeId).toBe('frame-1')
    expect(text?.runtime['status']).toBe('idle')
    expect(image?.fields['prompt']).toBe('a cat')
    expect(image?.settings['ratio']).toBe('16:9')
    expect(image?.settings['seed']).toBe(7)
    expect('ratio' in (image?.fields ?? {})).toBe(false)
    expect(text?.slots['slot-0']?.source).toEqual({ type: 'node', nodeId: 'n2' })
  })

  test('未知类型保留 rawType，不猜测语义', () => {
    const view = mapWireView({ ...wireView, nodes: [{ id: 'n9', type: 'hologram', fields: {} }] })
    expect(view.nodes[0]?.type).toBe('unknown')
    expect(view.nodes[0]?.rawType).toBe('hologram')
  })

  test('帧缺 revision 时保持 undefined（安装层据此阻断水位）', () => {
    const frame: WireChangeFrame = {
      cursor: 'r5',
      final: true,
      surface: 'user',
      ops: [{ type: 'node.upsert', nodeId: 'n1', fields: { content: 'x' } }],
    }
    expect(mapWireFrame(frame).revision).toBeUndefined()
  })

  test('seq 可作 revision 的兼容位', () => {
    const frame: WireChangeFrame = { cursor: 'r5', seq: 5, final: false, ops: [] }
    expect(mapWireFrame(frame).revision).toBe(5)
  })

  test('未知变更 op 不被静默忽略', () => {
    expect(() =>
      mapWireFrame({ cursor: 'r5', revision: 5, ops: [{ type: 'node.teleport', nodeId: 'n1' }] }),
    ).toThrow(WireProtocolError)
  })

  test('回执冲突区分 superseded 与结构冲突', () => {
    const receipt = mapWireReceipt({
      revision: 6,
      changes: [],
      conflicts: [
        { type: 'superseded', nodeId: 'n1', path: 'content', serverVersion: 6, clientBaseVersion: 5 },
        { type: 'scope_conflict', nodeId: 'n1' },
      ],
    })
    expect(receipt.conflicts[0]?.type).toBe('superseded')
    expect(receipt.conflicts[1]?.type).toBe('structure')
  })

  test('命令上送保持扁平 path，带 surface / opId / baseRevision，且不含 edges / creates.scopeId', () => {
    const wire = toWireCommand({
      ...command,
      creates: [{ type: 'text', fields: { content: '新', x: 0, y: 0 } }],
    })
    expect(wire.surface).toBe('user')
    expect(wire.opId).toBe('op-1')
    expect(wire.baseRevision).toBe(4)
    expect(wire.fieldWrites?.[0]?.path).toBe('content')
    expect('edges' in wire).toBe(false)
    expect('scopeId' in (wire.creates?.[0] ?? {})).toBe(false)
  })

  test('ChangeOp 对齐后端：扁平 fields + unset，按 nodeType 分 domain', () => {
    const receipt = mapWireReceipt({
      revision: 3,
      changes: [
        {
          seq: 3,
          type: 'node.upsert',
          nodeId: 'n2',
          nodeType: 'image',
          fields: { prompt: '新提示词', ratio: '16:9' },
          unset: ['seed'],
        },
      ],
      conflicts: [],
    })
    const change = receipt.changes[0]
    expect(change?.type).toBe('node.upsert')
    if (change?.type !== 'node.upsert') throw new Error('expected upsert')
    expect(change.fields?.['prompt']).toBe('新提示词')
    expect(change.settings?.['ratio']).toBe('16:9')
    // unset 映射为 null，交给模型 mergeRecord 删除。
    expect(change.settings?.['seed']).toBeNull()
    expect('ratio' in (change.fields ?? {})).toBe(false)
  })

  test('reason 机器可读，UI 不解析 message', () => {
    const mapped = mapTransportError(new HttpError(404, 'gone', 'entity_deleted'))
    expect(mapped.reason).toBe('entity_deleted')
    expect(mapTransportError(new HttpError(400, 'no capability', 'capability_unavailable')).reason).toBe(
      'capability_unavailable',
    )
    expect(mapTransportError(new HttpError(500, 'boom', 'weird_new_reason')).reason).toBe('unknown')
  })

  test('ChangeOp.notes 映射为切模型归一标注，未知 reason 保留字段并收敛为 unknown', () => {
    const batch = mapWireFrame({
      cursor: 'r5',
      revision: 5,
      final: true,
      surface: 'user',
      ops: [
        {
          type: 'node.upsert',
          nodeId: 'n2',
          nodeType: 'image',
          fields: { model: 'm2', ratio: '1:1' },
          notes: [
            { reason: 'capability_reconcile', field: 'ratio', from: '16:9', to: '1:1' },
            { reason: 'missing_required', field: 'resolution', from: '4k' },
            { reason: 'future_reason', field: 'quality', from: 'high', to: 'low' },
            { reason: 'capability_reconcile', field: '   ' },
          ],
        },
      ],
    })
    const op = batch.ops[0]
    if (op?.type !== 'node.upsert') throw new Error('expected upsert')
    expect(op.notes).toEqual([
      { reason: 'capability_reconcile', field: 'ratio', from: '16:9', to: '1:1' },
      { reason: 'missing_required', field: 'resolution', from: '4k' },
      { reason: 'unknown', field: 'quality', from: 'high', to: 'low' },
    ])
  })

  test('http transport 只做映射：read / apply / head', async () => {
    const transport = createCanvasHttpTransport({
      baseUrl: '/api',
      client: {
        async read() {
          return wireView
        },
        async apply() {
          return { revision: 5, changes: [], conflicts: [] }
        },
        async head() {
          return { revision: 9 }
        },
        // eslint-disable-next-line require-yield
        async *changes() {
          return
        },
        async list() {
          return { items: [] }
        },
        async create() {
          return { canvasId: 'c-new', revision: 0 }
        },
        async rename() {
          return { id: 'c1', title: '改名', nodeCount: 0, createdAt: '', updatedAt: '' }
        },
        async remove() {
          return
        },
      },
    })
    const view = await transport.read('c1')
    expect(view.revision).toBe(4)
    const receipt = await transport.apply('c1', command)
    expect(receipt.revision).toBe(5)
    const head = await transport.head('c1')
    expect(head.revision).toBe(9)
  })
})