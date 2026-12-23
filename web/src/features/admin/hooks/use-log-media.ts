import { useCallback, useEffect, useRef, useState } from 'react'
import { useDevice } from '@/shared/device/device-context'
import type { AdminPorts } from '../model/ports'
import type { AdminRow } from '../model/types'

/**
 * 调用日志媒体预览 / 下载状态：经端口取回字节，再走设备下载轴创建 / 回收对象 URL。
 *
 * 视图只收 `preview` / `loading` 与 `openPreview` / `download` / `close`；
 * 不直接触碰 `URL.*` 原语。未接通 / 无媒体返回 `null`，由调用方如实提示，不假装成功。
 * 同一日志的字节在会话内复用，避免每次点击重复拉取。
 */
export interface LogMediaPreview {
  id: string
  kind: string
  url: string
  filename: string
}

export function useLogMedia(ports: AdminPorts) {
  const device = useDevice()
  const [preview, setPreview] = useState<LogMediaPreview | null>(null)
  const [loading, setLoading] = useState(false)
  const blobCache = useRef<{ id: string; blob: Blob } | null>(null)

  const resolveBlob = useCallback(
    async (id: string): Promise<Blob | null> => {
      if (blobCache.current?.id === id) return blobCache.current.blob
      const blob = await ports.readCallLogMedia(id)
      if (blob === null) return null
      blobCache.current = { id, blob }
      return blob
    },
    [ports],
  )

  const openPreview = useCallback(
    async (row: AdminRow): Promise<boolean> => {
      const id = String(row.id ?? '')
      setLoading(true)
      try {
        const blob = await resolveBlob(id)
        if (blob === null) return false
        const url = device.download.createObjectUrl(blob)
        const filename = String(row.mediaName ?? '') || `log-${id}`
        setPreview((current) => {
          if (current) device.download.revokeObjectUrl(current.url)
          return { id, kind: String(row.mediaKind ?? ''), url, filename }
        })
        return true
      } finally {
        setLoading(false)
      }
    },
    [device, resolveBlob],
  )

  const download = useCallback(
    async (row: AdminRow): Promise<boolean> => {
      const id = String(row.id ?? '')
      setLoading(true)
      try {
        const blob = await resolveBlob(id)
        if (blob === null) return false
        const filename = String(row.mediaName ?? '') || `log-${id}`
        const url = device.download.createObjectUrl(blob)
        try {
          device.download.triggerDownload(url, filename)
        } finally {
          device.download.revokeObjectUrl(url)
        }
        return true
      } finally {
        setLoading(false)
      }
    },
    [device, resolveBlob],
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

  return { preview, loading, openPreview, download, close }
}
