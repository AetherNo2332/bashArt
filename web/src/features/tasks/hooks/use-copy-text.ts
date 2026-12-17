import { useCallback, useRef, useState } from 'react'
import { useDevice } from '@/shared/device/device-context'

/**
 * 剪贴板复制：复制语义归 hook（IO 不出现在视图层）。
 * 剪贴板不可用 / 写入失败时返回 false，由视图回退为不可用提示，不伪造成功。
 * 写入原语经设备端口注入；2s 复位提示的生命周期仍留在本 hook。
 */
export function useCopyText(): { copied: boolean; copy: (text: string) => Promise<boolean> } {
  const device = useDevice()
  const [copied, setCopied] = useState(false)
  const timer = useRef<number | null>(null)

  const copy = useCallback(
    async (text: string) => {
      if (text === '') return false
      try {
        await device.clipboard.writeText(text)
        setCopied(true)
        if (timer.current !== null) window.clearTimeout(timer.current)
        timer.current = window.setTimeout(() => setCopied(false), 2000)
        return true
      } catch {
        return false
      }
    },
    [device],
  )

  return { copied, copy }
}
