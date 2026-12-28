import { useCallback, useEffect, useState } from 'react'
import { useDevice } from '@/shared/device/device-context'
import type { AdminPorts } from '../model/ports'

/**
 * 后台资源预览状态：取回字节、经设备下载轴创建 / 回收对象 URL。
 *
 * 视图只收 `preview` 与 `open / close`；不直接触碰 `URL.*` 原语。
 * 字节由 `readStorageResourceFile` 端口取回；未接通返回 `null`，由调用方提示。
 */

export interface ResourcePreview {
  id: string
  kind: string
  url: string
  filename: string
}

export function useResourcePreview(ports: AdminPorts) {
  const device = useDevice()
  const [preview, setPreview] = useState<ResourcePreview | null>(null)

  const open = useCallback(
    async (row: { id?: unknown; kind?: unknown; objectKey?: unknown }): Promise<boolean> => {
      const blob = await ports.readStorageResourceFile(String(row.id))
      if (blob === null) return false
      const url = device.download.createObjectUrl(blob)
      const objectKey = typeof row.objectKey === 'string' ? row.objectKey : ''
      const filename = objectKey.split('/').filter(Boolean).at(-1) ?? String(row.id)
      setPreview((current) => {
        if (current) device.download.revokeObjectUrl(current.url)
        return { id: String(row.id), kind: String(row.kind), url, filename }
      })
      return true
    },
    [ports, device],
  )

  const close = useCallback(() => {
    setPreview((current) => {
      if (current) device.download.revokeObjectUrl(current.url)
      return null
    })
  }, [device])

  // 卸载时回收仍在持有的对象 URL。
  useEffect(
    () => () => {
      if (preview) device.download.revokeObjectUrl(preview.url)
    },
    [preview, device],
  )

  return { preview, open, close }
}
