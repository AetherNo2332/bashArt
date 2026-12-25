import { describe, expect, test } from 'bun:test'
import type { AdminRow, ConfigField } from './types'
import { draftValid, validateDraft, validateFieldValue } from './validation'

const TEXT_FIELD: ConfigField = { key: 'name', labelKey: 'admin.field.name', kind: 'text', required: true }
const NUMBER_FIELD: ConfigField = { key: 'count', labelKey: 'admin.field.count', kind: 'number', min: 1, max: 10 }
const JSON_FIELD: ConfigField = { key: 'flags', labelKey: 'admin.field.flags', kind: 'json' }
const SWITCH_FIELD: ConfigField = { key: 'enabled', labelKey: 'admin.field.enabled', kind: 'switch' }

describe('admin 表单校验', () => {
  test('必填文本为空返回 empty', () => {
    expect(validateFieldValue(TEXT_FIELD, '')).toBe('empty')
    expect(validateFieldValue(TEXT_FIELD, '  ')).toBe('empty')
  })

  test('必填文本非空通过', () => {
    expect(validateFieldValue(TEXT_FIELD, 'demo')).toBeNull()
  })

  test('数字非数值返回 invalid', () => {
    expect(validateFieldValue(NUMBER_FIELD, 'abc')).toBe('invalid')
  })

  test('数字越界返回 range', () => {
    expect(validateFieldValue(NUMBER_FIELD, 0)).toBe('range')
    expect(validateFieldValue(NUMBER_FIELD, 11)).toBe('range')
  })

  test('数字范围内通过', () => {
    expect(validateFieldValue(NUMBER_FIELD, 5)).toBeNull()
  })

  test('allowEmpty 数字留空通过；非空仍按 min/max 校验', () => {
    const optionalNumber: ConfigField = { ...NUMBER_FIELD, allowEmpty: true }
    expect(validateFieldValue(optionalNumber, null)).toBeNull()
    expect(validateFieldValue(optionalNumber, '')).toBeNull()
    expect(validateFieldValue(optionalNumber, '  ')).toBeNull()
    expect(validateFieldValue(optionalNumber, 0)).toBe('range')
    expect(validateFieldValue(optionalNumber, 11)).toBe('range')
    expect(validateFieldValue(optionalNumber, 5)).toBeNull()
    // 未声明 allowEmpty 的数字字段保持严格：空值仍是 invalid。
    expect(validateFieldValue(NUMBER_FIELD, null)).toBe('invalid')
    expect(validateFieldValue(NUMBER_FIELD, '')).toBe('invalid')
  })

  test('JSON 非法返回 json，合法通过', () => {
    expect(validateFieldValue(JSON_FIELD, '{bad')).toBe('json')
    expect(validateFieldValue(JSON_FIELD, '{"a": 1}')).toBeNull()
  })

  test('开关恒通过', () => {
    expect(validateFieldValue(SWITCH_FIELD, false)).toBeNull()
  })

  test('整份草稿校验聚合字段错误', () => {
    const draft: AdminRow = { name: '', count: 99, flags: '{"ok": true}' }
    const errors = validateDraft([TEXT_FIELD, NUMBER_FIELD, JSON_FIELD], draft)
    expect(errors.name).toBe('empty')
    expect(errors.count).toBe('range')
    expect(errors.flags).toBeUndefined()
  })

  test('draftValid 通过 / 失败', () => {
    expect(draftValid([TEXT_FIELD], { name: 'x' })).toBe(true)
    expect(draftValid([TEXT_FIELD], { name: '' })).toBe(false)
  })
})
