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

  test('beginSubmit 允许从 idle（普通保存）与 confirming（冲突重试）进入 submitting', () => {
    const normal = beginSubmit(initialConflictState(), 'flight-normal')
    expect(normal.status).toBe('submitting')
    expect(normal.flightRef).toBe('flight-normal')
    expect(normal.reason).toBeNull()

    const confirming = requestConfirm(detectConflict(initialConflictState(), 'c'), 'adoptServer')
    const retry = beginSubmit(confirming, 'flight-1')
    expect(retry.status).toBe('submitting')
    expect(retry.flightRef).toBe('flight-1')
    expect(retry.reason).toBe('c')
  })

  test('beginSubmit 拒绝在 submitting 中或 flightRef 匹配时重复提交', () => {
    const submitting = beginSubmit(initialConflictState(), 'flight-1')
    expect(beginSubmit(submitting, 'flight-2')).toBe(submitting)
    expect(beginSubmit(submitting, 'flight-1')).toBe(submitting)

    const detected = detectConflict(initialConflictState(), 'c')
    expect(beginSubmit(detected, 'flight-3')).toBe(detected)

    const sameFlight = { ...initialConflictState(), flightRef: 'flight-dup' }
    expect(beginSubmit(sameFlight, 'flight-dup')).toBe(sameFlight)
  })

  test('提交成功回 idle；普通保存失败回 idle；冲突重试失败保持 detected', () => {
    const normalSubmitting = beginSubmit(initialConflictState(), 'flight-n')
    expect(settleSubmit(normalSubmitting, true).status).toBe('idle')
    expect(settleSubmit(normalSubmitting, false).status).toBe('idle')

    const conflictSubmitting = beginSubmit(
      requestConfirm(detectConflict(initialConflictState(), 'c'), 'keepDraft'),
      'flight-1',
    )
    expect(settleSubmit(conflictSubmitting, true).status).toBe('idle')
    const failed = settleSubmit(conflictSubmitting, false)
    expect(failed.status).toBe('detected')
    expect(failed.flightRef).toBeNull()
    expect(failed.reason).toBe('c')
  })

  test('flight ref 仅在进行中且引用匹配时视为活跃', () => {
    const submitting = beginSubmit(
      requestConfirm(detectConflict(initialConflictState(), 'c'), 'exportDraft'),
      'flight-1',
    )
    expect(isFlightActive(submitting, 'flight-1')).toBe(true)
    expect(isFlightActive(submitting, 'flight-9')).toBe(false)
    expect(isFlightActive(initialConflictState(), 'flight-1')).toBe(false)
  })

  test('dismissConflict 复位到 idle', () => {
    expect(dismissConflict().status).toBe('idle')
  })
})
