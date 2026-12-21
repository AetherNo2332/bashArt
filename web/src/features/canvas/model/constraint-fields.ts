import type { FieldValue, NodeType, Surface } from './types'
import { findDeclaration } from './field-declarations'

/**
 * 字段写入的本地预检（纯函数、零 IO、无 React）。
 *
 * 校验项全部从字段声明派生：未声明 / 面不可写 / 静态枚举非法 / 必填为空。
 * 外部候选（`optionsFrom=capability|modelCatalog`）的取值集合来自能力目录，不在本地做静态枚举判定，
 * 由面板候选控件 + 服务端写核按当前模型能力校验。
 * 未知类型 fail-closed（空表 → field_undeclared）；服务端写核仍是唯一权威。
 */

export type FieldWriteReason =
  | 'field_undeclared'
  | 'surface_not_writable'
  | 'enum_invalid'
  | 'required_empty'

export type FieldWriteResult = { ok: true } | { ok: false; reason: FieldWriteReason }

function isEmpty(value: FieldValue | undefined): boolean {
  return value === undefined || value === null || value === ''
}

export function evaluateFieldWrite(
  type: NodeType,
  key: string,
  value: FieldValue | undefined,
  surface: Surface,
): FieldWriteResult {
  const declaration = findDeclaration(type, key)
  if (!declaration) return { ok: false, reason: 'field_undeclared' }
  if (!declaration.writers.includes(surface)) {
    return { ok: false, reason: 'surface_not_writable' }
  }
  if (declaration.required && isEmpty(value)) {
    return { ok: false, reason: 'required_empty' }
  }
  if (declaration.kind === 'enum' && declaration.values) {
    if (value === undefined || !declaration.values.includes(String(value))) {
      return { ok: false, reason: 'enum_invalid' }
    }
  }
  return { ok: true }
}
