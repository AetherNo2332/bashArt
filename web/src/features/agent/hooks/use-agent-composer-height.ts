import { useCallback, useEffect, useRef, useState } from 'react'

/**
 * 输入框自适应高度：60–240px 区间，按 scrollHeight 测量；把手拖拽 / 键盘微调为手动覆盖，
 * 重新输入时回到自动测量。测量与监听归 hook；textarea 只接 ref 与 onInput（G16）。
 */

export const COMPOSER_MIN_HEIGHT = 60
export const COMPOSER_MAX_HEIGHT = 240

export interface ComposerHeight {
  ref: React.RefObject<HTMLTextAreaElement | null>
  height: number
  onInput: () => void
  onHandlePointerDown: (event: React.PointerEvent) => void
  nudgeHeight: (delta: number) => void
}

function clampHeight(value: number): number {
  return Math.min(COMPOSER_MAX_HEIGHT, Math.max(COMPOSER_MIN_HEIGHT, value))
}

export function useAgentComposerHeight(): ComposerHeight {
  const ref = useRef<HTMLTextAreaElement | null>(null)
  const [height, setHeight] = useState(COMPOSER_MIN_HEIGHT)
  const manualRef = useRef<number | null>(null)

  const measure = useCallback(() => {
    const el = ref.current
    if (!el) return
    el.style.height = 'auto'
    setHeight(clampHeight(el.scrollHeight))
  }, [])

  useEffect(() => {
    measure()
  }, [measure])

  const onInput = useCallback(() => {
    manualRef.current = null
    measure()
  }, [measure])

  const nudgeHeight = useCallback((delta: number) => {
    setHeight((current) => {
      const next = clampHeight(current + delta)
      manualRef.current = next
      return next
    })
  }, [])

  const onHandlePointerDown = useCallback(
    (event: React.PointerEvent) => {
      event.preventDefault()
      const startY = event.clientY
      const startHeight = ref.current ? height : COMPOSER_MIN_HEIGHT
      const move = (ev: PointerEvent) => {
        const next = clampHeight(startHeight + (startY - ev.clientY))
        manualRef.current = next
        setHeight(next)
      }
      const up = () => {
        window.removeEventListener('pointermove', move)
        window.removeEventListener('pointerup', up)
      }
      window.addEventListener('pointermove', move)
      window.addEventListener('pointerup', up)
    },
    [height],
  )

  return { ref, height, onInput, onHandlePointerDown, nudgeHeight }
}
