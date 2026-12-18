import { describe, expect, test } from 'bun:test'
import en from '../messages/en-US'
import zh from '../messages/zh-CN'
import { failureReasonKey } from './rules'
import type { WorkbenchFailureReason } from './types'

const FAILURE_REASONS: WorkbenchFailureReason[] = [
  'unavailable',
  'validation',
  'conflict',
  'not_found',
  'unknown',
]

describe('messages 双语对齐', () => {
  test('zh-CN 与 en-US key 集合一致', () => {
    expect(Object.keys(en).sort()).toEqual(Object.keys(zh).sort())
  })

  test('每个失败 reason 都有双语文案 key', () => {
    for (const reason of FAILURE_REASONS) {
      const key = failureReasonKey(reason) as keyof typeof zh
      expect(zh[key]).toBeTruthy()
      expect(en[key as keyof typeof en]).toBeTruthy()
    }
  })
})
