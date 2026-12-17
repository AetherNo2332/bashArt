import { Button } from '@/shared/ui/button'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n/index'
import type { AssetKind, AssetSummary } from '../model/types'
import { ASSET_KIND_ORDER, groupAssets } from '../model/rules'
import { AssetCard } from './asset-card'
import { EmptyState } from './empty-state'

const GROUP_KEYS: Record<AssetKind, MessageKey> = {
  character: 'shortplay.detail.asset.group.character',
  prop: 'shortplay.detail.asset.group.prop',
  scene: 'shortplay.detail.asset.group.scene',
}

/** 资产与提取标签：角色 / 道具 / 场景分组卡片；提取入队与补缺操作占位（B-03 / B-04）。 */
export interface AssetsTabProps {
  assets: AssetSummary[]
  available: boolean
  onExtract: () => void
  onRequestImage: (assetId: string) => void
  onRequestAudio: (assetId: string) => void
  onRetry: (assetId: string) => void
  onToggleLock: (assetId: string, locked: boolean) => void
}

export function AssetsTab({
  assets,
  available,
  onExtract,
  onRequestImage,
  onRequestAudio,
  onRetry,
  onToggleLock,
}: AssetsTabProps) {
  const t = useT()
  const groups = groupAssets(assets)

  if (assets.length === 0) {
    return (
      <div className="flex flex-col gap-3">
        <div className="flex justify-end">
          <Button variant="default" disabled={!available} onClick={onExtract}>
            {t('shortplay.detail.asset.extract')}
          </Button>
        </div>
        <EmptyState title={t('shortplay.detail.asset.emptyTitle')} />
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex justify-end">
        <Button variant="default" disabled={!available} onClick={onExtract}>
          {t('shortplay.detail.asset.extract')}
        </Button>
      </div>
      {ASSET_KIND_ORDER.map((kind) => {
        const group = groups[kind]
        if (group.length === 0) return null
        return (
          <section key={kind} className="flex flex-col gap-2">
            <h2 className="text-caption font-medium text-muted">{t(GROUP_KEYS[kind])}</h2>
            <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
              {group.map((asset) => (
                <AssetCard
                  key={asset.id}
                  asset={asset}
                  available={available}
                  onRequestImage={onRequestImage}
                  onRequestAudio={onRequestAudio}
                  onRetry={onRetry}
                  onToggleLock={onToggleLock}
                />
              ))}
            </div>
          </section>
        )
      })}
    </div>
  )
}
