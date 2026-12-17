import type { FeatureKey } from './route-paths'
import { preloadFeature } from './route-modules'
import {
  BACKGROUND_PREFETCH_ORDER,
  connectionAllowsPrefetch,
  runIdlePrefetch,
  type NetworkInformationLike,
} from './route-prefetch-core'

let started = false

/** 只启动一次；真正计时由首屏内容提交后的 first-screen 信号触发（见 mount.tsx）。 */
export function startBackgroundPrefetch(current: FeatureKey | null): void {
  if (started) return
  started = true
  if (typeof window === 'undefined') return
  const navigatorWithConnection = window.navigator as Navigator & { connection?: NetworkInformationLike }
  if (!connectionAllowsPrefetch(navigatorWithConnection.connection, navigatorWithConnection.onLine)) return
  const tasks = BACKGROUND_PREFETCH_ORDER.filter((key) => key !== current).map((key) => () => preloadFeature(key))
  const idle = (callback: () => void): void => {
    if (typeof window.requestIdleCallback === 'function') {
      window.requestIdleCallback(callback, { timeout: 2000 })
    } else {
      globalThis.setTimeout(callback, 120)
    }
  }
  runIdlePrefetch(tasks, idle)
}

export { connectionAllowsPrefetch, runIdlePrefetch }