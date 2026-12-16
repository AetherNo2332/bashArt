import { useLayoutEffect, useRef, useState } from 'react'

export interface ElementSize {
  width: number
  height: number
}

/**
 * 实测元素尺寸（面板用：位置夹取要知道面板真实高宽）。
 *
 * 为什么在 hooks 而不是 ui：`ui/` 只渲染，测量与监听属于交互层（§7.10 禁共现对里的
 * "JSX + 全局监听"）。首次布局后立即量一次，之后由 `ResizeObserver` 跟随
 * （内容增减、换节点都只改尺寸，不改布局口径）。
 */
export function useElementSize<T extends HTMLElement>(): {
  ref: React.RefObject<T | null>
  size: ElementSize
} {
  const ref = useRef<T>(null)
  const [size, setSize] = useState<ElementSize>({ width: 0, height: 0 })

  useLayoutEffect(() => {
    const element = ref.current
    if (!element) return
    const measure = () => {
      const rect = element.getBoundingClientRect()
      setSize((previous) =>
        previous.width === rect.width && previous.height === rect.height
          ? previous
          : { width: rect.width, height: rect.height },
      )
    }
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(element)
    return () => observer.disconnect()
  }, [])

  return { ref, size }
}