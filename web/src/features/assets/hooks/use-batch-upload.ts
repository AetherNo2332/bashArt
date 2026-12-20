import { useCallback, useRef, useState } from 'react'
import type { AssetsPorts } from '../model/ports'
import type { AssetKind, UploadItem, UploadStatus } from '../model/types'
import { planBatches, UPLOAD_CONCURRENCY } from '../model/upload-queue'

export interface BatchUploadPrefs {
  folderId: string | null
  category: string
  tags: string[]
}

export interface BatchUploadEntry {
  name: string
  sizeBytes: number
  kind: AssetKind
}

/**
 * 批量上传队列：并发批次由 upload-queue 纯逻辑规划（4 并发）。
 * 真实字节上传需要 ingest 分片 / 合并 / 直传登记三轴全部接通；当前域端口不携带文件字节，
 * 装配层明确 `capabilities.upload=false`，因此 `enabled=false`，弹窗渲染 disabled 占位与缺口
 * 文案，不把失败伪装成成功。
 */
export interface BatchUploadApi {
  items: UploadItem[]
  enabled: boolean
  concurrency: number
  addEntries: (entries: BatchUploadEntry[]) => void
  retry: (key: string) => void
  removeEntry: (key: string) => void
  clearDone: () => void
  start: (prefs: BatchUploadPrefs) => void
}

export function useBatchUpload(ports: AssetsPorts): BatchUploadApi {
  const [items, setItems] = useState<UploadItem[]>([])
  const counter = useRef(0)

  const patchItem = useCallback((key: string, patch: Partial<UploadItem>) => {
    setItems((prev) => prev.map((item) => (item.key === key ? { ...item, ...patch } : item)))
  }, [])

  const addEntries = useCallback((entries: BatchUploadEntry[]) => {
    const next: UploadItem[] = entries.map((entry) => {
      counter.current += 1
      return {
        key: `entry-${counter.current}`,
        name: entry.name,
        sizeBytes: entry.sizeBytes,
        kind: entry.kind,
        status: 'queued' satisfies UploadStatus,
        progress: 0,
        error: null,
      }
    })
    setItems((prev) => [...prev, ...next])
  }, [])

  const retry = useCallback(
    (key: string) => patchItem(key, { status: 'queued', progress: 0, error: null }),
    [patchItem],
  )

  const removeEntry = useCallback((key: string) => {
    setItems((prev) => prev.filter((item) => item.key !== key))
  }, [])

  const clearDone = useCallback(() => {
    setItems((prev) => prev.filter((item) => item.status !== 'done'))
  }, [])

  const start = useCallback(
    (prefs: BatchUploadPrefs) => {
      if (!ports.available || !ports.capabilities.upload) return
      const pending = items.filter((item) => item.status === 'queued' || item.status === 'failed')
      const batches = planBatches(pending.map((item) => item.key), UPLOAD_CONCURRENCY)
      for (const batch of batches) {
        void Promise.all(
          batch.keys.map(async (key) => {
            const entry = items.find((item) => item.key === key)
            if (!entry) return
            patchItem(key, { status: 'uploading', progress: 10 })
            try {
              await ports.ingest.registerDirect(
                {
                  uploadKey: key,
                  fileName: entry.name,
                  sizeBytes: entry.sizeBytes,
                  kind: entry.kind,
                  folderId: prefs.folderId,
                  category: prefs.category,
                  tags: prefs.tags,
                },
              )
              patchItem(key, { status: 'done', progress: 100, error: null })
            } catch (reason) {
              patchItem(key, {
                status: 'failed',
                error: reason instanceof Error ? reason.message : null,
              })
            }
          }),
        )
      }
    },
    [ports, items, patchItem],
  )

  return {
    items,
    enabled: ports.available && ports.capabilities.upload,
    concurrency: UPLOAD_CONCURRENCY,
    addEntries,
    retry,
    removeEntry,
    clearDone,
    start,
  }
}
