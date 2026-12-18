import { describe, expect, test } from 'bun:test'
import {
  actionDisabled,
  exportReconciliationFilename,
  formatLocalDay,
  previousBusinessDay,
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
})