import { Trash2 } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import type { SkillLibraryCategory } from '../model/types'

export interface CategoryRailProps {
  categories: SkillLibraryCategory[]
  activeCategory: string | null
  onCategory: (id: string | null) => void
  available: boolean
  canManage: boolean
  onManage: () => void
  onDeleteCategory: (id: string) => void
}

/** 分类筛选 rail：全部分类 + 个人 / 平台分类，个人分类支持管理与删除。 */
export function CategoryRail(props: CategoryRailProps) {
  const t = useT()
  const { categories, activeCategory, available, canManage } = props

  return (
    <div className="flex w-full flex-col gap-1">
      <div className="flex items-center justify-between px-3 pb-1">
        <span className="text-label uppercase tracking-[var(--ls-caps)] text-muted">
          {t('skills.category.all')}
        </span>
        {canManage ? (
          <Button variant="ghost" size="sm" disabled={!available} onClick={props.onManage}>
            {t('skills.category.manage')}
          </Button>
        ) : null}
      </div>

      <button
        type="button"
        aria-pressed={activeCategory === null}
        onClick={() => props.onCategory(null)}
        className={cn(
          'flex h-9 items-center gap-2 rounded-md px-3 text-ui text-muted',
          'transition-colors duration-[var(--motion-dur-fast)] hover:bg-line-subtle hover:text-fg',
          activeCategory === null && 'bg-control-selected-bg text-control-selected-fg',
        )}
      >
        <span className="min-w-0 flex-1 truncate text-left">{t('skills.category.all')}</span>
      </button>

      {categories.map((category) => {
        const selected = category.id === activeCategory
        return (
          <div
            key={category.id}
            className={cn(
              'group flex h-9 items-center gap-2 rounded-md px-3 text-ui text-muted',
              selected && 'bg-control-selected-bg text-control-selected-fg',
            )}
          >
            <button
              type="button"
              aria-pressed={selected}
              onClick={() => props.onCategory(category.id)}
              className="min-w-0 flex-1 truncate text-left"
            >
              {category.name}
            </button>
            <span className="text-caption text-muted">{category.count}</span>
            {category.scope === 'personal' ? (
              <button
                type="button"
                aria-label={t('skills.category.delete')}
                disabled={!available}
                onClick={() => props.onDeleteCategory(category.id)}
                className="inline-flex items-center rounded-xs text-muted opacity-0 transition-colors hover:bg-line-subtle hover:text-danger group-hover:opacity-100 disabled:cursor-not-allowed disabled:bg-transparent disabled:text-muted disabled:hover:bg-transparent disabled:hover:text-muted"
              >
                <Trash2 className="size-3.5" />
              </button>
            ) : null}
          </div>
        )
      })}
    </div>
  )
}
