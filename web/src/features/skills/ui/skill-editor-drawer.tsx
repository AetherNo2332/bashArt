import * as Dialog from '@radix-ui/react-dialog'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { Textarea } from '@/shared/ui/textarea'
import type { SkillEditorSession } from '../hooks/use-skill-editor-drawer'
import { skillPublicationActionFor } from '../hooks/use-skill-publication'
import type { SkillItem, SkillLibraryCategory } from '../model/types'

export interface SkillEditorDrawerProps {
  editor: SkillEditorSession
  categories: SkillLibraryCategory[]
  onOpenWorkbench?: (skill: SkillItem) => void
  /** 发布 / 撤回写入进行中：禁用操作，防止重复提交与旧 revision 重放。 */
  publicationPending?: boolean
  /** 当前技能最近一次发布状态写入失败（在抽屉内展示本地化错误）。 */
  publicationError?: boolean
  /** 作者发布 / 撤回意图：组件只传请求目标状态，服务端回执与刷新由页面编排。 */
  onUpdateStatus?: (skill: SkillItem, nextStatus: 'published' | 'draft') => void
}

/** 技能编辑抽屉：仅编辑元数据（名称 / 分类 / 简介），正文引导前往工作台 IDE。 */
export function SkillEditorDrawer(props: SkillEditorDrawerProps) {
  const t = useT()
  const { editor, categories } = props
  const { draft, unavailable, submitting, error, skill } = editor

  if (!editor.open) return null

  const publicationAction =
    skill === null ? null : skillPublicationActionFor(skill, !unavailable)
  const publicationPending = props.publicationPending === true
  const categoryOptions = categories.map((category) => ({ value: category.id, label: category.name }))

  return (
    <Dialog.Root open={editor.open} onOpenChange={(next) => (next ? undefined : editor.close())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed right-0 top-0 z-modal flex h-full w-[min(420px,calc(100vw-2rem))] flex-col gap-3 border-l border-line bg-elevated shadow-xl">
          <Dialog.Title className="px-4 pt-3 text-heading font-semibold text-fg">
            {t('skills.editor.title')}
          </Dialog.Title>

          <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-4 py-3">
            <label className="flex flex-col gap-1.5">
              <span className="text-label text-muted">{t('skills.editor.name')}</span>
              <Input
                disabled={unavailable}
                value={draft.name}
                onChange={(event) => editor.patchDraft({ name: event.target.value })}
              />
            </label>

            {categoryOptions.length > 0 ? (
              <label className="flex flex-col gap-1.5">
                <span className="text-label text-muted">{t('skills.editor.category')}</span>
                <Select
                  options={categoryOptions}
                  disabled={unavailable}
                  placeholder={t('skills.category.all')}
                  value={draft.categoryId ?? ''}
                  onValueChange={(value) => editor.patchDraft({ categoryId: value || null })}
                />
              </label>
            ) : null}

            <label className="flex flex-col gap-1.5">
              <span className="text-label text-muted">{t('skills.editor.summary')}</span>
              <Textarea
                rows={4}
                disabled={unavailable}
                value={draft.summary}
                onChange={(event) => editor.patchDraft({ summary: event.target.value })}
              />
            </label>

            <div className="flex flex-col gap-2 rounded-lg border border-line-subtle bg-sunken p-3">
              <p className="text-caption text-muted">{t('skills.editor.instructionsHint')}</p>
              {skill && props.onOpenWorkbench ? (
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    const target = skill
                    editor.close()
                    props.onOpenWorkbench?.(target)
                  }}
                >
                  {t('skills.card.menu.workbench')}
                </Button>
              ) : null}
            </div>

            {error ? (
              <p role="alert" className="rounded-md bg-danger-soft px-3 py-2 text-caption text-danger">
                {error === 'name_required'
                  ? t('skills.install.error.nameRequired')
                  : t('skills.editor.saveFailed')}
              </p>
            ) : null}

            {props.publicationError && skill !== null ? (
              <p
                role="alert"
                data-skill-status-error="editor"
                className="rounded-md bg-danger-soft px-3 py-2 text-caption text-danger"
              >
                {t('skills.status.updateFailed')}
              </p>
            ) : null}

            {unavailable ? (
              <p className="rounded-md bg-warning-soft px-3 py-2 text-caption text-warning">
                {t('skills.editor.unavailable')}
              </p>
            ) : null}
          </div>

          <div className="flex items-center justify-end gap-2 px-4 pb-3">
            {publicationAction && skill !== null ? (
              <Button
                variant="outline"
                size="sm"
                className="mr-auto"
                data-skill-id={skill.id}
                data-skill-status-action={publicationAction.kind}
                data-skill-status-target={publicationAction.targetStatus}
                data-skill-status-surface="editor"
                disabled={unavailable || publicationPending}
                aria-busy={publicationPending || undefined}
                onClick={() => props.onUpdateStatus?.(skill, publicationAction.targetStatus)}
              >
                {t(publicationAction.labelKey)}
              </Button>
            ) : null}
            <Button variant="ghost" size="sm" onClick={editor.close}>
              {t('skills.editor.cancel')}
            </Button>
            <Button
              variant="default"
              size="sm"
              disabled={unavailable || submitting}
              onClick={() => void editor.submit()}
            >
              {t('skills.editor.submit')}
            </Button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
