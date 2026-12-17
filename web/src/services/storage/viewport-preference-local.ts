/**
 * 视口相机本机偏好适配器（IO 层，仅装配层注入；features 内不得直接碰存储，守卫 G4）。
 *
 * 只做 raw 字符串的按 `(账号 scope, canvasId)` 读写；校验/序列化归
 * `features/canvas/model/viewport-preference.ts`。
 * 读写失败（隐私模式、配额、无 window）一律静默降级为「无偏好」，不阻塞画布打开。
 * 结构形状与 `CanvasSessionPorts.viewportPreference` 同构，避免 foundation 反向依赖 feature。
 */

const KEY_PREFIX = 'canvas.viewport.v1'

export interface ViewportPreferenceStoreShape {
  load(scope: string, canvasId: string): string | null
  save(scope: string, canvasId: string, raw: string): void
}

function keyOf(scope: string, canvasId: string): string {
  return `${KEY_PREFIX}:${scope}:${canvasId}`
}

function browserStorage(): Storage | null {
  if (typeof window === 'undefined') return null
  try {
    return window.localStorage
  } catch {
    return null
  }
}

export function createLocalViewportPreferenceStore(): ViewportPreferenceStoreShape {
  return {
    load(scope, canvasId) {
      const storage = browserStorage()
      if (!storage) return null
      try {
        return storage.getItem(keyOf(scope, canvasId))
      } catch {
        return null
      }
    },
    save(scope, canvasId, raw) {
      const storage = browserStorage()
      if (!storage) return
      try {
        storage.setItem(keyOf(scope, canvasId), raw)
      } catch {
        // 配额满 / 隐私模式：偏好丢失可接受，不上抛。
      }
    },
  }
}