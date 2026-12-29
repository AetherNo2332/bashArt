import * as Dialog from '@radix-ui/react-dialog'
import { FileText, Folder, X } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n/index'
import { Button } from '@/shared/ui/button'
import { Segmented } from '@/shared/ui/segmented'
import { Tag } from '@/shared/ui/tag'
import { cn } from '@/shared/ui/cn'
import { buildFileTree, type FileTreeNode } from '../model/file-tree'
import type { SkillDetailSession } from '../hooks/use-skill-detail'
import { skillPublicationActionFor } from '../hooks/use-skill-publication'
import type { SkillItem, SkillStatus } from '../model/types'

const STATUS_LABEL_KEY: Record<SkillStatus, MessageKey> = {
  draft: 'skills.status.draft',
  published: 'skills.status.published',
  disabled: 'skills.status.disabled',
}

export interface SkillDetailModalProps {
  detail: SkillDetailSession
  available: boolean
  onEdit: (skill: SkillItem) => void
  onOpenWorkbench: (skill: SkillItem) => void
  onToggleAdded: (skill: SkillItem) => void
  onToggleFavorite: (skill: SkillItem) => void
  /** 发布 / 撤回写入进行中：禁用操作，防止重复提交与旧 revision 重放。 */
  publicationPending?: boolean
  /** 当前技能最近一次发布状态写入失败（在弹窗内展示本地化错误）。 */
  publicationError?: boolean
  /** 作者发布 / 撤回意图：组件只传请求目标状态，服务端回执与刷新由页面编排。 */
  onUpdateStatus?: (skill: SkillItem, nextStatus: 'published' | 'draft') => void
}

function TreeBranch(props: {
  node: FileTreeNode
  selectedPath: string | null
  onSelect: (path: string) => void
}) {
  const { node, selectedPath, onSelect } = props
  if (node.isDir) {
    return (
      <details open={selectedPath?.startsWith(node.path + '/')}>
        <summary className="cursor-pointer truncate px-2 py-1 text-caption text-fg">
          <Folder className="mr-2 inline size-3.5" />
          {node.name}
        </summary>
        <div className="pl-3">
          {node.children.map((child) => (
            <TreeBranch key={child.path} node={child} selectedPath={selectedPath} onSelect={onSelect} />
          ))}
        </div>
      </details>
    )
  }
  const selected = node.path === selectedPath
  return (
    <div>
      <button
        type="button"
        onClick={() => onSelect(node.path)}
        className={cn(
          'flex h-7 w-full items-center gap-1.5 rounded-md px-2 text-caption text-muted',
          'transition-colors duration-[var(--motion-dur-fast)] hover:text-fg',
          selected && 'bg-control-selected-bg text-control-selected-fg',
        )}
      >
        <FileText className="size-3.5 shrink-0" />
        <span className="truncate">{node.name}</span>
      </button>
    </div>
  )
}

