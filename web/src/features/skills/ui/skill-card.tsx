import { Check, FolderOpen, Heart, MoreHorizontal, Plus, Sparkles } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n/index'
import { Button } from '@/shared/ui/button'
import { Dropdown, DropdownItem, DropdownSeparator } from '@/shared/ui/dropdown'
import { Select } from '@/shared/ui/select'
import { Tag } from '@/shared/ui/tag'
import { cn } from '@/shared/ui/cn'
import { formatCompactCount } from '../model/catalog'
import {
  UNASSIGNED_LIBRARY_CATEGORY,
  libraryCategoryIdFromSelectValue,
  libraryCategorySelectValue,
} from '../model/library-category'
import { skillPublicationActionFor } from '../hooks/use-skill-publication'
import type { SkillItem, SkillLibraryCategory, SkillStatus } from '../model/types'

const STATUS_LABEL_KEY: Record<SkillStatus, MessageKey> = {
  draft: 'skills.status.draft',
  published: 'skills.status.published',
  disabled: 'skills.status.disabled',
}

export interface SkillCardProps {
  skill: SkillItem
  available: boolean
  onDetail: (skill: SkillItem) => void
  onToggleAdded: (skill: SkillItem) => void
  onToggleFavorite: (skill: SkillItem) => void
  onEdit: (skill: SkillItem) => void
  onDelete: (skill: SkillItem) => void
  onOpenWorkbench: (skill: SkillItem) => void
  /** 当前账号的个人库分类；用于给技能归属个人分类。 */
  personalCategories?: readonly SkillLibraryCategory[]
  onSetLibraryCategory?: (skill: SkillItem, categoryId: string) => void
  /** 发布 / 撤回写入进行中：禁用操作，防止重复提交与旧 revision 重放。 */
  publicationPending?: boolean
  /** 作者发布 / 撤回意图：组件只传请求目标状态，服务端回执与刷新由页面编排。 */
  onUpdateStatus?: (skill: SkillItem, nextStatus: 'published' | 'draft') => void
}

