import { useCallback, useRef, useSyncExternalStore } from 'react'
import type { ViewportState } from '../model/viewport'
import type { ViewportController } from '../model/viewport-controller'

/**
 * 视口提交位姿的**按需细粒度订阅**（设计 §3.1 / §4.3）。
 *
 * 只有真正依赖提交位姿的叶子组件才调用它，`CanvasPage` / `NodeLayer` / `EdgeLayer`
 * 不订阅整份 committed pose；选择器返回值相等时 `useSyncExternalStore` 不触发提交，
 * 例如节点标题栏只看 `scale >= 阈值` 的布尔值、节点工具条只看紧凑档位。
 *
 * 快照缓存保证同一 committed pose 引用下返回稳定引用（useSyncExternalStore 硬约束）。
 */
export function useViewportCommitted<T>(
  controller: ViewportController,
  select: (pose: ViewportState) => T,
  isEqual: (a: T, b: T) => boolean = Object.is,
): T {
  const selectRef = useRef(select)
  selectRef.current = select
  const isEqualRef = useRef(isEqual)
  isEqualRef.current = isEqual
  const cacheRef = useRef<{ pose: ViewportState; value: T } | null>(null)

  const getSnapshot = useCallback(() => {
    const pose = controller.getCommittedPose()
    const next = selectRef.current(pose)
    const cache = cacheRef.current
    if (cache) {
      if (isEqualRef.current(cache.value, next)) {
        if (cache.pose !== pose) cacheRef.current = { pose, value: cache.value }
        return cache.value
      }
    }
    cacheRef.current = { pose, value: next }
    return next
  }, [controller])

  return useSyncExternalStore(controller.subscribeCommitted, getSnapshot, getSnapshot)
}