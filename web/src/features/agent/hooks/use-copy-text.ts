import { useCallback, useEffect, useRef, useState } from 'react'
import { useDevice } from '@/shared/device/device-context'

/**
 * 复制文本：剪贴板写入在 hook 层完成，视图只接 copied / failed 状态与回调。
 * 写入原语经设备端口注入；成功 / 失败都复位提示（1600ms），不抛错打断面板。
 * 可选传入触发按钮：复制后归还焦点（键盘用户不丢位置）。
 */

export interface CopyText {
  copied: boolean
  failed: boolean
  copy: (text: string, buttonEl?: HTMLElement | null) => void
}

const RESET_DELAY = 1600

export function useCopyText(): CopyText {
  const device = useDevice()
  const [copied, setCopied] = useState(false)
  const [failed, setFailed] = useState(false)
  const timer = useRef<number | undefined>(undefined)

  const clearTimer = useCallback(() => {
    window.clearTimeout(timer.current)
  }, [])

  useEffect(() => clearTimer, [clearTimer])

  const copy = useCallback(
    (text: string, buttonEl?: HTMLElement | null) => {
      clearTimer()
      setCopied(false)
      setFailed(false)
      device.clipboard
        .writeText(text)
        .then(() => setCopied(true))
        .catch(() => setFailed(true))
        .finally(() => {
          timer.current = window.setTimeout(() => {
            setCopied(false)
            setFailed(false)
          }, RESET_DELAY)
        })
      if (buttonEl) buttonEl.focus({ preventScroll: true })
    },
    [device, clearTimer],
  )

  return { copied, failed, copy }
}
