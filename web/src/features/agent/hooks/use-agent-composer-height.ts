import { useCallback, useEffect, useRef, useState } from 'react'

/**
 * 输入框自适应高度：60–240px 区间，按 scrollHeight 测量。
 * 测量逻辑归 hook；textarea 只接 ref 与 onInput（G16）。
 */

const MIN_HEIGHT = 60
const MAX_HEIGHT = 240

export interface ComposerHeight {
  ref: React.RefObject<HTMLTextAreaElement | null>
  height: number
  onInput: () => void
}

export function useAgentComposerHeight(): ComposerHeight {
  const ref = useRef<HTMLTextAreaElement | null>(null)
  const [height, setHeight] = useState(MIN_HEIGHT)

  const measure = useCallback(() => {
    const el = ref.current
    if (!el) return
    el.style.height = 'auto'
    const next = Math.min(MAX_HEIGHT, Math.max(MIN_HEIGHT, el.scrollHeight))
    setHeight(next)
  }, [])

  useEffect(() => {
    measure()
  }, [measure])

  return { ref, height, onInput: measure }
}
