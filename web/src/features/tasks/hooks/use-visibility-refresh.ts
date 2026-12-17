import { useEffect, useRef } from 'react'

/**
 * 页面可见性刷新占位：监听 `visibilitychange`，回到前台时触发一次回调。
 *
 * 真实轮询（10s 有活动 / 60s 无活动，页面隐藏降频）待 B-02 / B-04 接入；
 * 本 hook 不挂定时器、不做 IO，只把可见性事件交给上层回调。
 */
export function useVisibilityRefresh(onVisible: () => void, active = true): void {
  const callbackRef = useRef(onVisible)
  callbackRef.current = onVisible

  useEffect(() => {
    if (!active) return
    const onVisibility = () => {
      if (document.visibilityState === 'visible') callbackRef.current()
    }
    document.addEventListener('visibilitychange', onVisibility)
    return () => document.removeEventListener('visibilitychange', onVisibility)
  }, [active])
}
