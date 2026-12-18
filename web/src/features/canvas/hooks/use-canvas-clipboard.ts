import { useCallback } from 'react'

/**
 * 剪贴板是 IO，只出现在 hooks 层；UI 只拿到 `copyText`。
 * 失败不抛出（浏览器权限被拒时静默返回 false），调用方决定是否提示。
 */
export function useCanvasClipboard() {
  const copyText = useCallback(async (text: string): Promise<boolean> => {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      return false
    }
  }, [])

  return { copyText }
}