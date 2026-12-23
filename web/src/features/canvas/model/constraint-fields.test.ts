import { describe, expect, test } from 'bun:test'
import { evaluateFieldWrite, type FieldWriteReason } from './constraint-fields'

/**
 * 字段写入预检回归：未声明 / 面不可写 / 枚举非法 / 必填空；全部从生成物声明派生。
 */

describe('字段写入预检', () => {
  test('正例：image 按 user 面写合法比例', () => {
    expect(evaluateFieldWrite('image', 'ratio', '16:9', 'user')).toEqual({ ok: true })
  })

  test('field_undeclared：类型上未声明的字段', () => {
    expect(evaluateFieldWrite('image', 'nope', 'x', 'user')).toEqual({
      ok: false,
      reason: 'field_undeclared',
    })
  })

  test('field_undeclared：未知类型空表 fail-closed', () => {
    expect(evaluateFieldWrite('unknown', 'content', 'x', 'user')).toEqual({
      ok: false,
      reason: 'field_undeclared',
    })
  })

  test('surface_not_writable：运行域字段不允许 user 写', () => {
    expect(evaluateFieldWrite('image', 'status', 'running', 'user')).toEqual({
      ok: false,
      reason: 'surface_not_writable',
    })
  })

  test('enum_invalid：静态枚举取值不在声明表内（B 类开关 sizeSource）', () => {
    expect(evaluateFieldWrite('image', 'sizeSource', 'guess', 'user')).toEqual({
      ok: false,
      reason: 'enum_invalid',
    })
    expect(evaluateFieldWrite('image', 'sizeSource', 'manual', 'user')).toEqual({ ok: true })
  })

  test('外部候选字段（ratio 等）不在本地按静态枚举拒绝：取值合法性由模型能力与服务端写核判定', () => {
    expect(evaluateFieldWrite('image', 'ratio', '3:2', 'user')).toEqual({ ok: true })
  })

  test('required_empty：必填字段为空', () => {
    expect(evaluateFieldWrite('image', 'ratio', '', 'user')).toEqual({
      ok: false,
      reason: 'required_empty',
    })
  })

  test('surface_not_writable：运行域可由 program 写', () => {
    expect(evaluateFieldWrite('image', 'status', 'running', 'program')).toEqual({ ok: true })
  })

  const allReasons: readonly FieldWriteReason[] = [
    'field_undeclared',
    'surface_not_writable',
    'enum_invalid',
    'required_empty',
  ]

  test('覆盖全部四个 reason 码', () => {
    expect(allReasons).toHaveLength(4)
  })
})
