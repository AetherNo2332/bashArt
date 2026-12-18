import { Inbox, Trash2 } from 'lucide-react'
import { useT } from '@/i18n/react'
import { densityMinWidth } from '../model/density'
import type { AssetDensity, AssetItem } from '../model/types'
import type { AssetSelectionApi } from '../hooks/use-asset-selection'
import { AssetCard } from './asset-card'
import { AssetEmptyState } from './empty-state'

export interface AssetGridProps {
  items: AssetItem[]
  selection: AssetSelectionApi
  density: AssetDensity
  trashed: boolean
  hasKeyword: boolean
  available: boolean
  loading: boolean
  onEdit: (asset: AssetItem) => void
  onCopy: (asset: AssetItem) => void
  onDownload: (asset: AssetItem) => void
  onMoveToCategory: (asset: AssetItem) => void
  onMoveToTrash: (asset: AssetItem) => void
  onRestore: (asset: AssetItem) => void
  onPurge: (asset: AssetItem) => void
  onOpen: (asset: AssetItem) => void
}

/** 素材网格：密度档位决定最小列宽；空态区分无素材 / 回收站空 / 无匹配。 */
export function AssetGrid(props: AssetGridProps) {
  const t = useT()
  const {
    items,
    selection,
    density,
    trashed,
    hasKeyword,
    available,
    loading,
    onEdit,
    onCopy,
    onDownload,
    onMoveToCategory,
    onMoveToTrash,
    onRestore,
    onPurge,
    onOpen,
  } = props

  if (loading) {
    return (
      <div
        role="status"
        aria-busy="true"
        className="flex h-full items-center justify-center text-body text-muted"
      >
        {t('assets.common.loading')}
      </div>
    )
  }

  if (items.length === 0) {
    if (hasKeyword) {
      return <AssetEmptyState icon={Inbox} title={t('assets.empty.noMatch')} />
    }
    return trashed ? (
      <AssetEmptyState
        icon={Trash2}
        title={t('assets.empty.trashTitle')}
        body={t('assets.empty.trashBody')}
      />
    ) : (
      <AssetEmptyState
        icon={Inbox}
        title={t('assets.empty.libraryTitle')}
        body={t('assets.empty.libraryBody')}
      />
    )
  }

  const minWidth = densityMinWidth(density)
  const visibleIds = items.map((asset) => asset.id)

  return (
    <div
      className="grid min-h-0 flex-1 gap-x-4 gap-y-5 overflow-y-auto"
      style={{ gridTemplateColumns: `repeat(auto-fill, minmax(${minWidth}px, 1fr))` }}
    >
      {items.map((asset) => (
        <AssetCard
          key={asset.id}
          asset={asset}
          selected={selection.isSelected(asset.id)}
          onSelect={(id, shiftKey) => selection.selectWithShift(id, shiftKey, visibleIds)}
          onEdit={onEdit}
          onCopy={onCopy}
          onDownload={onDownload}
          onMoveToCategory={onMoveToCategory}
          onMoveToTrash={onMoveToTrash}
          onRestore={onRestore}
          onPurge={onPurge}
          onOpen={onOpen}
          available={available}
        />
      ))}
    </div>
  )
}
