import { useCallback, useEffect, useState } from 'react'
import type { ShortplayPorts } from '../model/ports'
import type { AssetSummary } from '../model/types'

/**
 * 资产与提取读模型：角色 / 道具 / 场景资产经端口读取；提取、出图、出音、重试、
 * 锁定动作经端口提交。后端未接入时列表为空，动作不可用（B-03 / B-04 / B-06）。
 */
export interface ShortplayAssetsApi {
  assets: AssetSummary[]
  loading: boolean
  error: string | null
  reload: () => void
  extract: () => Promise<void>
  requestImage: (assetId: string) => Promise<void>
  requestAudio: (assetId: string) => Promise<void>
  retry: (assetId: string) => Promise<void>
  toggleLock: (assetId: string, locked: boolean) => Promise<void>
}

export function useShortplayAssets(ports: ShortplayPorts, projectId: string): ShortplayAssetsApi {
  const [assets, setAssets] = useState<AssetSummary[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const reload = useCallback(() => {
    if (!ports.available || projectId === '') return
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    ports.assets
      .listAssets(projectId, controller.signal)
      .then((list) => setAssets(list))
      .catch((reason: unknown) => {
        if (controller.signal.aborted) return
        setError(reason instanceof Error ? reason.message : null)
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [ports, projectId])

  useEffect(() => {
    const dispose = reload()
    return dispose ?? undefined
  }, [reload])

  const extract = useCallback(async () => {
    if (!ports.available) return
    await ports.assets.extractAssets(projectId)
    reload()
  }, [ports, projectId, reload])

  const requestImage = useCallback(
    async (assetId: string) => {
      if (!ports.available) return
      await ports.assets.requestImage(assetId)
      reload()
    },
    [ports, reload],
  )

  const requestAudio = useCallback(
    async (assetId: string) => {
      if (!ports.available) return
      await ports.assets.requestAudio(assetId)
      reload()
    },
    [ports, reload],
  )

  const retry = useCallback(
    async (assetId: string) => {
      if (!ports.available) return
      await ports.assets.retryAsset(assetId)
      reload()
    },
    [ports, reload],
  )

  const toggleLock = useCallback(
    async (assetId: string, locked: boolean) => {
      if (!ports.available) return
      await ports.assets.setLocked(assetId, locked)
      reload()
    },
    [ports, reload],
  )

  return { assets, loading, error, reload, extract, requestImage, requestAudio, retry, toggleLock }
}
