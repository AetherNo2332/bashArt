/**
 * 基础结果类型（无业务语义）：成功值或分类化失败。
 * 只做纯类型与辅助构造，不含 IO / 浏览器 API / 业务规则。
 */

export type Result<T, E> = { ok: true; value: T } | { ok: false; error: E }

export function ok<T>(value: T): { ok: true; value: T } {
  return { ok: true, value }
}

export function err<E>(error: E): { ok: false; error: E } {
  return { ok: false, error }
}