/** 技能卡：状态角标 / 个人分类选择 / 收藏与加入开关 / 编辑工作台删除菜单。 */
export function SkillCard(props: SkillCardProps) {
  const t = useT()
  const { skill, available } = props
  const personalCategories = props.personalCategories ?? []
  const canAdd = available && skill.status !== 'disabled'
  const publicationAction = skillPublicationActionFor(skill, available)
  const publicationPending = props.publicationPending === true
  const author = (skill.author ?? '').trim()
  const showLikeCount = skill.likeCount > 0
  const showAddedCount = skill.addedCount > 0

  return (
    <article
      data-accent={skill.kind || 'default'}
      className="flex flex-col gap-2 rounded-lg border border-line bg-surface p-3 shadow-xs transition-colors duration-[var(--motion-dur-fast)] hover:border-line-strong"
    >
      <div className="flex items-start gap-2">
        <span className="flex size-8 shrink-0 items-center justify-center rounded-md bg-accent-soft text-accent">
          <Sparkles className="size-4" />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 flex-nowrap items-center gap-1.5">
            <button
              type="button"
              className="min-w-0 flex-1 truncate text-left text-ui font-medium text-fg"
              onClick={() => props.onDetail(skill)}
            >
              {skill.name}
            </button>
            {skill.isPrivate ? (
              <Tag tone="warning" className="shrink-0">
                {t('skills.card.private')}
              </Tag>
            ) : null}
            {skill.isOwner ? (
              <Tag tone="info" className="shrink-0">
                {t('skills.card.owner')}
              </Tag>
            ) : null}
            {skill.status !== 'published' ? (
              <Tag
                tone={skill.status === 'disabled' ? 'danger' : 'default'}
                className="shrink-0"
              >
                {t(STATUS_LABEL_KEY[skill.status])}
              </Tag>
            ) : null}
          </div>
          <p data-skill-author className="truncate text-caption text-muted">
            {author
              ? t('skills.card.author', { author })
              : t('skills.card.authorFallback')}
          </p>
        </div>
        <Dropdown
          trigger={
            <Button variant="ghost" size="icon-sm" aria-label={t('skills.card.menu.detail')} disabled={!available}>
              <MoreHorizontal />
            </Button>
          }
        >
          <DropdownItem onSelect={() => props.onDetail(skill)}>{t('skills.card.menu.detail')}</DropdownItem>
          <DropdownItem onSelect={() => props.onOpenWorkbench(skill)}>
            {t('skills.card.menu.workbench')}
          </DropdownItem>
          {skill.isOwner ? (
            <DropdownItem onSelect={() => props.onEdit(skill)}>{t('skills.card.menu.edit')}</DropdownItem>
          ) : null}
          <DropdownItem disabled={!canAdd} onSelect={() => props.onToggleAdded(skill)}>
            {skill.isAdded ? t('skills.card.menu.remove') : t('skills.card.add')}
          </DropdownItem>
          {skill.isOwner ? (
            <>
              <DropdownSeparator />
              <DropdownItem destructive disabled={!available} onSelect={() => props.onDelete(skill)}>
                {t('skills.card.menu.delete')}
              </DropdownItem>
            </>
          ) : null}
        </Dropdown>
      </div>

      <p className="line-clamp-2 text-caption leading-[var(--lh-body)] text-muted">
        {skill.summary || t('skills.card.summaryEmpty')}
      </p>

      {personalCategories.length > 0 && props.onSetLibraryCategory ? (
        <div className="flex min-w-0 items-center gap-1.5 text-caption text-muted">
          <FolderOpen className="size-3.5 shrink-0" />
          <Select
            className="h-7! min-w-0! flex-1! border-0! bg-transparent! px-1! text-caption!"
            value={libraryCategorySelectValue(skill.libraryCategoryId)}
            options={[
              { value: UNASSIGNED_LIBRARY_CATEGORY, label: t('skills.card.libraryCategory.none') },
              ...personalCategories.map((category) => ({ value: category.id, label: category.name })),
            ]}
            disabled={!available}
            onValueChange={(value) =>
              props.onSetLibraryCategory?.(skill, libraryCategoryIdFromSelectValue(value))
            }
            aria-label={t('skills.card.libraryCategory')}
          />
        </div>
      ) : null}

      <div className="mt-auto flex items-center gap-3 pt-1">
        <button
          type="button"
          aria-pressed={skill.isFavorite}
          aria-label={t('skills.card.favorite')}
          className={cn(
            'inline-flex items-center gap-1 text-caption text-muted',
            !available && 'cursor-not-allowed bg-control-surface-disabled text-muted disabled:hover:bg-control-surface-disabled disabled:hover:text-muted',
          )}
          disabled={!available}
          onClick={() => props.onToggleFavorite(skill)}
        >
          <Heart className={cn('size-3.5', skill.isFavorite && 'fill-danger text-danger')} />
          {showLikeCount ? formatCompactCount(skill.likeCount) : null}
        </button>
        {showAddedCount ? (
          <span className="inline-flex items-center gap-1 text-caption text-muted">
            <Plus className="size-3.5" />
            {formatCompactCount(skill.addedCount)}
          </span>
        ) : null}
        <div className="ml-auto flex items-center gap-1.5">
          {publicationAction ? (
            <Button
              variant="outline"
              size="sm"
              data-skill-id={skill.id}
              data-skill-status-action={publicationAction.kind}
              data-skill-status-target={publicationAction.targetStatus}
              data-skill-status-surface="card"
              disabled={!available || publicationPending}
              aria-busy={publicationPending || undefined}
              onClick={() => props.onUpdateStatus?.(skill, publicationAction.targetStatus)}
            >
              {t(publicationAction.labelKey)}
            </Button>
          ) : null}
          <Button
            variant={skill.isAdded ? 'subtle' : 'outline'}
            size="sm"
            aria-pressed={skill.isAdded}
            disabled={!canAdd}
            onClick={() => props.onToggleAdded(skill)}
          >
            {skill.isAdded ? <Check className="size-3.5" /> : <Plus className="size-3.5" />}
            {skill.isAdded ? t('skills.card.added') : t('skills.card.add')}
          </Button>
        </div>
      </div>
    </article>
  )
}
