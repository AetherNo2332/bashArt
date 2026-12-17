import { MoreHorizontal } from 'lucide-react'
import { useT } from '@/i18n/react'
import {
  Dropdown,
  DropdownItem,
  DropdownSeparator,
} from '@/shared/ui/dropdown'
import { Tag } from '@/shared/ui/tag'
import { cn } from '@/shared/ui/cn'
import type { AssetItem } from '../model/types'
import { assetIcon } from './asset-icon'
import { ASSET_LABEL_KEYS } from './asset-labels'

export interface AssetCardProps {
  asset: AssetItem
  selected: boolean
  onSelect: (id: string, shiftKey: boolean) => void
  onEdit: (asset: AssetItem) => void
  onCopy: (asset: AssetItem) => void
  onDownload: (asset: AssetItem) => void
  onMoveToCategory: (asset: AssetItem) => void
  onMoveToTrash: (asset: AssetItem) => void
  onRestore: (asset: AssetItem) => void
  onPurge: (asset: AssetItem) => void
  onOpen: (asset: AssetItem) => void
  available: boolean
}

/** 素材卡片：类型化封面占位、标题、标签、选中态、卡片菜单。 */
export function AssetCard(props: AssetCardProps) {
  const t = useT()
  const {
    asset,
    selected,
    onSelect,
    onEdit,
    onCopy,
    onDownload,
    onMoveToCategory,
    onMoveToTrash,
    onRestore,
    onPurge,
    onOpen,
    available,
  } = props
  const Icon = assetIcon(asset.kind)
  const trashed = asset.status === 'trash'

  return (
    <div
      data-asset-id={asset.id}
      onClick={(event) => {
        onSelect(asset.id, event.shiftKey)
        onOpen(asset)
      }}
      className={cn(
        'group relative flex cursor-pointer flex-col gap-2 rounded-2xl border bg-surface p-2',
        selected ? 'border-accent shadow-sm' : 'border-line hover:border-line-strong',
      )}
    >
      <div className="flex aspect-[4/3] items-center justify-center rounded-md bg-sunken">
        <Icon className="size-8 text-faint" aria-hidden />
      </div>
      <div className="min-w-0">
        <p className="truncate text-heading font-semibold text-fg">{asset.name}</p>
        <p className="truncate text-caption text-muted">{t(ASSET_LABEL_KEYS.cover[asset.kind])}</p>
      </div>
      {asset.tags.length > 0 ? (
        <div className="flex flex-wrap gap-1">
          {asset.tags.slice(0, 2).map((tag) => (
            <Tag key={tag} variant="filter">
              {tag}
            </Tag>
          ))}
        </div>
      ) : null}

      <div className="absolute right-2 top-2">
        <Dropdown
          trigger={
            <button
              type="button"
              aria-label={t('assets.card.edit')}
              disabled={!available}
              onClick={(event) => event.stopPropagation()}
              className="inline-flex size-7 items-center justify-center rounded-md bg-line-subtle text-fg opacity-0 transition-opacity group-hover:opacity-100 disabled:cursor-not-allowed disabled:opacity-0"
            >
              <MoreHorizontal />
            </button>
          }
          align="end"
        >
          <DropdownItem disabled={!available} onSelect={() => onEdit(asset)}>
            {t('assets.card.edit')}
          </DropdownItem>
          <DropdownItem disabled={!available} onSelect={() => onCopy(asset)}>
            {t('assets.card.copy')}
          </DropdownItem>
          <DropdownItem disabled={!available} onSelect={() => onDownload(asset)}>
            {t('assets.card.download')}
          </DropdownItem>
          <DropdownItem disabled={!available} onSelect={() => onMoveToCategory(asset)}>
            {t('assets.card.moveToCategory')}
          </DropdownItem>
          <DropdownSeparator />
          {trashed ? (
            <>
              <DropdownItem disabled={!available} onSelect={() => onRestore(asset)}>
                {t('assets.trash.restore')}
              </DropdownItem>
              <DropdownItem disabled={!available} destructive onSelect={() => onPurge(asset)}>
                {t('assets.card.deleteForever')}
              </DropdownItem>
            </>
          ) : (
            <DropdownItem disabled={!available} destructive onSelect={() => onMoveToTrash(asset)}>
              {t('assets.card.moveToTrash')}
            </DropdownItem>
          )}
        </Dropdown>
      </div>
    </div>
  )
}
