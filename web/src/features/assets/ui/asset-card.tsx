import { MoreHorizontal } from 'lucide-react'
import { useT } from '@/i18n/react'
import {
  Dropdown,
  DropdownItem,
  DropdownSeparator,
} from '@/shared/ui/dropdown'
import { Tag } from '@/shared/ui/tag'
import { cn } from '@/shared/ui/cn'
import type { AssetCapabilityFlags } from '../model/ports'
import type { AssetItem } from '../model/types'
import { assetIcon } from './asset-icon'
import { ASSET_LABEL_KEYS } from '../model/labels'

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
  capabilities: AssetCapabilityFlags
}

/**
 * 素材卡片：类型化封面占位、标题、标签、选中态、卡片菜单。
 * 后端 `Resource` 无 name 时标题显示诚实的“未命名素材”空态并露出真实资源 ID；
 * 未接通的编辑 / 复制 / 下载 / 移动 / 导入等菜单项恒 disabled，不出现可点无响应。
 */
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
    capabilities,
  } = props
  const Icon = assetIcon(asset.kind)
  const trashed = asset.status === 'trash'
  const canEdit = available && capabilities.edit
  const canFileOps = available && capabilities.fileOps
  const canLifecycle = available && capabilities.lifecycle
  const unnamed = asset.name.trim() === ''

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
        <p className="truncate text-heading font-semibold text-fg">
          {unnamed ? t('assets.card.unnamed') : asset.name}
        </p>
        <p className="truncate text-caption text-muted">{t(ASSET_LABEL_KEYS.cover[asset.kind])}</p>
        {unnamed ? <p className="truncate font-mono text-caption text-faint">{asset.id}</p> : null}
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
      {asset.deletionPending ? (
        <div className="flex flex-wrap items-center gap-1">
          <Tag tone="warning">{t('assets.trash.deletionPending')}</Tag>
          {asset.deletionError !== '' ? (
            <span className="truncate text-caption text-danger">
              {t('assets.trash.deletionError', { error: asset.deletionError })}
            </span>
          ) : null}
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
          <DropdownItem
            disabled={!canEdit}
            title={canEdit ? undefined : t('assets.form.gap')}
            onSelect={() => onEdit(asset)}
          >
            {t('assets.card.edit')}
          </DropdownItem>
          <DropdownItem
            disabled={!canFileOps}
            title={canFileOps ? undefined : t('assets.drawer.fileGap')}
            onSelect={() => onCopy(asset)}
          >
            {t('assets.card.copy')}
          </DropdownItem>
          <DropdownItem
            disabled={!canFileOps}
            title={canFileOps ? undefined : t('assets.drawer.fileGap')}
            onSelect={() => onDownload(asset)}
          >
            {t('assets.card.download')}
          </DropdownItem>
          <DropdownItem
            disabled={!canEdit}
            title={canEdit ? undefined : t('assets.form.gap')}
            onSelect={() => onMoveToCategory(asset)}
          >
            {t('assets.card.moveToCategory')}
          </DropdownItem>
          <DropdownSeparator />
          {trashed ? (
            <>
              <DropdownItem
                disabled={!canLifecycle || asset.deletionPending}
                title={
                  asset.deletionPending
                    ? t('assets.trash.deletionPending')
                    : canLifecycle
                      ? undefined
                      : t('assets.lifecycle.gap')
                }
                onSelect={() => onRestore(asset)}
              >
                {t('assets.trash.restore')}
              </DropdownItem>
              <DropdownItem
                disabled={!canLifecycle}
                title={canLifecycle ? undefined : t('assets.lifecycle.gap')}
                destructive
                onSelect={() => onPurge(asset)}
              >
                {t('assets.card.deleteForever')}
              </DropdownItem>
            </>
          ) : (
            <DropdownItem
              disabled={!canLifecycle}
              title={canLifecycle ? undefined : t('assets.lifecycle.gap')}
              destructive
              onSelect={() => onMoveToTrash(asset)}
            >
              {t('assets.card.moveToTrash')}
            </DropdownItem>
          )}
        </Dropdown>
      </div>
    </div>
  )
}
