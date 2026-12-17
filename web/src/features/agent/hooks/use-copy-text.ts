import { useCallback, useState } from 'react'

/**
 * 复制文本：剪贴板写入在 hook 层完成，视图只接 copied 状态与回调。
 * 剪贴板不可用时静默回落，不抛错打断面板。
 */

export interface CopyText {
  copied: boolean
  copy: (text: string) => void
}

export function useCopyText(): CopyText {
  const [copied, setCopied] = useState(false)

  const copy = useCallback((text: string) => {
    const mark = () => {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1600)
    }
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      navigator.clipboard
        .writeText(text)
        .then(mark)
        .catch(() => mark())
    } else {
      mark()
    }
  }, [])

  return { copied, copy }
}
