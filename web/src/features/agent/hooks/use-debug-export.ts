import { useCallback } from 'react'
import { useDevice } from '@/shared/device/device-context'

/**
 * 调试 JSON 导出：把本地外壳状态序列化为文件下载。
 * 不含密钥 / Cookie；导出内容仅为当前会话与审批快照的调试副本。
 * 对象 URL 与下载触发经设备端口注入；Blob 构造与 JSON 格式化在本 hook，视图只接回调。
 */

export interface DebugExport {
  exportJson: (payload: unknown) => void
}

export function useDebugExport(): DebugExport {
  const device = useDevice()

  const exportJson = useCallback(
    (payload: unknown) => {
      const blob = new Blob([JSON.stringify(payload, null, 2)], { type: 'application/json' })
      const url = device.download.createObjectUrl(blob)
      try {
        device.download.triggerDownload(url, 'agent-debug.json')
      } finally {
        device.download.revokeObjectUrl(url)
      }
    },
    [device],
  )

  return { exportJson }
}
