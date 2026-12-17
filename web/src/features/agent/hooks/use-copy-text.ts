import { useCallback, useState } from 'react'
import { useDevice } from '@/shared/device/device-context'

/**
 * 复制文本：剪贴板写入在 hook 层完成，视图只接 copied 状态与回调。
 * 写入原语经设备端口注入；成功 / 失败都复位提示（1600ms），不抛错打断面板。
 */

export interface CopyText {
  copied: boolean
  copy: (text: string) => void
}

export function useCopyText(): CopyText {
  const device = useDevice()
  const [copied, setCopied] = useState(false)

  const copy = useCallback(
    (text: string) => {
      const mark = () => {
        setCopied(true)
        window.setTimeout(() => setCopied(false), 1600)
      }
      device.clipboard
        .writeText(text)
        .then(mark)
        .catch(() => mark())
    },
    [device],
  )

  return { copied, copy }
}
