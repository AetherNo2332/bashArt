import { useCallback } from 'react'

/**
 * 调试 JSON 导出：把本地外壳状态序列化为文件下载。
 * 不含密钥 / Cookie；导出内容仅为当前会话与审批快照的调试副本。
 * DOM 构造在 hook 层，视图只接回调。
 */

export interface DebugExport {
  exportJson: (payload: unknown) => void
}

export function useDebugExport(): DebugExport {
  const exportJson = useCallback((payload: unknown) => {
    const blob = new Blob([JSON.stringify(payload, null, 2)], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = 'agent-debug.json'
    anchor.click()
    URL.revokeObjectURL(url)
  }, [])

  return { exportJson }
}
