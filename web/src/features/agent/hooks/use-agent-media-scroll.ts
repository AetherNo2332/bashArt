import { useEffect, useRef, type RefObject, type UIEvent } from 'react'

export function useAgentMediaScroll(
  conversationScrollRef: RefObject<HTMLDivElement | null>,
  hasMessages: boolean,
  sessionId: string,
) {
  const followBottom = useRef(true)
  // 异步媒体与审批卡会改变内容高度。仅在用户停留在底部时跟随。
  useEffect(() => {
    const el = conversationScrollRef.current
    const content = el?.firstElementChild
    if (!hasMessages || !el || !content || typeof ResizeObserver === 'undefined') return
    followBottom.current = true
    const observer = new ResizeObserver(() => {
      if (followBottom.current) el.scrollTop = el.scrollHeight
    })
    observer.observe(content)
    return () => observer.disconnect()
  }, [conversationScrollRef, hasMessages, sessionId])

  return ({ currentTarget: el }: UIEvent<HTMLDivElement>) => {
    followBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 64
  }
}
