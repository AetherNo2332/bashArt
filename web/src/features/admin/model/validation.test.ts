import { describe, expect, test } from 'bun:test'
import type { AdminRow, ConfigField } from './types'
import { configById } from './route'
import { draftValid, validateDraft, validateFieldValue } from './validation'

const TEXT_FIELD: ConfigField = { key: 'name', labelKey: 'admin.field.name', kind: 'text', required: true }
const NUMBER_FIELD: ConfigField = { key: 'count', labelKey: 'admin.field.count', kind: 'number', min: 1, max: 10 }
const JSON_FIELD: ConfigField = { key: 'flags', labelKey: 'admin.field.flags', kind: 'json' }
const SWITCH_FIELD: ConfigField = { key: 'enabled', labelKey: 'admin.field.enabled', kind: 'switch' }
const AGENT_FIELDS = configById('agent')?.fields ?? []
const READ_CALLS_FIELD = AGENT_FIELDS.find((field) => field.key === 'max_read_calls_per_run')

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

  test('数字字段拒绝小数与非有限值；整数字符串可接受', () => {
    expect(validateFieldValue(NUMBER_FIELD, 5.5)).toBe('invalid')
    expect(validateFieldValue(NUMBER_FIELD, '5.5')).toBe('invalid')
    expect(validateFieldValue(NUMBER_FIELD, Number.POSITIVE_INFINITY)).toBe('invalid')
    expect(validateFieldValue(NUMBER_FIELD, ' 5 ')).toBeNull()
    expect(validateFieldValue(NUMBER_FIELD, '1e1')).toBeNull()
  })

  test('allowEmpty 数字留空通过；非空仍按 min/max 校验', () => {
    const optionalNumber: ConfigField = { ...NUMBER_FIELD, allowEmpty: true }
    expect(validateFieldValue(optionalNumber, null)).toBeNull()
    expect(validateFieldValue(optionalNumber, undefined)).toBeNull()
    expect(validateFieldValue(optionalNumber, '')).toBeNull()
    expect(validateFieldValue(optionalNumber, '  ')).toBeNull()
    expect(validateFieldValue(optionalNumber, 0)).toBe('range')
    expect(validateFieldValue(optionalNumber, 11)).toBe('range')
    expect(validateFieldValue(optionalNumber, 5)).toBeNull()
    expect(validateFieldValue(optionalNumber, 5.5)).toBe('invalid')
    // 未声明 allowEmpty 的数字字段保持严格：空值仍是 invalid。
    expect(validateFieldValue(NUMBER_FIELD, null)).toBe('invalid')
    expect(validateFieldValue(NUMBER_FIELD, '')).toBe('invalid')
    expect(validateFieldValue(NUMBER_FIELD, '  ')).toBe('invalid')
  })

  test('agent max_read_calls_per_run：1..200 整数通过，越界 / 小数 / 非数值拒绝，留空通过', () => {
    expect(READ_CALLS_FIELD).toBeDefined()
    const field = READ_CALLS_FIELD!
    expect(field.kind).toBe('number')
    expect(field.min).toBe(1)
    expect(field.max).toBe(200)
    expect(field.allowEmpty).toBe(true)

    expect(validateFieldValue(field, 1)).toBeNull()
    expect(validateFieldValue(field, 20)).toBeNull()
    expect(validateFieldValue(field, 200)).toBeNull()
    expect(validateFieldValue(field, '1')).toBeNull()
    expect(validateFieldValue(field, '200')).toBeNull()
    expect(validateFieldValue(field, 0)).toBe('range')
    expect(validateFieldValue(field, -1)).toBe('range')
    expect(validateFieldValue(field, 201)).toBe('range')
    expect(validateFieldValue(field, 20.5)).toBe('invalid')
    expect(validateFieldValue(field, '20.5')).toBe('invalid')
    expect(validateFieldValue(field, 'abc')).toBe('invalid')
    // 留空 = 未声明：不判 invalid，保存时不下发该键，由后端回落默认 20。
    expect(validateFieldValue(field, null)).toBeNull()
    expect(validateFieldValue(field, undefined)).toBeNull()
    expect(validateFieldValue(field, '')).toBeNull()
    expect(validateFieldValue(field, '  ')).toBeNull()
  })

  test('agent 整份草稿：旧 7 字段行缺 max_read_calls_per_run 留空通过；显式 0 仍按边界拒绝', () => {
    const legacyDraft: AdminRow = {
      max_steps_per_turn: 12,
      max_tool_calls_per_step: 8,
      max_queue_per_session: 10,
      max_queue_per_user: 20,
      max_tokens_per_step: 4096,
      max_cost_microcredits: 50000,
      context_window: 131072,
    }
    expect(validateDraft(AGENT_FIELDS, legacyDraft)).toEqual({})
    expect(draftValid(AGENT_FIELDS, legacyDraft)).toBe(true)
    expect(draftValid(AGENT_FIELDS, { ...legacyDraft, max_read_calls_per_run: 20 })).toBe(true)
    expect(validateDraft(AGENT_FIELDS, { ...legacyDraft, max_read_calls_per_run: 0 })).toEqual({
      max_read_calls_per_run: 'range',
    })
    expect(validateDraft(AGENT_FIELDS, { ...legacyDraft, max_read_calls_per_run: 201 })).toEqual({
      max_read_calls_per_run: 'range',
    })
    expect(validateDraft(AGENT_FIELDS, { ...legacyDraft, max_read_calls_per_run: '20.5' })).toEqual({
      max_read_calls_per_run: 'invalid',
    })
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
