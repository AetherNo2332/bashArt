import { Inbox, Trash2 } from 'lucide-react'
import { useT } from '@/i18n/react'
import { densityMinWidth } from '../model/density'
import type { AssetCapabilityFlags } from '../model/ports'
import type { AssetDensity, AssetItem } from '../model/types'
import type { AssetSelectionApi } from '../hooks/use-asset-selection'
import { AssetCard } from './asset-card'
import { AssetEmptyState } from './empty-state'

export interface AssetGridProps {
  items: AssetItem[]
  selection: AssetSelectionApi
  density: AssetDensity
  trashed: boolean
  /** 关键词 / 类型 / 分类 / 文件夹等筛选是否生效（用于区分“无匹配”与“库为空”）。 */
  hasFilter: boolean
  available: boolean
  capabilities: AssetCapabilityFlags
  /** 批量选择模式：单击只切换选中，不打开抽屉。 */
  multiSelect: boolean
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
    hasFilter,
    available,
    capabilities,
    multiSelect,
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
    if (trashed) {
      return (
        <AssetEmptyState
          icon={Trash2}
          title={t('assets.empty.trashTitle')}
          body={t('assets.empty.trashBody')}
        />
      )
    }
    if (hasFilter) {
      return <AssetEmptyState icon={Inbox} title={t('assets.empty.noMatch')} />
    }
    return (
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
          onSelect={(id, shiftKey) =>
            multiSelect ? selection.toggle(id) : selection.selectWithShift(id, shiftKey, visibleIds)
          }
          onEdit={onEdit}
          onCopy={onCopy}
          onDownload={onDownload}
          onMoveToCategory={onMoveToCategory}
          onMoveToTrash={onMoveToTrash}
          onRestore={onRestore}
          onPurge={onPurge}
          onOpen={multiSelect ? () => undefined : onOpen}
          available={available}
          capabilities={capabilities}
        />
      ))}
    </div>
  )
}
