import { describe, expect, test } from 'bun:test'
import {
  beginSubmit,
  detectConflict,
  dismissConflict,
  initialConflictState,
  isFlightActive,
  requestConfirm,
  settleSubmit,
} from './conflict'

describe('保存冲突状态机', () => {
  test('初始为 idle，检测冲突回到 detected 并清空上一轮动作', () => {
    const next = detectConflict(initialConflictState(), 'revision_conflict')
    expect(next.status).toBe('detected')
    expect(next.reason).toBe('revision_conflict')
    expect(next.resolution).toBeNull()
    expect(next.flightRef).toBeNull()
  })

  test('detected 选择动作进入 confirming；idle 下不受理', () => {
    const detected = detectConflict(initialConflictState(), 'conflict')
    const confirming = requestConfirm(detected, 'keepDraft')
    expect(confirming.status).toBe('confirming')
    expect(confirming.resolution).toBe('keepDraft')
    expect(requestConfirm(initialConflictState(), 'adoptServer').status).toBe('idle')
  })

  test('beginSubmit 登记飞行引用；非 confirming 状态不覆盖', () => {
    const confirming = requestConfirm(detectConflict(initialConflictState(), 'c'), 'adoptServer')
    const submitting = beginSubmit(confirming, 'flight-1')
    expect(submitting.status).toBe('submitting')
    expect(submitting.flightRef).toBe('flight-1')
    expect(beginSubmit(initialConflictState(), 'flight-2').status).toBe('idle')
  })

  test('提交成功回 idle，失败保持 detected 供重试', () => {
    const submitting = beginSubmit(requestConfirm(detectConflict(initialConflictState(), 'c'), 'keepDraft'), 'flight-1')
    expect(settleSubmit(submitting, true).status).toBe('idle')
    const failed = settleSubmit(submitting, false)
    expect(failed.status).toBe('detected')
    expect(failed.flightRef).toBeNull()
  })

  test('flight ref 仅在进行中且引用匹配时视为活跃', () => {
    const submitting = beginSubmit(requestConfirm(detectConflict(initialConflictState(), 'c'), 'exportDraft'), 'flight-1')
    expect(isFlightActive(submitting, 'flight-1')).toBe(true)
    expect(isFlightActive(submitting, 'flight-9')).toBe(false)
    expect(isFlightActive(initialConflictState(), 'flight-1')).toBe(false)
  })

  test('dismissConflict 复位到 idle', () => {
    expect(dismissConflict().status).toBe('idle')
  })
})
