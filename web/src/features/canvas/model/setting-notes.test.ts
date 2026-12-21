import { describe, expect, test } from 'bun:test'
import { describeSettingNote } from './setting-notes'
import type { SettingNote } from './types'

describe('切模型归一标注→提示文案', () => {
  test('capability_reconcile：有目标值时展示 from → to', () => {
    const note: SettingNote = {
      reason: 'capability_reconcile',
      field: 'ratio',
      from: '16:9',
      to: '1:1',
    }
    expect(describeSettingNote(note)).toEqual({
      messageKey: 'canvas.notice.reconcile',
      params: { from: '16:9', to: '1:1' },
    })
  })

  test('capability_reconcile：目标值为空表示恢复默认', () => {
    const note: SettingNote = { reason: 'capability_reconcile', field: 'size', from: '2048x2048' }
    expect(describeSettingNote(note)).toEqual({
      messageKey: 'canvas.notice.reconcileToDefault',
      params: { from: '2048x2048' },
    })
  })

  test('missing_required：提示重新选择并保留原值', () => {
    const note: SettingNote = { reason: 'missing_required', field: 'resolution', from: '4k' }
    expect(describeSettingNote(note)).toEqual({
      messageKey: 'canvas.notice.missingRequired',
      params: { from: '4k' },
    })
  })

  test('unknown：兜底为通用更新提示，不编造新原因', () => {
    const note: SettingNote = { reason: 'unknown', field: 'quality', from: 'high' }
    expect(describeSettingNote(note)).toEqual({
      messageKey: 'canvas.notice.updated',
      params: {},
    })
  })
})