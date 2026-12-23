import { describe, expect, test } from 'bun:test'
import {
  actionDisabled,
  exportReconciliationFilename,
  failureOf,
  formatFailure,
  formatLocalDay,
  previousBusinessDay,
  rowRevision,
  validateExportDay,
} from './action'
import type { ConfigAction } from './types'

describe('admin 动作纯函数', () => {
  test('validateExportDay 空值 → empty，格式 / 日历非法 → invalid，合法 → null', () => {
    expect(validateExportDay('')).toBe('empty')
    expect(validateExportDay('   ')).toBe('empty')
    expect(validateExportDay('2026/12/17')).toBe('invalid')
    expect(validateExportDay('2026-1-7')).toBe('invalid')
    expect(validateExportDay('2026-13-01')).toBe('invalid')
    expect(validateExportDay('2026-02-30')).toBe('invalid')
    expect(validateExportDay('2026-12-17')).toBeNull()
    expect(validateExportDay(' 2026-12-17 ')).toBeNull()
    expect(validateExportDay('2024-02-29')).toBeNull()
  })

  test('previousBusinessDay 返回本地昨天的 YYYY-MM-DD（跨年边界）', () => {
    const newYear = new Date(2026, 0, 1, 9, 30, 0).getTime()
    expect(previousBusinessDay(newYear)).toBe('2025-12-31')
    const midMonth = new Date(2026, 11, 18, 0, 0, 0).getTime()
    expect(previousBusinessDay(midMonth)).toBe('2026-12-17')
    expect(formatLocalDay(new Date(2026, 2, 5))).toBe('2026-03-05')
  })

  test('导出文件名按 reconciliation-<day>.csv 生成', () => {
    expect(exportReconciliationFilename('2026-12-17')).toBe('reconciliation-2026-12-17.csv')
    expect(exportReconciliationFilename(' 2026-12-17 ')).toBe('reconciliation-2026-12-17.csv')
  })

  test('rowRevision 读取行内数字版本；缺失或非法值归 0（交后端拒绝）', () => {
    expect(rowRevision({ revision: 4 })).toBe(4)
    expect(rowRevision({ revision: '5' })).toBe(5)
    expect(rowRevision({})).toBe(0)
    expect(rowRevision({ revision: null })).toBe(0)
    expect(rowRevision({ revision: 'not-a-number' })).toBe(0)
    expect(rowRevision({ revision: true })).toBe(0)
  })

  test('actionDisabled：缺 intent / 声明禁用 / 不可用一律禁用，声明 intent 且可用才放行', () => {
    const withoutIntent: ConfigAction = { key: 'new', labelKey: 'admin.common.new' }
    const withIntent: ConfigAction = {
      key: 'exportReconciliation',
      labelKey: 'admin.action.exportReconciliation',
      intent: 'exportPaymentReconciliation',
    }
    const disabledIntent: ConfigAction = { ...withIntent, disabled: true }

    expect(actionDisabled(withoutIntent, false)).toBe(true)
    expect(actionDisabled(withoutIntent, true)).toBe(true)
    expect(actionDisabled(withIntent, false)).toBe(false)
    expect(actionDisabled(withIntent, true)).toBe(true)
    expect(actionDisabled(disabledIntent, false)).toBe(true)
  })

  test('failureOf 只读取分类字段并归一未知输入，不解析 message 猜分类', () => {
    expect(
      failureOf({ kind: 'forbidden', status: 403, code: 'payment.forbidden', message: 'denied' }),
    ).toEqual({ kind: 'forbidden', status: 403, code: 'payment.forbidden', message: 'denied' })
    expect(failureOf({ kind: '  ', message: 'x' })).toEqual({
      kind: 'unknown',
      message: 'x',
      status: 0,
      code: '',
    })
    expect(failureOf(new Error('boom'))).toEqual({
      kind: 'unknown',
      message: 'boom',
      status: 0,
      code: '',
    })
    const abort = new Error('aborted')
    abort.name = 'AbortError'
    expect(failureOf(abort)).toMatchObject({ kind: 'aborted', message: 'aborted' })
    expect(failureOf('offline')).toEqual({
      kind: 'unknown',
      message: 'offline',
      status: 0,
      code: '',
    })
    expect(failureOf(null)).toEqual({ kind: 'unknown', message: '', status: 0, code: '' })
  })

  test('formatFailure 输出 kind: message；无 message 时只保留 kind', () => {
    expect(formatFailure({ kind: 'forbidden', message: 'denied' })).toBe('forbidden: denied')
    expect(formatFailure({ kind: 'unavailable', message: '' })).toBe('unavailable')
    expect(formatFailure({ kind: '', message: 'x' })).toBe('unknown: x')
  })
})
