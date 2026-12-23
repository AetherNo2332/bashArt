import { Folder, FolderOpen, MoreHorizontal, Plus, Trash2 } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import {
  Dropdown,
  DropdownItem,
  DropdownLabel,
  DropdownSeparator,
} from '@/shared/ui/dropdown'
import { Select } from '@/shared/ui/select'
import { cn } from '@/shared/ui/cn'
import type { AssetCapabilityFlags } from '../model/ports'
import type { AssetFolder, AssetKind } from '../model/types'
import { ASSET_KINDS } from '../model/types'
import { ASSET_LABEL_KEYS } from '../model/labels'

export interface FilterRailProps {
  activeKind: AssetKind | null
  onKind: (kind: AssetKind | null) => void
  categories: string[]
  activeCategory: string | null
  onCategory: (category: string | null) => void
  folders: AssetFolder[]
  activeFolderId: string | null
  onFolder: (id: string | null) => void
  trashed: boolean
  onToggleTrashed: () => void
  onClearAll: () => void
  available: boolean
  capabilities: AssetCapabilityFlags
}

/**
 * 左侧筛选 rail：类型 / 分类 / 文件夹 / 回收站。
 * - 类型、回收站由后端资源列表真实支持；
 * - 分类无后端字段：仅当真实素材带来分类值时可选（当前资源映射为空 → 禁用）；
 * - 文件夹列表真实读取，但后端 `Resource` 无 folder_id 归属，按文件夹筛选诚实禁用；
 * - 文件夹新建 / 重命名 / 移动 / 删除只有 Create/List 后端能力，改删未接 → 禁用并说明。
 */
