import { useEffect, useRef } from 'react'
import { useDevice } from '@/shared/device/device-context'

/**
 * 页面可见性刷新占位：订阅可见性端口，回到前台时触发一次回调。
 *
 * 真实轮询（10s 有活动 / 60s 无活动，页面隐藏降频）待 B-02 / B-04 接入；
 * 本 hook 不挂定时器、不做 IO，只把可见性事件交给上层回调。
 */
export function useVisibilityRefresh(onVisible: () => void, active = true): void {
  const device = useDevice()
  const callbackRef = useRef(onVisible)
  callbackRef.current = onVisible

  useEffect(() => {
    if (!active) return
    const onVisibility = () => {
      if (device.visibility.current() === 'visible') callbackRef.current()
    }
    const unsubscribe = device.visibility.subscribe(onVisibility)
    return unsubscribe
  }, [active, device])
}
