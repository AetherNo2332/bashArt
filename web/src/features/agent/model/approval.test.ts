import { describe, expect, test } from 'bun:test'
import {
  approvalCanApprove,
  approvalDecidedCount,
  approvalOpTone,
  approvalOperationLabelKey,
} from './approval'
import type { ApprovalObject } from './types'

function object(decision: ApprovalObject['decision'], opId = 'op-1'): ApprovalObject {
  return { opId, label: '对象', decision }
}

describe('approvalCanApprove', () => {
  test('未接入 / 提交中禁用', () => {
    expect(approvalCanApprove([], false)).toBe(false)
    expect(approvalCanApprove([object('allow')], true, true)).toBe(false)
  })

  test('存在未决 opId 对象时禁用；全部决定后可同意', () => {
    expect(approvalCanApprove([object('pending')], true)).toBe(false)
    expect(approvalCanApprove([object('allow'), object('skip')], true)).toBe(true)
  })
})

describe('approvalDecidedCount', () => {
  test('只统计非 pending', () => {
    expect(approvalDecidedCount([object('allow'), object('pending'), object('skip')])).toBe(2)
  })
})

describe('approvalOperationLabelKey', () => {
  test('已知枚举映射到对应 key；未知回落通用', () => {
    expect(approvalOperationLabelKey('add_node')).toBe('agent.approval.op.add_node')
    expect(approvalOperationLabelKey('generate_media')).toBe('agent.approval.op.generate_media')
    expect(approvalOperationLabelKey('mystery')).toBe('agent.approval.op.unknown')
    expect(approvalOperationLabelKey(undefined)).toBe('agent.approval.op.unknown')
  })
})

describe('approvalOpTone', () => {
  test('创建 success / 连接 warning / 媒体 info / 其余 default', () => {
    expect(approvalOpTone('add_node')).toBe('success')
    expect(approvalOpTone('connect_nodes')).toBe('warning')
    expect(approvalOpTone('generate_media')).toBe('info')
    expect(approvalOpTone('update_node')).toBe('default')
  })
})
