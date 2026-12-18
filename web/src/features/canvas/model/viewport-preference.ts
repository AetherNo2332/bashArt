import { clampScale } from './viewport'
import type { ViewportState } from './viewport'

/**
 * 视口相机本机偏好（纯 TS，编解码 + 校验）。
 *
 * 归属：这是**本机 UI 偏好**，不是画布文档数据（设计 §3.1 澄清②）：
 * - 不落库、不进文档/历史/导出、不跨设备同步；
 * - 存储键按 `(账号 scope, canvasId)` 隔离由存储适配器负责（`services/storage/viewport-preference-local.ts`）；
 * - 装配层经 `CanvasSessionPorts.viewportPreference` 注入，由 `hooks/use-viewport-preference.ts`
 *   在 CanvasPage 首次挂载时读出初始 pose、提交帧时写回；
 * - 解析失败/版本不符一律返回 null（调用方回退 `{0,0,1}` / fit），不因坏偏好阻塞画布打开。
 */

export const VIEWPORT_PREFERENCE_VERSION = 1

/** 存盘形状：带版本号，后续扩展字段不破坏旧数据。 */
interface StoredViewportPreferenceV1 {
  v: typeof VIEWPORT_PREFERENCE_VERSION
  x: number
  y: number
  scale: number
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

/** 解析存储里的 raw 字符串为视口位姿；无效返回 null，scale 夹到画布合法区间。 */
export function parseViewportPreference(raw: string | null | undefined): ViewportState | null {
  if (typeof raw !== 'string' || raw.length === 0) return null
  let data: unknown
  try {
    data = JSON.parse(raw)
  } catch {
    return null
  }
  if (!isRecord(data)) return null
  if (data.v !== VIEWPORT_PREFERENCE_VERSION) return null
  const { x, y, scale } = data
  if (typeof x !== 'number' || typeof y !== 'number' || typeof scale !== 'number') return null
  if (!Number.isFinite(x) || !Number.isFinite(y) || !Number.isFinite(scale)) return null
  if (scale <= 0) return null
  return { x, y, scale: clampScale(scale) }
}

/** 序列化视口位姿为存盘字符串（与 parseViewportPreference 互逆）。 */
export function serializeViewportPreference(pose: ViewportState): string {
  const payload: StoredViewportPreferenceV1 = {
    v: VIEWPORT_PREFERENCE_VERSION,
    x: pose.x,
    y: pose.y,
    scale: pose.scale,
  }
  return JSON.stringify(payload)
}