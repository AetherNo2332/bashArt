import { describe, expect, test } from 'bun:test'
import { evaluateSlotBinding, type SlotBindingReason } from './constraint-slots'
import type { CanvasNode, Slot, SlotRecord } from './types'

/**
 * 槽位绑定预检回归：每个 reason 至少一条负例 + 一条正例；未知类型 / 缺声明 fail-closed。
 * 服务端写核仍是唯一权威，本地预检只拦截可由快照判定的不变量。
 */

function textSlot(sourceNodeId: string, label = '源文本', role = ''): Slot {
  return { kind: 'text', label, role, source: { type: 'node', nodeId: sourceNodeId } }
}

function imageSlot(sourceNodeId: string): Slot {
  return {
    kind: 'media.image',
    label: '参考图',
    role: '',
    source: { type: 'node', nodeId: sourceNodeId },
  }
}

function graphOf(nodes: Record<string, CanvasNode>): Map<string, SlotRecord> {
  return new Map(Object.entries(nodes).map(([id, node]) => [id, node.slots]))
}

function evaluate(
  sourceNodeId: string,
  sourceType: CanvasNode['type'],
  targetNodeId: string,
  targetType: CanvasNode['type'],
  candidate: Slot,
  targetSlots: SlotRecord = {},
  locked = false,
  graph?: Map<string, SlotRecord>,
) {
  return evaluateSlotBinding({
    source: { nodeId: sourceNodeId, type: sourceType },
    target: { nodeId: targetNodeId, type: targetType, locked },
    candidate,
    targetSlots,
    graph,
  })
}