export function FilterRail(props: FilterRailProps) {
  const t = useT()
  const {
    activeKind,
    onKind,
    categories,
    activeCategory,
    onCategory,
    folders,
    activeFolderId,
    onFolder,
    trashed,
    onToggleTrashed,
    onClearAll,
    available,
    capabilities,
  } = props

  const categoryOptions = [
    { value: '', label: t('assets.filter.category') },
    ...categories.map((category) => ({ value: category, label: category })),
  ]
  const canFilterFolder = available && capabilities.folderFilter
  const canManageFolder = available && capabilities.folderManage
  const canFilterCategory = available && categories.length > 0

  return (
    <aside className="flex w-56 shrink-0 flex-col gap-4 overflow-y-auto rounded-md border border-line bg-surface p-3">
      <section>
        <DropdownLabel>{t('assets.filter.allTypes')}</DropdownLabel>
        <div className="mt-2 flex flex-wrap gap-1.5">
          <button
            type="button"
            aria-pressed={activeKind === null}
            disabled={!available}
            onClick={() => onKind(null)}
            className={cn(
              'rounded-full border px-3 py-1 text-label',
              activeKind === null
                ? 'border-line bg-control-selected-bg text-control-selected-fg'
                : 'border-line text-muted hover:bg-line-subtle',
              'disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted disabled:border-line-subtle disabled:hover:bg-control-surface-disabled disabled:hover:text-muted disabled:hover:border-line-subtle disabled:active:bg-control-surface-disabled disabled:active:text-muted disabled:active:border-line-subtle',
            )}
          >
            {t('assets.filter.allTypes')}
          </button>
          {ASSET_KINDS.map((kind) => (
            <button
              key={kind}
              type="button"
              aria-pressed={activeKind === kind}
              disabled={!available}
              onClick={() => onKind(kind)}
              className={cn(
                'rounded-full border px-3 py-1 text-label',
                activeKind === kind
                  ? 'border-line bg-control-selected-bg text-control-selected-fg'
                  : 'border-line text-muted hover:bg-line-subtle',
                'disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted disabled:border-line-subtle disabled:hover:bg-control-surface-disabled disabled:hover:text-muted disabled:hover:border-line-subtle disabled:active:bg-control-surface-disabled disabled:active:text-muted disabled:active:border-line-subtle',
              )}
            >
              {t(ASSET_LABEL_KEYS.kind[kind])}
            </button>
          ))}
        </div>
      </section>

      <section>
        <DropdownLabel>{t('assets.filter.category')}</DropdownLabel>
        <span
          className="mt-2 block"
          title={canFilterCategory ? undefined : t('assets.filter.noCategories')}
        >
          <Select
            value={activeCategory ?? ''}
            onValueChange={(value) => onCategory(value === '' ? null : value)}
            options={categoryOptions}
            disabled={!canFilterCategory}
            aria-label={t('assets.filter.category')}
          />
        </span>
      </section>

      <section>
        <div className="flex items-center justify-between">
          <DropdownLabel>{t('assets.filter.folders')}</DropdownLabel>
          <Button
            variant="ghost"
            size="sm"
            disabled={!canManageFolder}
            title={canManageFolder ? undefined : t('assets.filter.folderManageGap')}
            onClick={() => undefined}
          >
            <Plus />
            {t('assets.filter.newFolder')}
          </Button>
        </div>
        <div className="mt-2 flex flex-col gap-1">
          {folders.map((folder) => {
            const active = activeFolderId === folder.id
            return (
              <div
                key={folder.id}
                className={cn(
                  'flex items-center gap-2 rounded-md px-2 py-1.5',
                  active ? 'bg-control-selected-bg' : 'hover:bg-line-subtle',
                )}
              >
                <button
                  type="button"
                  disabled={!canFilterFolder}
                  title={canFilterFolder ? undefined : t('assets.filter.folderFilterGap')}
                  onClick={() => onFolder(active ? null : folder.id)}
                  className="flex min-w-0 flex-1 items-center gap-2 text-left text-label text-fg disabled:cursor-not-allowed disabled:text-muted"
                >
                  {active ? <FolderOpen className="size-4 shrink-0" /> : <Folder className="size-4 shrink-0" />}
                  <span className="min-w-0 flex-1 truncate">{folder.name}</span>
                  {folder.count !== null ? (
                    <span className="shrink-0 text-label text-muted">{folder.count}</span>
                  ) : null}
                </button>
                <Dropdown
                  trigger={
                    <button
                      type="button"
                      aria-label={t('assets.filter.renameFolder')}
                      disabled={!canManageFolder}
                      title={canManageFolder ? undefined : t('assets.filter.folderManageGap')}
                      className="inline-flex size-7 items-center justify-center rounded-md text-muted hover:bg-line-subtle disabled:cursor-not-allowed disabled:bg-transparent disabled:text-muted disabled:hover:bg-transparent disabled:hover:text-muted disabled:active:bg-transparent"
                    >
                      <MoreHorizontal />
                    </button>
                  }
                  align="end"
                >
                  <DropdownLabel>{folder.name}</DropdownLabel>
                  <DropdownItem disabled>{t('assets.filter.renameFolder')}</DropdownItem>
                  <DropdownItem disabled>{t('assets.filter.moveToFolder')}</DropdownItem>
                  <DropdownSeparator />
                  <DropdownItem disabled destructive>
                    {t('assets.filter.deleteFolder')}
                  </DropdownItem>
                  <p className="px-3 py-2 text-caption text-muted">{t('assets.filter.folderManageGap')}</p>
                </Dropdown>
              </div>
            )
          })}
        </div>
      </section>

      <section className="mt-auto">
        <div className="flex items-center gap-1">
          <button
            type="button"
            aria-pressed={trashed}
            disabled={!available}
            onClick={onToggleTrashed}
            className={cn(
              'flex min-w-0 flex-1 items-center gap-2 rounded-full border px-3 py-2 text-label',
              trashed
                ? 'border-warning-soft bg-warning-soft font-semibold text-warning'
                : 'border-line text-muted hover:bg-line-subtle',
              'disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted disabled:border-line-subtle disabled:hover:bg-control-surface-disabled disabled:hover:text-muted disabled:hover:border-line-subtle disabled:active:bg-control-surface-disabled disabled:active:text-muted disabled:active:border-line-subtle',
            )}
          >
            <Trash2 className="size-4 shrink-0" />
            <span className="truncate">{t('assets.filter.recycleBin')}</span>
          </button>
          <Button variant="ghost" size="sm" disabled={!available || !trashed} onClick={onClearAll}>
            {t('assets.trash.clearAll')}
          </Button>
        </div>
        <p className="mt-2 px-1 text-caption text-muted">{t('assets.filter.retentionHint')}</p>
      </section>
    </aside>
  )
}
