import * as Dialog from '@radix-ui/react-dialog'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { Textarea } from '@/shared/ui/textarea'
import type { SkillEditorSession } from '../hooks/use-skill-editor-drawer'
import type { SkillItem, SkillLibraryCategory } from '../model/types'

export interface SkillEditorDrawerProps {
  editor: SkillEditorSession
  categories: SkillLibraryCategory[]
  onOpenWorkbench?: (skill: SkillItem) => void
}

/** 技能编辑抽屉：仅编辑元数据（名称 / 分类 / 简介），正文引导前往工作台 IDE。 */
export function SkillEditorDrawer(props: SkillEditorDrawerProps) {
  const t = useT()
  const { editor, categories } = props
  const { draft, unavailable, submitting, error, skill } = editor

  if (!editor.open) return null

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

            {unavailable ? (
              <p className="rounded-md bg-warning-soft px-3 py-2 text-caption text-warning">
                {t('skills.editor.unavailable')}
              </p>
            ) : null}
          </div>

          <div className="flex justify-end gap-2 px-4 pb-3">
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