/** 技能详情弹窗：左侧文件树，右侧预览/源码视图，头部提供真实接线动作。 */
export function SkillDetailModal(props: SkillDetailModalProps) {
  const t = useT()
  const { detail, available } = props
  const skill = detail.skill

  if (!detail.open || skill === null) return null

  const publicationAction = skillPublicationActionFor(skill, available)
  const publicationPending = props.publicationPending === true
  const author = (skill.author ?? '').trim()
  const tree = buildFileTree(skill.files.map((file) => file.path))
  const file = skill.files.find((item) => item.path === detail.selectedPath) ?? null
  const viewOptions = [
    { value: 'markdown', label: t('skills.detail.view.markdown') },
    { value: 'source', label: t('skills.detail.view.source') },
  ] as const

  return (
    <Dialog.Root open={detail.open} onOpenChange={(next) => (next ? undefined : detail.close())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal flex h-[82vh] w-[min(var(--modal-width-wide),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 flex-col gap-3 rounded-2xl border border-line bg-elevated shadow-xl">
          <Dialog.Title className="sr-only">{skill.name}</Dialog.Title>

          <header className="flex flex-wrap items-center gap-2 px-4 pr-12 pt-3">
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="truncate text-heading font-semibold text-fg">{skill.name}</h2>
                {skill.isPrivate ? <Tag tone="warning">{t('skills.card.private')}</Tag> : null}
                {skill.isOwner ? <Tag tone="info">{t('skills.card.owner')}</Tag> : null}
                <Tag tone={skill.status === 'disabled' ? 'danger' : skill.status === 'published' ? 'success' : 'default'}>
                  {t(STATUS_LABEL_KEY[skill.status])}
                </Tag>
              </div>
              <p data-skill-author className="truncate text-caption text-muted">
                {author
                  ? t('skills.card.author', { author })
                  : t('skills.card.authorFallback')}
              </p>
            </div>
            {skill.isOwner ? (
              <Button variant="outline" size="sm" disabled={!available} onClick={() => props.onEdit(skill)}>
                {t('skills.detail.action.edit')}
              </Button>
            ) : null}
            <Button variant="outline" size="sm" disabled={!available} onClick={() => props.onOpenWorkbench(skill)}>
              {t('skills.detail.action.workbench')}
            </Button>
            {publicationAction ? (
              <Button
                variant="outline"
                size="sm"
                data-skill-id={skill.id}
                data-skill-status-action={publicationAction.kind}
                data-skill-status-target={publicationAction.targetStatus}
                data-skill-status-surface="detail"
                disabled={!available || publicationPending}
                aria-busy={publicationPending || undefined}
                onClick={() => props.onUpdateStatus?.(skill, publicationAction.targetStatus)}
              >
                {t(publicationAction.labelKey)}
              </Button>
            ) : null}
            <Button variant="subtle" size="sm" disabled={!available} onClick={() => props.onToggleFavorite(skill)}>
              {skill.isFavorite ? t('skills.card.favorite') : t('skills.detail.action.favorite')}
            </Button>
            <Button
              variant="default"
              size="sm"
              disabled={!available || skill.status === 'disabled'}
              onClick={() => props.onToggleAdded(skill)}
            >
              {skill.isAdded ? t('skills.card.added') : t('skills.detail.action.add')}
            </Button>
          </header>

          {props.publicationError ? (
            <p
              role="alert"
              data-skill-status-error="detail"
              className="mx-4 rounded-md bg-danger-soft px-3 py-2 text-caption text-danger"
            >
              {t('skills.status.updateFailed')}
            </p>
          ) : null}

          <div className="flex min-h-0 flex-1 gap-3 px-4 pb-3">
            <aside className="flex w-56 shrink-0 flex-col gap-1 overflow-y-auto rounded-lg border border-line-subtle bg-sunken p-2">
              <span className="px-2 text-label uppercase tracking-[var(--ls-caps)] text-muted">
                {t('skills.detail.files')}
              </span>
              {tree.length === 0 ? (
                <p className="px-2 py-3 text-caption text-muted">{t('skills.detail.empty')}</p>
              ) : (
                tree.map((node) => (
                  <TreeBranch
                    key={node.path}
                    node={node}
                    selectedPath={detail.selectedPath}
                    onSelect={detail.selectPath}
                  />
                ))
              )}
            </aside>

            <section className="flex min-w-0 flex-1 flex-col gap-2 overflow-hidden rounded-lg border border-line-subtle bg-surface">
              <div className="flex items-center justify-between px-3 pt-2">
                <Segmented
                  options={viewOptions}
                  value={detail.view}
                  onValueChange={(value) => detail.setView(value)}
                />
              </div>
              <div className="min-h-0 flex-1 overflow-y-auto p-3">
                {file === null ? (
                  <p className="text-caption text-muted">{t('skills.detail.empty')}</p>
                ) : (
                  <pre className="whitespace-pre-wrap break-words font-mono text-caption leading-[var(--lh-body)] text-fg">
                    {file.content}
                  </pre>
                )}
              </div>
            </section>
          </div>

          <Dialog.Close asChild>
            <Button variant="ghost" size="icon-sm" className="absolute right-3 top-3" aria-label={t('skills.common.close')}>
              <X />
            </Button>
          </Dialog.Close>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
