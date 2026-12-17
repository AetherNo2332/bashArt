/**
 * 诊断面板常量与纯规则（不碰 IO / React）。
 * 数值口径对齐老项目：时间窗 4 档、客户端事件上限 500、问题描述上限 1000。
 */

export const DIAGNOSTIC_WINDOWS = ['15m', '30m', '1h', '24h'] as const
export type DiagnosticWindow = (typeof DIAGNOSTIC_WINDOWS)[number]

export const MAX_DIAGNOSTIC_EVENTS = 500
export const MAX_DIAGNOSTIC_DESCRIPTION = 1000

export function isDiagnosticWindow(value: string): value is DiagnosticWindow {
  return (DIAGNOSTIC_WINDOWS as readonly string[]).includes(value)
}

/** 描述超长判定；返回剩余可输入字数（负数表示超出）。 */
export function diagnoseDescription(description: string): { ok: boolean; remaining: number } {
  const remaining = MAX_DIAGNOSTIC_DESCRIPTION - description.length
  return { ok: remaining >= 0, remaining }
}
