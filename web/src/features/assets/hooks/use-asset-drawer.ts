import { useCallback, useEffect, useState } from 'react'
import type { AssetsPorts } from '../model/ports'
import type { AssetItem } from '../model/types'

/**
 * 素材档案抽屉：详情经端口读取；关闭即清空，不缓存跨账号详情。
 */
export interface AssetDrawerApi {
  asset: AssetItem | null
  assetId: string | null
  loading: boolean
  open: (id: string) => void
  close: () => void
}

export function useAssetDrawer(ports: AssetsPorts): AssetDrawerApi {
  const [assetId, setAssetId] = useState<string | null>(null)
  const [asset, setAsset] = useState<AssetItem | null>(null)
  const [loading, setLoading] = useState(false)

  const open = useCallback((id: string) => setAssetId(id), [])
  const close = useCallback(() => {
    setAssetId(null)
    setAsset(null)
  }, [])

  useEffect(() => {
    if (assetId === null || !ports.available) {
      setAsset(null)
      setLoading(false)
      return
    }
    const controller = new AbortController()
    setLoading(true)
    ports.catalog
      .get(assetId, controller.signal)
      .then((result) => {
        if (!controller.signal.aborted) setAsset(result)
      })
      .catch(() => {
        if (!controller.signal.aborted) setAsset(null)
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [assetId, ports])

  return { asset, assetId, loading, open, close }
}