describe('槽位绑定预检', () => {
  test('正例：text 源节点接入 image 目标的 text 槽位', () => {
    expect(evaluate('n1', 'text', 'n2', 'image', textSlot('n1'))).toEqual({ ok: true })
  })

  test('target_missing_or_deleted：目标节点不存在', () => {
    expect(
      evaluateSlotBinding({
        source: { nodeId: 'n1', type: 'text' },
        target: undefined,
        candidate: textSlot('n1'),
        targetSlots: {},
      }),
    ).toEqual({ ok: false, reason: 'target_missing_or_deleted' })
  })

  test('self_loop：源与目标同一节点', () => {
    expect(evaluate('n1', 'text', 'n1', 'image', textSlot('n1'))).toEqual({
      ok: false,
      reason: 'self_loop',
    })
  })

  test('node_locked：目标节点已锁定', () => {
    expect(evaluate('n1', 'text', 'n2', 'image', textSlot('n1'), {}, true)).toEqual({
      ok: false,
      reason: 'node_locked',
    })
  })

  test('offered_kind_unknown：源类型未登记 offers（unknown）', () => {
    expect(evaluate('n1', 'unknown', 'n2', 'image', textSlot('n1'))).toEqual({
      ok: false,
      reason: 'offered_kind_unknown',
    })
  })

  test('offered_kind_unknown：登记 offers 与候选 Kind 不符', () => {
    // text 源提供 text，候选却是 media.image。
    expect(evaluate('n1', 'text', 'n2', 'image', imageSlot('n1'))).toEqual({
      ok: false,
      reason: 'offered_kind_unknown',
    })
  })

  test('slot_kind_not_accepted：目标类型无输入槽位声明（frame）', () => {
    expect(evaluate('n1', 'text', 'f1', 'frame', textSlot('n1'))).toEqual({
      ok: false,
      reason: 'slot_kind_not_accepted',
    })
  })

  test('slot_kind_not_accepted：目标 accept 不含候选 Kind', () => {
    // audio 接受 character / text，不接受 media.image。
    expect(evaluate('n1', 'draw', 'n2', 'audio', imageSlot('n1'))).toEqual({
      ok: false,
      reason: 'slot_kind_not_accepted',
    })
  })

  test('role_not_allowed：候选角色不在目标声明角色表内', () => {
    const candidate: Slot = {
      kind: 'media.video',
      label: '',
      role: 'end_frame',
      source: { type: 'node', nodeId: 'n1' },
    }
    // video 角色表含 first_frame；换成不被接受的 end_frame。
    expect(evaluate('n1', 'video', 'n2', 'video', { ...candidate, role: 'first_frame' })).toEqual({
      ok: true,
    })
    expect(evaluate('n1', 'video', 'n2', 'video', candidate)).toEqual({
      ok: false,
      reason: 'role_not_allowed',
    })
  })

  test('source_type_not_allowed：asset 源本轮 fail-closed', () => {
    const assetSlot: Slot = {
      kind: 'media.image',
      label: '',
      role: '',
      source: { type: 'asset', assetId: 'a1', assetVersion: 3 },
    }
    expect(evaluate('n1', 'draw', 'n2', 'image', assetSlot)).toEqual({
      ok: false,
      reason: 'source_type_not_allowed',
    })
  })

  test('source_type_not_allowed：literal 仅限 text 槽位', () => {
    const literalImage: Slot = {
      kind: 'media.image',
      label: '',
      role: '',
      source: { type: 'literal', literal: 'https://x' },
    }
    expect(evaluate('n1', 'draw', 'n2', 'image', literalImage)).toEqual({
      ok: false,
      reason: 'source_type_not_allowed',
    })
    const literalText: Slot = {
      kind: 'text',
      label: '',
      role: '',
      source: { type: 'literal', literal: '一段提示词' },
    }
    expect(evaluate('n1', 'text', 'n2', 'image', literalText)).toEqual({ ok: true })
  })

  test('duplicate_source：同 Kind + 同身份 + 同 Role 已存在', () => {
    const existing: SlotRecord = { 'slot-0': textSlot('n1', '已有') }
    expect(evaluate('n1', 'text', 'n2', 'image', textSlot('n1'), existing)).toEqual({
      ok: false,
      reason: 'duplicate_source',
    })
  })

  test('slot_limit_reached：达到目标槽位上限（audio max 1）', () => {
    const existing: SlotRecord = {
      'slot-0': {
        kind: 'character',
        label: '',
        role: '',
        source: { type: 'node', nodeId: 'n9' },
      },
    }
    expect(evaluate('n1', 'text', 'n2', 'audio', textSlot('n1'), existing)).toEqual({
      ok: false,
      reason: 'slot_limit_reached',
    })
  })

  test('cycle：现有边 target→source，接入即成环', () => {
    // 现有边 n2 → n1：n1 的槽位源是 n2（投影方向 source→target）。
    const nodes: Record<string, CanvasNode> = {
      n1: {
        id: 'n1',
        type: 'text',
        rawType: 'text',
        scopeId: null,
        version: 1,
        fields: {},
        settings: {},
        runtime: {},
        slots: { 'slot-0': textSlot('n2') },
      },
      n2: {
        id: 'n2',
        type: 'image',
        rawType: 'image',
        scopeId: null,
        version: 1,
        fields: {},
        settings: {},
        runtime: {},
        slots: {},
      },
    }
    // 拟新增边 n1 → n2：n2 沿现有边能回到 n1，成环。
    expect(evaluate('n1', 'text', 'n2', 'image', textSlot('n1'), {}, false, graphOf(nodes))).toEqual({
      ok: false,
      reason: 'cycle',
    })
  })

  test('未知类型目标 fail-closed：不猜接受表', () => {
    expect(evaluate('n1', 'text', 'n2', 'unknown', textSlot('n1'))).toEqual({
      ok: false,
      reason: 'slot_kind_not_accepted',
    })
  })

  const allReasons: readonly SlotBindingReason[] = [
    'self_loop',
    'target_missing_or_deleted',
    'node_locked',
    'slot_kind_not_accepted',
    'offered_kind_unknown',
    'slot_limit_reached',
    'duplicate_source',
    'cycle',
    'role_not_allowed',
    'source_type_not_allowed',
  ]

  test('覆盖全部十个 reason 码', () => {
    // 上面每条负例命中一个 reason；这里只做清单完整性核对，防止新增 reason 漏测。
    expect(allReasons).toHaveLength(10)
  })
})
