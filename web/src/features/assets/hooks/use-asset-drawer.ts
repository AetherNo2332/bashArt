import { useCallback, useState } from 'react'
import type { AssetItem } from '../model/types'

/**
 * 素材档案抽屉：直接展示列表里的真实行（`GET /assets/resources` 的行已含全部资源事实），
 * 不再额外 `catalog.get`（后端没有单资源 GET，目录条目 GET 也不含资源绑定）。
 * 关闭即清空，不缓存跨账号详情；不做额外 IO。
 */
export interface AssetDrawerApi {
  asset: AssetItem | null
  assetId: string | null
  loading: boolean
  open: (asset: AssetItem) => void
  close: () => void
}

export function useAssetDrawer(): AssetDrawerApi {
  const [asset, setAsset] = useState<AssetItem | null>(null)

  const open = useCallback((next: AssetItem) => setAsset(next), [])
  const close = useCallback(() => setAsset(null), [])

  return { asset, assetId: asset?.id ?? null, loading: false, open, close }
}
